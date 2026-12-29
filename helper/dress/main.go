// dress puts into a finished Windows program what Go does not write by itself:
// that it needs the yes of an administrator, its name and version, and that
// Windows loads all of it at the start, because the drive it comes from can be
// pulled out. Links are in docs/helper.md.
package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"unicode/utf16"
)

const manifest = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <description>BytesOS helper</description>
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3"><security><requestedPrivileges>
    <requestedExecutionLevel level="requireAdministrator" uiAccess="false"/>
  </requestedPrivileges></security></trustInfo>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1"><application>
    <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>
  </application></compatibility>
</assembly>
`

var le = binary.LittleEndian

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: dress PROGRAM VERSION, for example 0.1.0")
	}
	b, err := os.ReadFile(os.Args[1])
	if err == nil {
		b, err = dress(b, os.Args[2])
	}
	if err == nil {
		err = os.WriteFile(os.Args[1], b, 0o755)
	}
	if err != nil {
		log.Fatal(err)
	}
}

func up(n, to uint32) uint32 { return (n + to - 1) / to * to }

func dress(b []byte, version string) ([]byte, error) {
	if len(b) < 0x40 || string(b[:2]) != "MZ" {
		return nil, errors.New("that is no program for Windows")
	}
	pe := int(le.Uint32(b[0x3c:]))
	if len(b) < pe+24+240 || string(b[pe:pe+4]) != "PE\x00\x00" || le.Uint16(b[pe+24:]) != 0x20b {
		return nil, errors.New("that is no 64-bit program for Windows")
	}
	opt := pe + 24
	n := int(le.Uint16(b[pe+6:]))
	table := opt + int(le.Uint16(b[pe+20:]))
	align, fileAlign, headers := le.Uint32(b[opt+32:]), le.Uint32(b[opt+36:]), int(le.Uint32(b[opt+60:]))
	if le.Uint32(b[opt+112+16:]) != 0 {
		return nil, errors.New("it is dressed already")
	}
	at := table + 40*n
	if at+40 > headers || !bytes.Equal(b[at:at+40], make([]byte, 40)) {
		return nil, errors.New("there is no room for one more section")
	}
	last := b[at-40 : at]
	where := up(le.Uint32(last[12:])+max(le.Uint32(last[8:]), le.Uint32(last[16:])), align)

	info, err := versionInfo(version)
	if err != nil {
		return nil, err
	}
	res := resources(where, []resource{{16, info}, {24, []byte(manifest)}})
	b = append(b, make([]byte, up(uint32(len(b)), fileAlign)-uint32(len(b)))...)
	start := uint32(len(b))
	b = append(b, res...)
	b = append(b, make([]byte, up(uint32(len(res)), fileAlign)-uint32(len(res)))...)

	s := b[at : at+40]
	copy(s, ".rsrc")
	le.PutUint32(s[8:], uint32(len(res)))
	le.PutUint32(s[12:], where)
	le.PutUint32(s[16:], uint32(len(b))-start)
	le.PutUint32(s[20:], start)
	le.PutUint32(s[36:], 0x40000040) // can be read, holds data
	le.PutUint16(b[pe+6:], uint16(n+1))
	le.PutUint32(b[opt+112+16:], where)
	le.PutUint32(b[opt+112+20:], uint32(len(res)))
	le.PutUint32(b[opt+8:], le.Uint32(b[opt+8:])+uint32(len(b))-start)
	le.PutUint32(b[opt+56:], up(where+uint32(len(res)), align))
	const fromDrive, fromNet = 0x0400, 0x0800 // load it all first when it is on a drive that can be taken away
	le.PutUint16(b[pe+22:], le.Uint16(b[pe+22:])|fromDrive|fromNet)
	le.PutUint32(b[opt+64:], 0)
	le.PutUint32(b[opt+64:], checksum(b))
	return b, nil
}

// checksum as Windows counts it: a sum of 16-bit words with the carry added, and the length
func checksum(b []byte) uint32 {
	sum := uint32(0)
	for i := 0; i < len(b); i += 2 {
		w := uint32(b[i])
		if i+1 < len(b) {
			w |= uint32(b[i+1]) << 8
		}
		sum += w
		sum = sum&0xffff + sum>>16
	}
	return sum + uint32(len(b))
}

type resource struct {
	kind uint32
	data []byte
}

// resources makes the tree that Windows expects: kind, then name 1, then the
// language, then the data. The kinds have to be in order.
func resources(where uint32, all []resource) []byte {
	const dir, entry, leaf = 16, 8, 16
	n := uint32(len(all))
	folder := func(b []byte, entries uint32) []byte {
		b = append(b, make([]byte, dir)...)
		le.PutUint16(b[len(b)-2:], uint16(entries))
		return b
	}
	add := func(b []byte, v ...uint32) []byte {
		for _, x := range v {
			b = le.AppendUint32(b, x)
		}
		return b
	}
	names := dir + n*entry
	languages := names + n*(dir+entry)
	leaves := languages + n*(dir+entry)
	data := up(leaves+n*leaf, 8)
	const isFolder, english = 1 << 31, 0x409
	b := folder(nil, n)
	for i, r := range all {
		b = add(b, r.kind, isFolder|names+uint32(i)*(dir+entry))
	}
	for i := range all {
		b = add(folder(b, 1), 1, isFolder|languages+uint32(i)*(dir+entry))
	}
	for i := range all {
		b = add(folder(b, 1), english, leaves+uint32(i)*leaf)
	}
	at := data
	for _, r := range all {
		b = add(b, where+at, uint32(len(r.data)), 0, 0)
		at += up(uint32(len(r.data)), 8)
	}
	for _, r := range all {
		b = append(b, make([]byte, up(uint32(len(b)), 8)-uint32(len(b)))...)
		b = append(b, r.data...)
	}
	return b
}

func letters(s string) (b []byte) {
	for _, u := range utf16.Encode([]rune(s + "\x00")) {
		b = le.AppendUint16(b, u)
	}
	return
}

// block is the one form that everything in a version has
func block(key string, text bool, value []byte, inner ...[]byte) []byte {
	b := append(make([]byte, 6), letters(key)...)
	pad := func() { b = append(b, make([]byte, up(uint32(len(b)), 4)-uint32(len(b)))...) }
	pad()
	b = append(b, value...)
	for _, i := range inner {
		pad()
		b = append(b, i...)
	}
	le.PutUint16(b, uint16(len(b)))
	le.PutUint16(b[2:], uint16(len(value)))
	if text {
		le.PutUint16(b[2:], uint16(len(value)/2)) // in letters
		le.PutUint16(b[4:], 1)
	}
	return b
}

func versionInfo(version string) ([]byte, error) {
	var a, b, c uint32
	if n, err := fmt.Sscanf(version, "%d.%d.%d", &a, &b, &c); n != 3 || err != nil || a|b|c > 0xffff {
		return nil, errors.New("a version looks like 0.1.0")
	}
	fixed := []byte{}
	for _, v := range []uint32{0xfeef04bd, 0x10000, a<<16 | b, c << 16, a<<16 | b, c << 16, 0x3f, 0, 0x40004, 1, 0, 0, 0} {
		fixed = le.AppendUint32(fixed, v)
	}
	var words [][]byte
	for _, w := range [][2]string{{"FileDescription", "BytesOS helper"}, {"FileVersion", version}, {"LegalCopyright", "GPL-2.0-only, bytesos.org"},
		{"OriginalFilename", "helper.exe"}, {"ProductName", "BytesOS"}, {"ProductVersion", version}} {
		words = append(words, block(w[0], true, letters(strings.TrimSpace(w[1]))))
	}
	return block("VS_VERSION_INFO", false, fixed,
		block("StringFileInfo", true, nil, block("040904B0", true, nil, words...)),
		block("VarFileInfo", true, nil, block("Translation", false, []byte{0x09, 0x04, 0xb0, 0x04}))), nil
}
