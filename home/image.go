package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// image reads files out of plug.img, without writing to it: one partition with FAT32,
// as tools/make-plug.sh makes it, and only short names.
type image struct {
	f       io.ReaderAt
	fat, at int64 // where its table and its first cluster begin
	size    int64 // of a cluster
	many    uint32
	root    uint32
	left    int64 // so much may still be read
}

var notOurs = errors.New("this is no drive of BytesOS, take out/plug.img")

const mostOfFile, mostOfFolder = 256 << 20, 2 << 20

func openImage(f io.ReaderAt) (*image, error) {
	b := make([]byte, 512)
	if _, err := f.ReadAt(b, 0); err != nil || string(b[0x1b8:0x1bc]) != "BYTS" {
		return nil, notOurs
	}
	from := int64(binary.LittleEndian.Uint32(b[454:])) * 512
	if _, err := f.ReadAt(b, from); err != nil {
		return nil, notOurs
	}
	u16, u32 := binary.LittleEndian.Uint16, binary.LittleEndian.Uint32
	sector, per, before, tables, long := int64(u16(b[11:])), int64(b[13]), int64(u16(b[14:])), int64(b[16]), int64(u32(b[36:]))
	if sector != 512 || per == 0 || tables == 0 || tables > 2 || long == 0 || u16(b[22:]) != 0 || u16(b[510:]) != 0xaa55 {
		return nil, notOurs
	}
	i := &image{left: mostOfFile, f: f, fat: from + before*sector, size: per * sector, root: u32(b[44:])}
	i.at = i.fat + tables*long*sector
	i.many = uint32(min(long*sector/4, 1<<28))
	return i, nil
}

// read follows a file from cluster to cluster
func (i *image) read(c uint32, size int64) ([]byte, error) {
	var all []byte
	one, next := make([]byte, i.size), make([]byte, 4)
	most := size
	if size < 0 {
		most = mostOfFolder
	}
	for n := uint32(0); c >= 2 && c < i.many && n < i.many; n++ {
		if i.left -= i.size; i.left < 0 || int64(len(all)) > most {
			return nil, notOurs
		}
		if _, err := i.f.ReadAt(one, i.at+int64(c-2)*i.size); err != nil {
			return nil, fmt.Errorf("%w, or it is not complete: %v", notOurs, err)
		}
		all = append(all, one...)
		if size >= 0 && int64(len(all)) >= size {
			return all[:size], nil
		}
		if _, err := i.f.ReadAt(next, i.fat+int64(c)*4); err != nil {
			return nil, notOurs
		}
		c = binary.LittleEndian.Uint32(next) & 0xfffffff
	}
	if size > 0 {
		return nil, errors.New("a file on this drive has no end")
	}
	return all, nil
}

func (i *image) file(path string) ([]byte, error) {
	at, size := i.root, int64(-1)
	for _, want := range strings.Split(strings.ToUpper(path), "/") {
		if size >= 0 {
			return nil, fmt.Errorf("there is no %s on this drive", path)
		}
		dir, err := i.read(at, -1)
		if err != nil {
			return nil, err
		}
		found := false
		for ; len(dir) >= 32 && dir[0] != 0; dir = dir[32:] {
			if dir[0] == 0xe5 || dir[11]&0x08 != 0 { // gone, or a long name
				continue
			}
			name := strings.TrimRight(string(dir[:8]), " ")
			if end := strings.TrimRight(string(dir[8:11]), " "); end != "" {
				name += "." + end
			}
			if name != want {
				continue
			}
			found, at, size = true, uint32(binary.LittleEndian.Uint16(dir[20:]))<<16|uint32(binary.LittleEndian.Uint16(dir[26:])), -1
			if dir[11]&0x10 == 0 {
				size = int64(binary.LittleEndian.Uint32(dir[28:]))
			}
			break
		}
		if !found {
			return nil, fmt.Errorf("there is no %s on this drive. Is it an old one?", path)
		}
	}
	if size < 0 || size > mostOfFile {
		return nil, notOurs
	}
	return i.read(at, size)
}

func filesOf(name string) (map[string][]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	i, err := openImage(f)
	if err != nil {
		return nil, err
	}
	all := map[string][]byte{}
	for as, path := range map[string]string{
		"bytesos.pxe": "net/bios.pxe", "shimx64.efi": "efi/boot/bootx64.efi", "grubx64.efi": "net/grub.efi",
		"grub.cfg": "net/grub.cfg", "kernel": "plug/kernel", "system": "plug/system",
	} {
		if all[as], err = i.file(path); err != nil {
			return nil, err
		}
	}
	return all, nil
}
