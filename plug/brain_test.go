package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"testing"

	"bytesos/ai"
	wire "bytesos/cable"
)

const (
	newOne = "flags\t: ssse3 cx16 sse4_2 popcnt avx2 fma f16c bmi1 bmi2 abm movbe\n"
	oldOne = "flags\t: ssse3 cx16 sse4_2 popcnt\n"
	tooOld = "flags\t: ssse3 cx16\n"
)

func TestCarriesAI(t *testing.T) {
	sum := strings.Repeat("a", 64)
	for line, mb := range map[string]int{
		"quiet plug.ai=521:" + sum + " plug.carried": 521, "quiet": 0, "plug.ai=": 0, "plug.ai=0:" + sum: 0, "plug.ai=-4:" + sum: 0,
		"plug.ai=521:" + sum[1:]: 0, "plug.ai=521": 0, "plug.ai=99999999999999999999:" + sum: 0, "xplug.ai=521:" + sum: 0,
	} {
		if n, s := carriesAI(line); n != mb || (s == sum) != (mb != 0) {
			t.Errorf("%q gives %d %q", line, n, s)
		}
	}
}

// carrier is a drive with a list behind its partition
func carrier(t *testing.T, list string) (drive []byte, sum string) {
	t.Helper()
	const sectors = 16065 - firstPart
	b := make([]byte, 16<<20)
	b[510], b[511] = 0x55, 0xaa
	copy(b[markAt:], mark)
	b[446+4] = 0x0c
	binary.LittleEndian.PutUint32(b[446+8:], firstPart)
	binary.LittleEndian.PutUint32(b[446+12:], sectors)
	at := (16065*sector + 1<<20 - 1) >> 20 << 20
	binary.LittleEndian.PutUint32(b[at:], uint32(len(list)))
	copy(b[at+4:], list)
	s := sha256.Sum256(b[at : at+loadRoom])
	return b, hex.EncodeToString(s[:])
}

func TestLoadOn(t *testing.T) {
	x := strings.Repeat("b", 64)
	good := `{"model":{"at":9437184,"size":1048576,"sum":"` + x + `"},"v2":{"at":10485760,"size":10,"sum":"` + strings.Repeat("c", 64) + `"}}`
	b, sum := carrier(t, good)
	l, err := loadOn(bytes.NewReader(b), sum)
	if err != nil || l["model"].Size != 1<<20 || l["v2"].At != 10<<20 {
		t.Fatal(l, err)
	}
	for name, change := range map[string]func(b []byte) []byte{
		"one letter of the list": func(b []byte) []byte { b[bytes.Index(b, []byte("9437184"))]++; return b },
		"behind the list":        func(b []byte) []byte { b[bytes.Index(b, []byte("}}"))+100]++; return b },
		"no table":               func(b []byte) []byte { b[510] = 0; return b },
		"another start":          func(b []byte) []byte { b[446+8]++; return b },
		"a short drive":          func(b []byte) []byte { return b[:8<<20] },
		"nothing":                func([]byte) []byte { return nil },
	} {
		if l, err := loadOn(bytes.NewReader(change(bytes.Clone(b))), sum); !errors.Is(err, errNotOurs) {
			t.Error(name, l, err)
		}
	}
	for _, list := range []string{"", "[]", `{"model":{"at":0,"size":5,"sum":"` + x + `"}}`, `{"model":{"at":9437184,"size":-1,"sum":"` + x + `"}}`,
		`{"model":{"at":9437184,"size":9223372036854775807,"sum":"` + x + `"}}`, `{"model":{"at":9437184,"size":5,"sum":"../../x"}}`} {
		b, sum := carrier(t, list)
		if l, err := loadOn(bytes.NewReader(b), sum); err == nil {
			t.Error("a list that cannot be:", list, l)
		}
	}
	b, _ = carrier(t, good)
	at := bytes.Index(b, []byte(`{"model"`)) - 4
	binary.LittleEndian.PutUint32(b[at:], loadRoom)
	s := sha256.Sum256(b[at : at+loadRoom])
	if l, err := loadOn(bytes.NewReader(b), hex.EncodeToString(s[:])); err == nil {
		t.Error("a length that cannot be", l)
	}

	j, need, err := l.job(oldOne, 2, 4000)
	if err != nil || j.Run[0] != "llama-server" || j.Files["model.gguf"] != x || j.Files["llama-server"] != strings.Repeat("c", 64) || len(need) != 2 || !j.Again || j.Keep {
		t.Error(j, need, err)
	}
	if j, _, err := l.job(newOne, 2, 4000); err != nil || j.Files["llama-server"] != strings.Repeat("c", 64) {
		t.Error("a newer processor can do with the older program", j, err)
	}
	for _, c := range []struct {
		cpu    string
		memory int
	}{{tooOld, 4000}, {oldOne, 500}} {
		if j, _, err := l.job(c.cpu, 2, c.memory); err == nil {
			t.Error(c, j)
		}
	}
}

