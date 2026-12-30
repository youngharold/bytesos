package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"math/rand"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// layOn pretends to be the kernel: what it shows is a copy of what lies on the disk
func layOn(t *testing.T, s *workshop, f *os.File) *int {
	hidden := new(int)
	s.lay = func(sum string, p lies) (string, func(), error) {
		file := filepath.Join(t.TempDir(), "it")
		o, err := os.Create(file)
		if err != nil {
			return "", nil, err
		}
		defer o.Close()
		_, err = io.Copy(o, io.NewSectionReader(f, p.At, p.Size))
		return file, func() { *hidden++ }, err
	}
	return hidden
}

func large(n int, seed int64) (string, string) {
	b := make([]byte, n)
	rand.New(rand.NewSource(seed)).Read(b)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), string(b)
}

func TestStays(t *testing.T) {
	t.Parallel()
	pretend := func(string, io.Writer) (func() error, func(), error) { return runs() }
	const size = 2 << 30
	f, many := bigPaper(t, size), 1<<30
	next := func() (*workshop, *httptest.Server) {
		s, h := shopOf(t, pretend)
		onPaper(t, s, f, size, &many)
		layOn(t, s, f)
		s.goOn("")
		return s, h
	}
	s, h := next()
	put := func(sum, b string) (int, string) {
		t.Helper()
		return send(t, "PUT", h.URL+"/part?to=disk&sum="+sum, b)
	}
	program, _ := partOf(t, h.URL, 5000, 1)
	model, b := large(staySize+4097, 2)
	if c, a := put(model, ""); c != 404 {
		t.Fatal(c, a)
	}
	if _, a := send(t, "GET", h.URL+"/room?sum="+model, ""); !strings.Contains(a, `"here":false`) || strings.Contains(a, "loaded") {
		t.Fatal(a)
	}
	if c, a := put(model, "x"+b[1:]); c == 200 || len(s.stays) != 0 {
		t.Fatal(c, a, s.stays)
	}
	if c, a := put(model, b); c != 200 {
		t.Fatal(c, a)
	}
	if _, err := os.Stat(filepath.Join(s.dir, "parts", model)); err == nil {
		t.Fatal("it is in the memory as well")
	}
	if c, a := send(t, "PUT", h.URL+"/work?name=ai", fmt.Sprintf(`{"files":{"p":%q,"m":%q},"run":["p"],"memory_mb":9223372036854775807,"percent":50,"files_mb":17}`, program, model)); c == 200 || !strings.Contains(a, "so much memory") {
		t.Fatal(c, a)
	}
	if c, a := put(model, ""); c != 200 { // and need not come again
		t.Fatal(c, a)
	}
	if _, a := send(t, "GET", h.URL+"/room?sum="+model, ""); !strings.Contains(a, `"here":true`) {
		t.Fatal(a)
	}
	job := func(more string) string {
		return `{"files":{"p":"` + program + `","m":"` + model + `"},"run":["p"],"memory_mb":9,"percent":5` + more + `}`
	}
	if c, a := send(t, "PUT", h.URL+"/work?name=ai", job(`,"keep":true,"files_mb":3`)); c != 200 || !strings.Contains(a, "also after") {
		t.Fatal(c, a)
	}
	at := s.stays[model].lies
	is := func(pages int) {
		t.Helper()
		w := s.running("ai")
		if w == nil || w.in.pages != pages || w.in.Files["m"] != s.stays[model].path || w.in.Files["p"] != filepath.Join(s.dir, "parts", program) {
			t.Fatalf("%+v", w)
		}
		if got, _ := os.ReadFile(w.in.Files["m"]); string(got) != b {
			t.Fatal("it is not what was sent")
		}
	}
	is(3)
	k, err := keptOn(f, size, shelfTestKeep)
	if err != nil || k.Parts[model] != at {
		t.Fatal("it lies there twice", err, k.Parts, at)
	}
	// Pages that only the check has left there do not take the room of a job
	cooled := 0
	s.forgets = func(path string) { cooled++ }
	s.free = func() int { return 175 + 30*cooled }
	if c, a := send(t, "PUT", h.URL+"/work?name=second", job(`,"files_mb":3`)); c != 200 || cooled != 1 {
		t.Fatal(c, a, cooled)
	}
	if c, a := send(t, "PUT", h.URL+"/work?name=more", strings.Replace(job(""), `:9,`, `:99,`, 1)); c == 200 || cooled != 2 {
		t.Fatal(c, a, cooled)
	}
	s.free = func() int { return 1000 }
	if c, a := send(t, "DELETE", h.URL+"/work?name=second", ""); c != 200 {
		t.Fatal(c, a)
	}
	// The next one gets its own place, also when nobody keeps it yet
	other, b2 := large(staySize, 3)
	if c, a := put(other, b2); c != 200 {
		t.Fatal(c, a)
	}
	if o := s.stays[other].lies; o.At < at.At+at.Size && at.At < o.At+o.Size {
		t.Fatal(o, at)
	}
	s.stays[other].last = time.Now().Add(-2 * stayFor)
	s.stays[model].last = s.stays[other].last
	if s.tidy(); s.stays[other] != nil || s.stays[model] == nil {
		t.Fatal(s.stays)
	}
	s.settled()

	// The computer starts again, and the model does not go through its memory
	s, h = next()
	is(3)
	if _, err := os.Stat(filepath.Join(s.dir, "parts", model)); err == nil {
		t.Fatal("it is in the memory")
	}
	s.settled()
	// A job from before there was this: room for the whole file, and it is not in the memory twice
	if c, a := send(t, "DELETE", h.URL+"/work?name=ai", ""); c != 200 {
		t.Fatal(c, a)
	}
	if c, a := send(t, "PUT", h.URL+"/work?name=ai", job(`,"keep":true`)); c != 200 {
		t.Fatal(c, a)
	}
	is(17)
	s.settled()
	s, h = next()
	is(17)
	s.settled()

	// Something else behind its end, as older versions left it: nobody shows that to a program
	f.WriteAt([]byte("x"), at.At+at.Size+5)
	s, h = next()
	if w := s.running("ai"); w == nil || w.in.pages != 0 || w.in.Files["m"] != filepath.Join(s.dir, "parts", model) {
		t.Fatalf("%+v", w)
	}
	s.settled()
	f.WriteAt([]byte{0}, at.At+at.Size+5)
	f.WriteAt([]byte("damage"), at.At+99)
	s, h = next()
	if _, a := send(t, "GET", h.URL+"/work", ""); !strings.Contains(a, "gives back something else") {
		t.Fatal(a)
	}
}

