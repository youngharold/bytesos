package cable

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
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

var notOurs = errors.New("this is no drive of BytesOS")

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
	if size > i.left {
		return nil, notOurs
	}
	all := make([]byte, 0, max(size, 0)+i.size) // growing would take twice as much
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
	at, size, err := i.find(path)
	if err != nil {
		return nil, err
	}
	return i.read(at, size)
}

// find says where a file begins, and how long it is
func (i *image) find(path string) (uint32, int64, error) {
	at, size := i.root, int64(-1)
	for _, want := range strings.Split(strings.ToUpper(path), "/") {
		if size >= 0 {
			return 0, 0, fmt.Errorf("there is no %s on this drive", path)
		}
		dir, err := i.read(at, -1)
		if err != nil {
			return 0, 0, err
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
			return 0, 0, fmt.Errorf("there is no %s on this drive. Is it an old one?", path)
		}
	}
	if size < 0 || size > mostOfFile {
		return 0, 0, notOurs
	}
	return at, size, nil
}

// Span is a piece of the drive, in bytes from its beginning
type Span struct{ From, To int64 }

// Where says in which places of the drive a file lies
func Where(f io.ReaderAt, path string) (all []Span, err error) {
	i, err := openImage(f)
	if err != nil {
		return nil, err
	}
	c, size, err := i.find(path)
	if err != nil {
		return nil, err
	}
	table := make([]byte, int64(i.many)*4)
	if _, err := f.ReadAt(table, i.fat); err != nil {
		return nil, notOurs
	}
	for n := uint32(0); size > 0; n++ {
		if c < 2 || c >= i.many || n >= i.many {
			return nil, errors.New("a file on this drive has no end")
		}
		from := i.at + int64(c-2)*i.size
		to := from + min(size, i.size)
		if k := len(all) - 1; k >= 0 && all[k].To == from {
			all[k].To = to
		} else {
			all = append(all, Span{from, to})
		}
		size -= i.size
		c = binary.LittleEndian.Uint32(table[4*c:]) & 0xfffffff
	}
	return all, nil
}

// Beginning is where the start program for old computers lies, in front of the partition
func Beginning(f io.ReaderAt) (Span, error) {
	if _, err := openImage(f); err != nil {
		return Span{}, err
	}
	b := make([]byte, 1<<20) // the partition begins there
	if _, err := f.ReadAt(b, 0); err != nil {
		return Span{}, notOurs
	}
	n := len(bytes.TrimRight(b, "\x00"))
	if n <= 512 {
		return Span{}, notOurs
	}
	return Span{0, int64(n)}, nil
}

// top are the names of the files that lie in no folder
func (i *image) top() (names []string, err error) {
	b, err := i.read(i.root, -1)
	for ; len(b) >= 32 && b[0] != 0; b = b[32:] {
		if b[11]&0x08 == 0 {
			names = append(names, strings.TrimRight(string(b[:8]), " ")+"."+string(b[8:11]))
		}
	}
	return
}

// wholeOf is how much of a drive belongs to BytesOS: a stick or a disk goes on behind it
func wholeOf(f io.ReaderAt, size int64) (int64, error) {
	b := make([]byte, 512)
	if _, err := f.ReadAt(b, 0); err != nil {
		return 0, notOurs
	}
	end := (int64(binary.LittleEndian.Uint32(b[454:])) + int64(binary.LittleEndian.Uint32(b[458:]))) * 512
	if end <= 512 || end > size || end > mostOfFile {
		return 0, notOurs
	}
	return end, nil
}

