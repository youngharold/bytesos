package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"

	"bytesos/cable"
)

// A drive that somebody carries around has files that a disk must not have. The
// start menu looks for "carried" and tells the system, so that it knows a start from
// a stick or the phone from one from the disk. A stick can have more, see
// ../tools/make-stick.sh: home.cfg says whose it is, ai.cfg that it has a model behind
// its partition, and wifi.cpio has the key of a Wi-Fi, which has its own place on a disk.
var onlyOnSticks = []string{carried[len("plug."):], "home.cfg", "wifi.cpio", "ai.cfg"}

const (
	carried   = "plug.carried"
	overCable = "plug.net" // home started this computer over the network, there is no drive
	buildMark = "plug.build="
)

// volume is the FAT32 partition of a BytesOS drive, as mkfs.fat makes it
type volume struct {
	b       []byte // the whole partition
	cluster int    // bytes
	fats    []int  // where each copy of the table begins
	entries int    // how many clusters the table knows, and two more
	data    int    // where cluster 2 begins
	root    int
}

func openVolume(b []byte) (*volume, error) {
	bad := errors.New("the drive has no file system of BytesOS")
	if len(b) < sector || b[510] != 0x55 || b[511] != 0xaa || string(b[82:90]) != "FAT32   " {
		return nil, bad
	}
	le := binary.LittleEndian
	reserved, copies, size := int(le.Uint16(b[14:])), int(b[16]), int(le.Uint32(b[36:]))
	v := &volume{b: b, cluster: int(b[13]) * sector, root: int(le.Uint32(b[44:]))}
	if le.Uint16(b[11:]) != sector || v.cluster == 0 || copies < 1 || copies > 2 || size < 1 || size > len(b)/sector || reserved < 1 {
		return nil, bad
	}
	for i := range copies {
		v.fats = append(v.fats, (reserved+i*size)*sector)
	}
	v.data = (reserved + copies*size) * sector
	if v.data >= len(b) {
		return nil, bad
	}
	v.entries = min(size*sector/4, (len(b)-v.data)/v.cluster+2)
	return v, nil
}

// chain follows a file through the table
func (v *volume) chain(first int) (all []int, err error) {
	for c := first; c < 0x0ffffff8; {
		if c < 2 || c >= v.entries || len(all) >= v.entries {
			return nil, errors.New("the file system of the drive is damaged")
		}
		all = append(all, c)
		c = int(binary.LittleEndian.Uint32(v.b[v.fats[0]+4*c:]) & 0x0fffffff)
	}
	return
}

func (v *volume) at(cluster int) []byte {
	i := v.data + (cluster-2)*v.cluster
	return v.b[i : i+v.cluster]
}

// remove takes files out of the top folder: their names, their places in the
// table, and every byte that was in them.
func (v *volume) remove(names ...string) error {
	folder, err := v.chain(v.root)
	if err != nil {
		return err
	}
	var long []byte    // the long name that belongs to the next entry, two bytes a letter
	var parts [][]byte // and the entries that it lies in
	for _, c := range folder {
		for b := v.at(c); len(b) >= 32; b = b[32:] {
			e := b[:32]
			switch {
			case e[0] == 0:
				return nil // nothing comes after this one
			case e[0] == 0xe5:
				long, parts = nil, nil
				continue
			case e[11] == 0x0f && len(parts) == 20: // longer than a name can be
				return errors.New("the file system of the drive is damaged")
			case e[11] == 0x0f:
				long = slices.Concat(e[1:11], e[14:26], e[28:32], long) // the last piece comes first
				parts = append(parts, e)
				continue
			}
			name := strings.TrimRight(string(e[:8]), " ")
			if x := strings.TrimRight(string(e[8:11]), " "); x != "" {
				name += "." + x
			}
			if len(long) > 0 {
				name = ""
				for i := 0; i+1 < len(long) && (long[i] != 0 || long[i+1] != 0); i += 2 {
					name += string(rune(binary.LittleEndian.Uint16(long[i:])))
				}
			}
			if e[11]&(8|16) == 0 && slices.Contains(names, strings.ToLower(name)) {
				first := int(binary.LittleEndian.Uint16(e[20:]))<<16 | int(binary.LittleEndian.Uint16(e[26:]))
				if first != 0 {
					file, err := v.chain(first)
					if err != nil {
						return err
					}
					for _, c := range file {
						clear(v.at(c))
						for _, f := range v.fats {
							binary.LittleEndian.PutUint32(v.b[f+4*c:], 0)
						}
					}
				}
				for _, p := range append(parts, e) {
					clear(p[1:])
					p[0] = 0xe5
				}
			}
			long, parts = nil, nil
		}
	}
	return nil
}

// tidy leaves nothing in the places that no file has: whoever had another file on
// the stick before, for example with the key of a Wi-Fi, does not want it on a disk
func (v *volume) tidy() {
	for c := 2; c < v.entries; c++ {
		if binary.LittleEndian.Uint32(v.b[v.fats[0]+4*c:])&0x0fffffff == 0 {
			clear(v.at(c))
		}
	}
}

// forDisk makes the image of a stick into one for a disk. image begins with the
// table of the drive.
func forDisk(image []byte) error {
	if len(image) < sector {
		return errors.New("that is no drive of BytesOS")
	}
	parts, err := partitions(image[:sector])
	if err != nil || len(parts) != 1 || parts[0].from != firstPart || (parts[0].from+parts[0].sectors)*sector != int64(len(image)) {
		return errors.New("that is no drive of BytesOS")
	}
	v, err := openVolume(image[firstPart*sector:])
	if err != nil {
		return err
	}
	if err := v.remove(onlyOnSticks...); err != nil {
		return fmt.Errorf("the drive: %w", err)
	}
	v.tidy()
	v.secondName() // most computers do not need it, so a drive without room for it is good as well
	v.count()
	return nil
}

// image can be written in the memory like a disk
type inMemory []byte

func (m inMemory) WriteAt(b []byte, at int64) (int, error) {
	if at < 0 || at > int64(len(m)-len(b)) {
		return 0, errors.New("behind the end of the drive")
	}
	return copy(m[at:], b), nil
}

// setWay writes into the image of a drive how the computer starts from it
func setWay(image []byte, how cable.Way) error {
	at, is, err := cable.WayAt(bytes.NewReader(image))
	if err != nil { // an older one starts always the same way
		if how.Is(cable.Way{Number: 1}) {
			return nil
		}
		return errors.New("this BytesOS is too old for a computer that needs a special start")
	}
	if is.Is(how) {
		return nil
	}
	return how.Put(inMemory(image), at)
}