func TestBrainSays(t *testing.T) {
	var b brain
	for _, c := range []struct {
		mb, memory int
		cpu, works string
		line       string
		wakes      bool
	}{
		{0, 4000, newOne, "", "", false}, {521, 4000, newOne, "ai", "", false}, {521, 4000, newOne, "other", "on the drive", true},
		{521, 900, newOne, "", "Too little memory", false}, {521, 4000, tooOld, "", "too old", false},
	} {
		if line, wakes := b.says(c.mb, false, c.cpu, c.memory, []string{c.works}); wakes != c.wakes || !strings.Contains(line, c.line) || (line == "") != (c.line == "") {
			t.Error(c, line, wakes)
		}
	}
	if !b.begin() || b.begin() {
		t.Error("two at once")
	}
	if !b.at(40) || b.at(40) {
		t.Error("a change is one time")
	}
	if line, wakes := b.says(521, false, newOne, 4000, nil); wakes || !strings.Contains(line, "40 %") {
		t.Error(line, wakes)
	}
	b.end(errors.New("it arrived damaged"))
	if line, _ := new(brain).says(521, true, newOne, 4000, nil); !strings.HasPrefix(line, "The other computer has it") {
		t.Error(line)
	}
	if line, wakes := b.says(521, false, newOne, 4000, nil); !wakes || line != "It arrived damaged" {
		t.Error(line, wakes)
	}
	if !b.begin() {
		t.Error("not again")
	}
	if line, _ := b.says(521, false, newOne, 4000, nil); !strings.Contains(line, " 0 %") {
		t.Error(line)
	}
}

func TestSticksOnly(t *testing.T) {
	if !slices.Contains(onlyOnSticks, "ai.cfg") {
		t.Error("a disk would look for the AI of a stick")
	}
	if s := nextLine("quiet plug.ai=5:"+strings.Repeat("a", 64)+" x", "1", ""); strings.Contains(s, "plug.ai") {
		t.Error(s)
	}
}

func TestBring(t *testing.T) {
	bad := errors.New("it does not fit")
	without := func(most int) func([]piece) error {
		return func(need []piece) error {
			if len(need) > most {
				return bad
			}
			return nil
		}
	}
	for _, c := range []struct {
		what         string
		files, tries int // of the job at the end
		fails        bool
		get          func(need []piece) error
	}{
		{"all is well", 4, 1, false, func([]piece) error { return nil }},
		{"no program for the next one", 3, 2, false, without(3)},
		{"and no wishes", 2, 3, false, without(2)},
		{"the program is damaged", 2, 3, true, func([]piece) error { return bad }},
	} {
		j := Job{Files: map[string]string{ai.Program: "a", ai.Model: "b", ai.Wishes: "c", ai.Other(ai.New): "d"}}
		all, tries := []piece{{Sum: "a"}, {Sum: "b"}, {Sum: "c"}, {Sum: "d"}}, 0
		err := j.bring(spare, all, func(need []piece) error { tries++; return c.get(need) }, t.Logf)
		if len(j.Files) != c.files || tries != c.tries || (err != nil) != c.fails || all[3].Sum != "d" || c.files == 3 && j.Files[ai.Wishes] == "" {
			t.Error(c.what, j.Files, tries, err)
		}
	}
	// What the job needs itself does not stay away, whatever else it is good for
	j, tries := Job{Files: map[string]string{ai.Program: "a", ai.Other(ai.Old): "a"}}, 0
	if err := j.bring(spare, []piece{{Sum: "a"}}, func([]piece) error { tries++; return bad }, t.Logf); err != bad || tries != 1 {
		t.Error("nothing to leave out:", err, tries)
	}
}