// Another home begins: what the one before had on this disk is not its business
func TestStaysOfAnother(t *testing.T) {
	t.Parallel()
	const size = 1 << 30
	f, many := bigPaper(t, size), 1<<30
	s, h := shopOf(t, func(string, io.Writer) (func() error, func(), error) { return runs() })
	onPaper(t, s, f, size, &many)
	hidden := layOn(t, s, f)
	s.belongsTo("one", nil)
	model, b := large(staySize, 2)
	if c, a := send(t, "PUT", h.URL+"/part?to=disk&sum="+model, b); c != 200 {
		t.Fatal(c, a)
	}
	s.belongsTo("two", nil)
	if c, _ := send(t, "GET", h.URL+"/part?sum="+model, ""); c != 404 || *hidden != 1 || len(s.stays) != 0 {
		t.Fatal(c, *hidden)
	}
	// Whoever is still sending for the one before is told so
	r, w := io.Pipe()
	done := make(chan error)
	go func() { done <- s.receive(model, staySize, r) }()
	io.WriteString(w, b[:1000])
	s.belongsTo("three", nil)
	go io.WriteString(w, b[1000:]) // nobody may want to hear the end of it
	if err := <-done; err != errMoved || len(s.stays) != 0 {
		t.Fatal(err)
	}
	// The same one twice at a time
	r, w = io.Pipe()
	go func() { done <- s.receive(model, staySize, r) }()
	io.WriteString(w, b[:1000])
	if err := s.receive(model, staySize, strings.NewReader(b)); err == nil || !strings.Contains(err.Error(), "on its way") {
		t.Fatal(err)
	}
	if err := s.show(model, lies{Size: staySize}, nil); err != errComing { // nor may anybody say that it is there
		t.Fatal(err)
	}
	s.leave(model, nil)
	io.WriteString(w, b[1000:])
	if err := <-done; err != nil || s.stays[model] == nil || s.stays[model].path == "" {
		t.Fatal(err)
	}
	// Nobody uses it, so it makes room for a larger one
	next, b2 := large(3*staySize, 4)
	from, _ := shelfOf(size, shelfTestKeep)
	small := (from+3*staySize+1<<20)>>20<<20 + 33*sector + 2*littleRoom
	s.read = func(do func(d io.ReaderAt, size, keep int64) error) error { return do(f, small, shelfTestKeep) }
	if _, a := send(t, "GET", h.URL+"/room?sum="+next, ""); !strings.Contains(a, `{"room_mb":4`) {
		t.Fatal(a)
	}
	if c, a := send(t, "PUT", h.URL+"/part?to=disk&sum="+next, b2); c != 200 || len(s.stays) != 1 || *hidden != 2 {
		t.Fatal(c, a, *hidden)
	}
	s.disk, s.read = nil, nil
	if c, a := send(t, "GET", h.URL+"/room?sum="+model, ""); c == 200 {
		t.Fatal(a)
	}
}