// Ours is the part of a drive that belongs to BytesOS. What is left there of files that
// were deleted, for example the key of a Wi-Fi, is not in it any more
func Ours(f io.ReaderAt, size int64) ([]byte, error) {
	end, err := wholeOf(f, size)
	if err != nil {
		return nil, err
	}
	b := make([]byte, end)
	if _, err := f.ReadAt(b, 0); err != nil && err != io.EOF {
		return nil, err
	}
	i, err := openImage(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	if i.fat+int64(i.many)*4 > end || i.at > end {
		return nil, notOurs
	}
	for c := int64(2); c < int64(i.many); c++ {
		from := i.at + (c-2)*i.size
		if from >= end {
			break
		}
		if binary.LittleEndian.Uint32(b[i.fat+c*4:])&0xfffffff == 0 {
			clear(b[from:min(from+i.size, end)])
		}
	}
	return b, nil
}

// filesOf are those that another computer needs, by the names under which it asks for them
func filesOf(f io.ReaderAt) (map[string][]byte, error) {
	i, err := openImage(f)
	if err != nil {
		return nil, err
	}
	// The whole drive goes to whoever asks, so nothing may be on it that only one stick has
	top, err := i.top()
	if err != nil {
		return nil, err
	}
	for _, name := range top {
		if name == "HOME.CFG" || strings.HasPrefix(name, "WIFI") && strings.HasSuffix(name, ".CPI") {
			return nil, errors.New("this drive has more on it than BytesOS alone, for example the key of a Wi-Fi. Take the one that was built, before it became a stick, or a stick that has only an AI on it")
		}
	}
	all := map[string][]byte{}
	for as, path := range map[string]string{
		forOld: "net/bios.pxe", "shimx64.efi": "efi/boot/bootx64.efi", "grubx64.efi": "net/grub.efi",
		"grub.cfg": "net/grub.cfg", "kernel": "plug/kernel", "system": "plug/system",
	} {
		if all[as], err = i.file(path); err != nil {
			return nil, err
		}
	}
	return all, nil
}

// AI is the word in the start line that says which AI there is. Behind it: the MB of its
// model, a colon, and the sum of a list. ../tools/make-stick.sh writes the list behind the
// partition of a stick, ../plug/brain.go reads it
const AI = "plug.ai="

const listRoom = 64 << 10

var (
	aiLine = regexp.MustCompile(`^set ai=plug\.ai=([1-9][0-9]{0,6}:([0-9a-f]{64}))\s*$`)
	oneSum = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// AIOn finds the AI on a stick: what the start line says about it, and its parts by their
// sums. Most drives have none
func AIOn(f io.ReaderAt, size int64) (line string, parts map[string]Part, err error) {
	i, err := openImage(f)
	if err != nil {
		return "", nil, err
	}
	if top, err := i.top(); err != nil || !slices.Contains(top, "AI.CFG") {
		return "", nil, err
	}
	said, err := i.file("ai.cfg")
	if err != nil {
		return "", nil, err
	}
	end, err := wholeOf(f, size)
	if err != nil {
		return "", nil, err
	}
	return aiAt(f, said, (end+1<<20-1)>>20<<20, size)
}

func aiAt(f io.ReaderAt, said []byte, here, size int64) (line string, parts map[string]Part, err error) {
	bad := errors.New("the AI on this drive is damaged")
	m, b := aiLine.FindSubmatch(said), make([]byte, listRoom)
	if m == nil {
		return "", nil, bad
	}
	if _, err := f.ReadAt(b, here); err != nil {
		return "", nil, bad
	}
	if s := sha256.Sum256(b); hex.EncodeToString(s[:]) != string(m[2]) {
		return "", nil, bad
	}
	var list map[string]struct {
		At, Size int64
		Sum      string
	}
	if n := binary.LittleEndian.Uint32(b); n > listRoom-4 || json.Unmarshal(b[4:4+n], &list) != nil {
		return "", nil, bad
	}
	parts = map[string]Part{string(m[2]): {Of: f, At: here, Size: listRoom}}
	for name, p := range list {
		if p.At < here+listRoom || p.Size < 1 || p.At > size-p.Size || !oneSum.MatchString(p.Sum) {
			return "", nil, bad
		}
		parts[p.Sum] = Part{Of: f, At: p.At, Size: p.Size, Say: Arrived(name)}
	}
	return string(m[1]), parts, nil
}

// Arrived is what a person reads when this file of an AI has arrived
func Arrived(name string) string {
	if name == "model" {
		return "It has fetched the AI model."
	}
	return ""
}

// AIList packs such a list, and gives what the start line has to say about it
func AIList(text []byte, modelMB int64) (block []byte, line string) {
	block = make([]byte, listRoom)
	binary.LittleEndian.PutUint32(block, uint32(copy(block[4:], text)))
	return block, fmt.Sprintf("%d:%x", max(1, modelMB), sha256.Sum256(block))
}