// A newer computer that works with the older program must not say that it is the newer one
func TestPassOnOlder(t *testing.T) {
	sum := func(c string) string { return strings.Repeat(c, 64) }
	l := load{"model": {1 << 20, 5 << 20, sum("a")}, ai.Old: {1 << 20, 18 << 20, sum("b")}}
	j, need, err := l.job(newOne, 2, 4000)
	if err != nil || len(need) != 2 {
		t.Fatal(need, err)
	}
	text, _, _ := passOn(j, ai.New, func(string) int64 { return 5 << 20 })
	block, line := wire.AIList(text, 5)
	_, s := carriesAI("quiet " + wire.AI + line)
	if l, err = listOf(block, s); err != nil || l[ai.Old].Sum != sum("b") {
		t.Fatal(l, err)
	}
	for _, cpu := range []string{newOne, oldOne} {
		if j, _, err := l.job(cpu, 2, 4000); err != nil || j.Files[ai.Program] != sum("b") {
			t.Error(j, err)
		}
	}
}

// What works here must work on the next computer as well, and nothing else goes along
func TestPassOn(t *testing.T) {
	sum := func(c string) string { return strings.Repeat(c, 64) }
	sizes := map[string]int64{sum("a"): 500 << 20, sum("b"): 18 << 20, sum("c"): 17 << 20, sum("d"): 60 << 20, sum("e"): 5}
	size := func(s string) int64 { return sizes[s] }
	all := map[string]string{ai.Model: sum("a"), ai.Program: sum("b"), ai.Other(ai.Old): sum("c"), ai.Wishes: sum("d"), "diary.txt": sum("e")}
	text, mb, need := passOn(Job{Files: all}, ai.New, size)
	if mb != 500 || len(need) != 4 || strings.Contains(string(text), sum("e")) {
		t.Fatal(mb, need, string(text))
	}
	block, line := wire.AIList(text, mb)
	n, s := carriesAI("quiet " + wire.AI + line)
	l, err := listOf(block, s)
	if err != nil || n != 500 || len(l) != 4 {
		t.Fatal(n, l, err)
	}
	for cpu, program := range map[string]string{newOne: sum("b"), oldOne: sum("c")} {
		j, need, err := l.job(cpu, 2, 4000)
		if err != nil || j.Files[ai.Program] != program || len(need) != 4 || len(j.Files) != 4 {
			t.Error(cpu, j, need, err)
		}
		for name, s := range j.Files {
			if !goodFile.MatchString(name) || !slices.ContainsFunc(need, func(p piece) bool { return p.Sum == s }) {
				t.Error(name, "does not come along")
			}
		}
	}
	// An older one had no program for others, and passes on what it has
	for v, works := range map[string][2]bool{ai.New: {true, false}, ai.Old: {true, true}} {
		text, mb, _ := passOn(Job{Files: map[string]string{ai.Model: sum("a"), ai.Program: sum("b")}}, v, size)
		block, line := wire.AIList(text, mb)
		_, s := carriesAI(wire.AI + line)
		l, err := listOf(block, s)
		if err != nil {
			t.Fatal(err)
		}
		for i, cpu := range []string{newOne, oldOne} {
			if _, _, err := l.job(cpu, 2, 4000); (err == nil) != works[i] {
				t.Error(v, cpu, err)
			}
		}
	}
	for _, files := range []map[string]string{nil, {ai.Model: sum("a")}, {ai.Program: sum("b")}, {ai.Model: sum("f"), ai.Program: sum("b")}, {ai.Model: "../x", ai.Program: sum("b")}} {
		if text, _, need := passOn(Job{Files: files}, ai.New, size); text != nil || need != nil {
			t.Error("half an AI goes along", files)
		}
	}
}