// The power goes away while a large file comes. The jobs that are there still work.
func TestStaysAndPowerCuts(t *testing.T) {
	t.Parallel()
	pretend := func(string, io.Writer) (func() error, func(), error) { return runs() }
	const size = 1 << 30
	model, b := large(2*stayPiece+1, 2) // three pieces
	for left := 1; left < 5; left++ {
		f, many := bigPaper(t, size), 1<<30
		s, h := shopOf(t, pretend)
		onPaper(t, s, f, size, &many)
		layOn(t, s, f)
		a, _ := partOf(t, h.URL, 5000, 1)
		if c, a := send(t, "PUT", h.URL+"/work?name=one", `{"files":{"p":"`+a+`"},"run":["p"],"memory_mb":9,"percent":5,"keep":true}`); c != 200 {
			t.Fatal(a)
		}
		many = left
		if c, a := send(t, "PUT", h.URL+"/part?to=disk&sum="+model, b); (c == 200) != (left > 3) {
			t.Fatal(left, c, a)
		}
		many = 1 << 30
		s, h = shopOf(t, pretend)
		onPaper(t, s, f, size, &many)
		layOn(t, s, f)
		if s.goOn(""); s.running("one") == nil {
			t.Fatal(left, s.kept)
		}
		if c, a := send(t, "PUT", h.URL+"/part?to=disk&sum="+model, b); c != 200 {
			t.Fatal(left, a)
		}
	}
}

func TestWidest(t *testing.T) {
	k := Kept{Parts: map[string]lies{"a": {At: 10 << 20, Size: 5}, "b": {At: 40 << 20, Size: 1 << 20}}}
	if n := k.widest(4<<20, 50<<20); n != 29<<20 {
		t.Fatal(n >> 20)
	}
	if n := (Kept{}).widest(4<<20, 50<<20); n != 46<<20 {
		t.Fatal(n >> 20)
	}
}

// What Linux makes of it is tested in tools/pool-test.sh. Here only what it would not say
func TestStayImage(t *testing.T) {
	b := stayImage(5<<30 + 1)
	if len(b) != stayBlock || binary.LittleEndian.Uint32(b[1024:]) != 0xe0f5e1e2 || bytes.Count(b, []byte(stayName)) != 1 {
		t.Fatal(len(b))
	}
	if n := binary.LittleEndian.Uint32(b[1024+128+64:]); n != 5<<18+1 {
		t.Fatal(n)
	}
}

// What is promised to the others is not there for a new job, but what its own older one has is
func TestSpare(t *testing.T) {
	now := map[string]int{"ai": 100, "mail": 7}
	s := &workshop{free: func() int { return 1000 }, used: func(n string) (int, float64) { return now[n], 0 }, all: map[string]*work{
		"ai":   {w: Worker{Runs: true}, job: Job{MemoryMB: 300}, in: inside{pages: 50}},
		"mail": {w: Worker{Runs: true}, job: Job{MemoryMB: 500}},
		"done": {w: Worker{Starts: 1}, job: Job{MemoryMB: 500}},
	}}
	for job, want := range map[string]int{"": 1000 - 250 - 493 - spareMB, "part": 1000 - 250 - 493 - spareMB, "ai": 1100 - 493 - spareMB, "mail": 1007 - 250 - spareMB, "done": 1000 - 250 - 493 - spareMB} {
		if mb := s.spare(job); mb != want {
			t.Error(job, mb, want)
		}
	}
}
