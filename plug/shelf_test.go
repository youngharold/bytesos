package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// cut is a disk whose power goes away after some writes: the last one arrives
// only in part, and nothing after it
type cut struct {
	paper
	left *int
}

var errCut = errors.New("no power")

func (c cut) WriteAt(b []byte, at int64) (int, error) {
	if *c.left <= 0 {
		return 0, errCut
	}
	if *c.left--; *c.left == 0 {
		c.paper.WriteAt(b[:len(b)/2/sector*sector], at)
		return 0, errCut
	}
	return c.paper.WriteAt(b, at)
}

const shelfTestKeep = 10 << 20

func onPaper(t *testing.T, s *workshop, f *os.File, size int64, left *int) {
	s.disk = func(do func(d disk, size, keep int64) error) error {
		return do(cut{paper{f}, left}, size, shelfTestKeep)
	}
	s.read = func(do func(d io.ReaderAt, size, keep int64) error) error { return do(f, size, shelfTestKeep) }
	t.Cleanup(func() { // what still runs must not hold the test
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, w := range s.all {
			select {
			case <-w.stop:
			default:
				close(w.stop)
			}
		}
	})
}

func bigPaper(t *testing.T, size int64) *os.File {
	f, err := os.Create(filepath.Join(t.TempDir(), "disk"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
	return f
}

func partOf(t *testing.T, url string, n int, seed int64) (sum string, b []byte) {
	b = make([]byte, n)
	rand.New(rand.NewSource(seed)).Read(b)
	h := sha256.Sum256(b)
	sum = hex.EncodeToString(h[:])
	if c, a := send(t, "PUT", url+"/part?sum="+sum, string(b)); c != 200 {
		t.Fatal(a)
	}
	return
}

func TestJobsStay(t *testing.T) {
	pretend := func(string, io.Writer) (func() error, func(), error) { return runs() }
	const size = 2 << 30
	f, many := bigPaper(t, size), 1<<30
	s, h := shopOf(t, pretend)
	onPaper(t, s, f, size, &many)
	a, bytesA := partOf(t, h.URL, 3<<20+17, 1)
	b, _ := partOf(t, h.URL, 5000, 2)
	job := func(sum, more string) string {
		return `{"files":{"p":"` + sum + `"},"run":["p"],"memory_mb":9,"percent":5` + more + `}`
	}
	if c, a := send(t, "PUT", h.URL+"/work?name=one", job(a, `,"keep":true`)); c != 200 || !strings.Contains(a, "also after") {
		t.Fatal(c, a)
	}
	if c, a := send(t, "PUT", h.URL+"/work?name=two", job(b, "")); c != 200 || a != "it works\n" {
		t.Fatal(c, a)
	}
	next := func(wait string) (*workshop, string) { // the computer starts again
		s, h := shopOf(t, pretend)
		onPaper(t, s, f, size, &many)
		s.goOn(wait)
		_, all := send(t, "GET", h.URL+"/work", "")
		return s, all + h.URL
	}
	s, all := next("")
	got, err := os.ReadFile(filepath.Join(s.dir, "parts", a))
	if err != nil || !bytes.Equal(got, bytesA) || !strings.Contains(all, `"one","runs":true`) || !strings.Contains(all, `"kept":true`) || strings.Contains(all, "two") {
		t.Fatal(err, all)
	}
	s.settled()
	// The phone is on the cable: nothing runs, but home sees it
	if s, all := next("it waits"); len(s.all) != 0 || !strings.Contains(all, `"ended":"it waits"`) {
		t.Fatal(all)
	}
	// Whatever stops this computer again and again gets a rest
	for i := range 9 {
		s, all := next("")
		if rests := (i+1)%3 == 0; rests != (len(s.all) == 0) || rests != strings.Contains(all, "last two starts") {
			t.Fatal(i, all)
		}
	}
	// A disk that forgets
	f.WriteAt([]byte("damage"), placeAt(shelfTestKeep, 3)+2*listRoom+1<<20)
	s, all = next("it waits")
	s.settled()
	if s, all = next(""); len(s.all) != 0 || !strings.Contains(all, "arrived damaged") {
		t.Fatal(all)
	}
	// Home sends it again, and that repairs it
	url := all[strings.LastIndex(all, "http"):]
	partOf(t, url, 3<<20+17, 1)
	if c, a := send(t, "PUT", url+"/work?name=one", job(a, `,"keep":true`)); c != 200 || !strings.Contains(a, "also after") {
		t.Fatal(c, a)
	}
	if s, all = next(""); len(s.all) != 1 {
		t.Fatal(all)
	}
	url = all[strings.LastIndex(all, "http"):]
	if c, a := send(t, "DELETE", url+"/work?name=one", ""); c != 200 {
		t.Fatal(c, a)
	}
	if s, all = next(""); len(s.all) != 0 || !strings.HasPrefix(all, "[]") {
		t.Fatal("it is still there", all)
	}
	// No room, or no disk
	s, h = shopOf(t, pretend)
	small := placeAt(shelfTestKeep, 3) + 2*listRoom + 2<<20 + 2*littleRoom + 33*sector
	onPaper(t, s, bigPaper(t, small), small, &many)
	partOf(t, h.URL, 3<<20+17, 1)
	if c, a := send(t, "PUT", h.URL+"/work?name=one", job(a, `,"keep":true`)); c != 200 || !strings.Contains(a, "no room for 4 MB") {
		t.Fatal(c, a)
	}
	if _, all := send(t, "GET", h.URL+"/work", ""); strings.Contains(all, "kept") || !strings.Contains(all, `"runs":true`) {
		t.Fatal(all)
	}
}

func untilTrue(t *testing.T, what string, is func() bool) {
	t.Helper()
	for range 400 {
		if is() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal(what)
}

// A disk that cannot be written must not keep a program running
func TestEndWithoutADisk(t *testing.T) {
	pretend := func(string, io.Writer) (func() error, func(), error) { return runs() }
	const size = 2 << 30
	f, left := bigPaper(t, size), 1<<30
	s, h := shopOf(t, pretend)
	onPaper(t, s, f, size, &left)
	a, _ := partOf(t, h.URL, 5000, 1)
	job := `{"files":{"p":"` + a + `"},"run":["p"],"memory_mb":9,"percent":5`
	if c, x := send(t, "PUT", h.URL+"/work?name=one", job+`,"keep":true}`); c != 200 || !strings.Contains(x, "also after") {
		t.Fatal(c, x)
	}
	left = 0
	if c, x := send(t, "DELETE", h.URL+"/work?name=one", ""); c == 200 || !strings.Contains(x, "it has ended, but it comes back") {
		t.Fatal(c, x)
	}
	s.mu.Lock()
	n := len(s.all)
	s.mu.Unlock()
	if n != 0 {
		t.Fatal("it still runs")
	}
	// The same without keep: home hears that the old one comes back
	if c, x := send(t, "PUT", h.URL+"/work?name=one", job+`}`); c != 200 || !strings.Contains(x, "the one before comes back") {
		t.Fatal(c, x)
	}
	left = 1 << 30
	if c, x := send(t, "DELETE", h.URL+"/work?name=one", ""); c != 200 {
		t.Fatal(c, x)
	}
	if k, err := keptOn(f, size, shelfTestKeep); err != nil || len(k.Jobs) != 0 {
		t.Fatal(k, err)
	}
	// One bad spot in the list does not bring it back
	for copy := range int64(2) {
		f.WriteAt([]byte("damage"), placeAt(shelfTestKeep, 3)+copy*listRoom+40)
		if k, err := keptOn(f, size, shelfTestKeep); err != nil || len(k.Jobs) != 0 {
			t.Fatal(copy, k, err)
		}
		if err := listAt(shelfTestKeep).put(paper{f}, Kept{}); err != nil {
			t.Fatal(err)
		}
		if err := listAt(shelfTestKeep).put(paper{f}, Kept{}); err != nil {
			t.Fatal(err)
		}
	}
}

// While jobs come back from a slow disk, home can end one, send another with
// its name, and start the computer again
func TestWhileJobsComeBack(t *testing.T) {
	pretend := func(string, io.Writer) (func() error, func(), error) { return runs() }
	const size = 2 << 30
	f, left := bigPaper(t, size), 1<<30
	s, h := shopOf(t, pretend)
	onPaper(t, s, f, size, &left)
	var sums []string
	for i, name := range []string{"a", "b", "c"} {
		sum, _ := partOf(t, h.URL, 5000+i, int64(i))
		sums = append(sums, sum)
		if c, x := send(t, "PUT", h.URL+"/work?name="+name, `{"files":{"p":"`+sum+`"},"run":["p"],"memory_mb":9,"percent":5,"keep":true}`); c != 200 || !strings.Contains(x, "also after") {
			t.Fatal(c, x)
		}
	}
	s, h = shopOf(t, pretend)
	onPaper(t, s, f, size, &left)
	quick, slow, reads := s.read, make(chan bool), 0
	s.read = func(do func(d io.ReaderAt, size, keep int64) error) error {
		if reads++; reads == 2 { // the files of the first job
			<-slow
		}
		return quick(do)
	}
	over := make(chan bool)
	go func() { s.goOn(""); close(over) }()
	untilTrue(t, "they do not wait", func() bool { return s.waits("a") && s.waits("b") && s.waits("c") })
	if c, x := send(t, "DELETE", h.URL+"/work?name=b", ""); c != 200 {
		t.Fatal(c, x)
	}
	other, _ := partOf(t, h.URL, 777, 9)
	done := make(chan bool)
	go func() { s.settled(); close(done) }() // a restart on purpose
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a restart has to wait")
	}
	if k, err := keptOn(f, size, shelfTestKeep); err != nil || k.Tries != 0 || len(k.Jobs) != 2 {
		t.Fatal(k, err)
	}
	sent := make(chan string)
	go func() {
		_, x := send(t, "PUT", h.URL+"/work?name=c", `{"files":{"p":"`+other+`"},"run":["p"],"memory_mb":9,"percent":5,"keep":true}`)
		sent <- x
	}()
	time.Sleep(50 * time.Millisecond)
	close(slow)
	if x := <-sent; !strings.Contains(x, "also after") {
		t.Fatal(x)
	}
	<-over
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.all["a"] == nil || s.all["a"].job.Files["p"] != sums[0] || s.all["b"] != nil || s.all["c"] == nil || s.all["c"].job.Files["p"] != other {
		t.Fatal(s.all, s.kept)
	}
}

// A computer without jobs never unlocks its disk for them, and a list that
// cannot be read is said
// Right after a start there is less room than a minute later
func TestRoomComesLater(t *testing.T) {
	pretend := func(string, io.Writer) (func() error, func(), error) { return runs() }
	const size = 2 << 30
	f, many := bigPaper(t, size), 1<<30
	s, h := shopOf(t, pretend)
	onPaper(t, s, f, size, &many)
	a, _ := partOf(t, h.URL, 3<<20, 1)
	b, _ := partOf(t, h.URL, 5000, 2)
	for name, job := range map[string]string{"large": `{"files":{"p":"` + a + `"},"run":["p"],"memory_mb":500,"percent":5,"keep":true}`, "small": `{"files":{"p":"` + b + `"},"run":["p"],"memory_mb":9,"percent":5,"keep":true}`} {
		if c, a := send(t, "PUT", h.URL+"/work?name="+name, job); c != 200 {
			t.Fatal(a)
		}
	}
	for _, comes := range []bool{true, false} {
		s, _ = shopOf(t, pretend)
		onPaper(t, s, f, size, &many)
		s.pause = time.Millisecond
		asked, first := 0, ""
		s.free = func() int { // s.mu is locked
			if s.all["small"] != nil && first == "" {
				first = s.kept["large"]
			}
			if asked++; asked > 9 && comes {
				return 1000
			}
			return 400
		}
		s.goOn("")
		if s.running("small") == nil || first != soon || (s.running("large") != nil) != comes || strings.Contains(s.kept["large"], "it wants 500 MB") == comes {
			t.Fatal(comes, first, s.kept)
		}
		s.settled()
	}
}

func TestNothingToKeep(t *testing.T) {
	pretend := func(string, io.Writer) (func() error, func(), error) { return runs() }
	const size = 2 << 30
	f, left, opened := bigPaper(t, size), 1<<30, 0
	s, h := shopOf(t, pretend)
	onPaper(t, s, f, size, &left)
	write := s.disk
	s.disk = func(do func(d disk, size, keep int64) error) error { opened++; return write(do) }
	s.goOn("")
	s.settled()
	if opened != 0 {
		t.Fatal("the disk was open", opened)
	}
	s.read = func(func(io.ReaderAt, int64, int64) error) error { return errors.New("the disk is broken") }
	s.goOn("")
	if _, all := send(t, "GET", h.URL+"/work", ""); !strings.Contains(all, "cannot be read: the disk is broken") {
		t.Fatal(all)
	}
	if opened != 0 {
		t.Fatal("the disk was open", opened)
	}
}

// Whoever had this computer before cannot leave a job for the next one, also
// not in the time between the new installation and the next start
func TestJobsOfAnotherHome(t *testing.T) {
	pretend := func(string, io.Writer) (func() error, func(), error) { return runs() }
	const size = 2 << 30
	f, left := bigPaper(t, size), 1<<30
	for _, home := range []string{Own{Key: "old"}.mark(), Own{Key: "new"}.mark()} {
		s, h := shopOf(t, pretend)
		s.home = home
		onPaper(t, s, f, size, &left)
		s.goOn("")
		if len(s.all) != 0 || len(s.kept) != 0 {
			t.Fatal("a job of another home", s.kept)
		}
		a, _ := partOf(t, h.URL, 5000, 1)
		if c, x := send(t, "PUT", h.URL+"/work?name=mine", `{"files":{"p":"`+a+`"},"run":["p"],"memory_mb":9,"percent":5,"keep":true}`); c != 200 || !strings.Contains(x, "also after") {
			t.Fatal(c, x)
		}
		if k, err := keptOn(f, size, shelfTestKeep); err != nil || len(k.Jobs) != 1 || k.Home != home {
			t.Fatal(k, err)
		}
	}
}

// The power goes away at any moment while one job takes the place of another
func TestJobsAndPowerCuts(t *testing.T) {
	const size = 2 << 30
	pretend := func(string, io.Writer) (func() error, func(), error) { return runs() }
	seen := map[string]bool{}
	for n := 1; ; n++ {
		f, left := bigPaper(t, size), 1<<30
		s, h := shopOf(t, pretend)
		onPaper(t, s, f, size, &left)
		a, _ := partOf(t, h.URL, 2<<20+1, 1)
		b, _ := partOf(t, h.URL, 1<<20+9, 2)
		for _, sum := range []string{a, b} {
			if c, x := send(t, "PUT", h.URL+"/work?name=j", `{"files":{"p":"`+sum+`"},"run":["p"],"memory_mb":9,"percent":5,"keep":true}`); c != 200 {
				t.Fatal(x)
			}
			if sum == b {
				break
			}
			s.mu.Lock() // it ends, and its place on the disk stays
			w := s.all["j"]
			delete(s.all, "j")
			s.mu.Unlock()
			close(w.stop)
			left = n
		}
		whole := left > 0
		left = 1 << 30
		s, _ = shopOf(t, pretend)
		onPaper(t, s, f, size, &left)
		s.goOn("")
		w := s.all["j"]
		if w == nil {
			t.Fatal("neither the old nor the new one after write", n, s.kept)
		}
		sum := w.job.Files["p"]
		seen[sum] = true
		if whole {
			if sum != b || len(seen) != 2 || n < 4 {
				t.Fatal(n, len(seen))
			}
			return
		}
	}
}

func TestRoomOnTheShelf(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	k := Kept{Parts: map[string]lies{}}
	const from, to = 7 << 20, 300 << 20
	full := 0
	for i := range 5000 {
		if len(k.Parts) > 0 && r.Intn(3) == 0 {
			for sum := range k.Parts {
				delete(k.Parts, sum)
				break
			}
			continue
		}
		n := 1 + r.Int63n(30<<20)
		at, err := k.room(n, from, to)
		if err != nil {
			full++
			continue
		}
		if at < from || at+n > to || at%sector != 0 {
			t.Fatal("outside", at, n)
		}
		for _, p := range k.Parts {
			if at < p.At+p.Size && p.At < at+n {
				t.Fatal("on top of another one", at, n, p)
			}
		}
		k.Parts[time.Duration(i).String()] = lies{at, n}
	}
	if full == 0 {
		t.Fatal("it never was full")
	}
}

// The jobs of whoever had this computer before do not run for the next one
func TestNewOwner(t *testing.T) {
	const size = 2 << 30
	f, image := bigPaper(t, size), drive(3000)
	do := func() int64 {
		if err := install(paper{f}, size, bytes.NewReader(image), int64(len(image)), Own{Key: "me", Home: "home"}); err != nil {
			t.Fatal(err)
		}
		keep, err := keepsAt(f)
		if err != nil {
			t.Fatal(err)
		}
		return keep
	}
	keep := do()
	jobs := func() int {
		k, err := keptOn(f, size, keep)
		if err != nil {
			t.Fatal(err)
		}
		return len(k.Jobs)
	}
	for range 2 {
		if err := listAt(keep).put(paper{f}, Kept{Jobs: map[string]Job{"old": {}}}); err != nil {
			t.Fatal(err)
		}
	}
	if jobs() != 1 {
		t.Fatal("the test is wrong")
	}
	if do(); jobs() != 0 {
		t.Fatal("they are still there")
	}
}

// While a job is on its way to the disk, home ends it and sends another one with
// the same name. The first one must not come back after a restart
func TestAnotherWithTheSameName(t *testing.T) {
	const size = 2 << 30
	f, left := bigPaper(t, size), 1<<30
	s, h := shopOf(t, func(string, io.Writer) (func() error, func(), error) { return runs() })
	onPaper(t, s, f, size, &left)
	a, _ := partOf(t, h.URL, 5000, 1)
	job := func(more string) (int, string) {
		return send(t, "PUT", h.URL+"/work?name=ai", `{"files":{"p":"`+a+`"},"run":["p"],"memory_mb":9,"percent":5`+more+`}`)
	}
	if c, x := job(""); c != 200 {
		t.Fatal(c, x)
	}
	s.mu.Lock()
	one := s.all["ai"]
	s.mu.Unlock()
	if c, x := send(t, "DELETE", h.URL+"/work?name=ai", ""); c != 200 {
		t.Fatal(c, x)
	}
	if c, x := job(""); c != 200 {
		t.Fatal(c, x)
	}
	if err := s.store("ai", one); err == nil || s.isKept("ai") {
		t.Fatal("a job that has ended went onto the disk:", err)
	}
	if k, _ := keptOn(f, size, shelfTestKeep); len(k.Jobs) != 0 {
		t.Fatal(k)
	}
	s.close() // the computer gets another home
	if c, x := job(""); c == 200 || !strings.Contains(x, "new home") {
		t.Fatal("a job began for the home from before:", c, x)
	}
}
