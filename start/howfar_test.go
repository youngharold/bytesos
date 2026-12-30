// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"bytesos/cable"
)

// pretendDrive is as tools/make-plug.sh makes one: a start program in front, and one partition with
// FAT32. The kernel lies in two pieces.
func pretendDrive(t *testing.T) (b []byte, files map[string][]byte) {
	t.Helper()
	const sector, reserved, table, start = 512, 32, 600, 2048 * 512
	b = make([]byte, 40<<20)
	u16, u32 := binary.LittleEndian.PutUint16, binary.LittleEndian.PutUint32
	for i := range 150_000 {
		b[i] = byte(i%250) + 1
	}
	copy(b[0x1b8:], "BYTS")
	u32(b[454:], 2048)
	u32(b[458:], uint32(len(b)/sector-2048))
	p := b[start:]
	u16(p[11:], sector)
	p[13], p[16] = 1, 1
	u16(p[14:], reserved)
	u32(p[36:], table)
	u32(p[44:], 2)
	u16(p[510:], 0xaa55)
	fat, data, next := p[reserved*sector:], p[(reserved+table)*sector:], uint32(2)
	put := func(what []byte, holeAt int) (first uint32, size int) {
		first = next
		for n := 0; n < max(len(what), 1); n += sector {
			copy(data[int(next-2)*sector:], what[n:min(n+sector, len(what))])
			to := next + 1
			if n == holeAt && n > 0 {
				to += 900
			}
			if n+sector >= len(what) {
				to = 0xfffffff
			}
			u32(fat[4*next:], to)
			if next++; to != 0xfffffff {
				next = to
			}
		}
		return first, len(what)
	}
	entry := func(name string, dir bool, at uint32, size int) []byte {
		e := bytes.Repeat([]byte{' '}, 11)
		n, end, _ := strings.Cut(strings.ToUpper(name), ".")
		copy(e, n)
		copy(e[8:], end)
		e = append(e, make([]byte, 21)...)
		if dir {
			e[11], size = 0x10, 0
		}
		u16(e[20:], uint16(at>>16))
		u16(e[26:], uint16(at))
		u32(e[28:], uint32(size))
		return e
	}
	next = 8 // before that: the folders, one sector each
	files = map[string][]byte{}
	file := func(path string, size, hole int) []byte {
		what := bytes.Repeat([]byte(path), size/len(path)+1)[:size]
		files[path] = what
		at, n := put(what, hole)
		return entry(filepath.Base(path), false, at, n)
	}
	folder := func(at uint32, entries ...[]byte) {
		copy(data[int(at-2)*sector:], bytes.Join(entries, nil))
		u32(fat[4*at:], 0xfffffff)
	}
	at, n := put(bytes.Repeat([]byte("\n"), 512), 0)
	way := entry("way.cfg", false, at, n)
	at, n = put([]byte("ehci_pci\nahci\naic7xxx\n"), 0)
	list := entry("drivers", false, at, n)
	folder(4, file("EFI/BOOT/BOOTX64.EFI", 950_000, 0), file("EFI/BOOT/GRUBX64.EFI", 2_500_000, 0))
	folder(5, file("EFI/debian/grub.cfg", 5_000, 0))
	folder(6, file("plug/kernel", 9_000_001, 4_000_256), file("plug/system", 21_000_000, 0), list)
	folder(3, entry("BOOT", true, 4, 0), entry("DEBIAN", true, 5, 0))
	folder(2, entry("EFI", true, 3, 0), entry("PLUG", true, 6, 0), way)
	return
}

func TestWhere(t *testing.T) {
	b, files := pretendDrive(t)
	check := func(b []byte, files map[string][]byte) {
		for name, want := range files {
			at, err := cable.Where(bytes.NewReader(b), name)
			if err != nil {
				t.Fatal(name, err)
			}
			var got []byte
			for _, a := range at {
				got = append(got, b[a.From:a.To]...)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("%s: %d bytes in %v, and not %d", name, len(got), at, len(want))
			}
			if pieces := pick(name == "plug/kernel", 2, 1); len(at) != pieces {
				t.Errorf("%s lies in %v", name, at)
			}
		}
	}
	check(b, files)
	if a, err := cable.Beginning(bytes.NewReader(b)); err != nil || a != (cable.Span{From: 0, To: 150_000}) {
		t.Error(a, err)
	}
	for _, path := range []string{"plug", "plug/nothing", "nothing/kernel", "plug/kernel/x"} {
		if at, err := cable.Where(bytes.NewReader(b), path); err == nil {
			t.Error(path, at)
		}
	}
	for i := range 2000 { // whatever stands there, it comes to an end
		c := bytes.Clone(b[:3<<20])
		c[2048*512+(i*7919)%(700*512)] ^= byte(i) | 1
		cable.Where(bytes.NewReader(c), "plug/kernel")
	}
}

const aPage = 4096

// reader is a computer that starts from the drive
type reader struct {
	t    *testing.T
	of   *trail
	now  time.Time
	part map[string][]cable.Span
}

func newReader(t *testing.T) *reader {
	b, _ := pretendDrive(t)
	name := filepath.Join(t.TempDir(), "plug.img")
	if err := os.WriteFile(name, b, 0o644); err != nil {
		t.Fatal(err)
	}
	of, err := newTrail(name, aPage)
	if err != nil {
		t.Fatal(err)
	}
	r := &reader{t: t, of: of, now: time.Unix(1e9, 0), part: map[string][]cable.Span{"core": {{From: 0, To: 150_000}}, "top": {{From: 0, To: 512}}, "partition": {{From: 1 << 20, To: 1<<20 + 200_000}}}}
	for short, path := range map[string]string{"shim": "EFI/BOOT/BOOTX64.EFI", "grub": "EFI/BOOT/GRUBX64.EFI", "menu": "EFI/debian/grub.cfg", "kernel": "plug/kernel", "system": "plug/system"} {
		if r.part[short], err = cable.Where(bytes.NewReader(b), path); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

// pages are so much of these parts
func (r *reader) pages(from, to float64, parts ...string) []byte {
	in := make([]byte, len(r.of.seen))
	for _, name := range parts {
		for _, a := range r.part[name] {
			size := float64(a.To - a.From)
			for i := (a.From + int64(from*size)) / aPage; i <= (a.From+int64(to*size)-1)/aPage; i++ {
				in[i] = 1
			}
		}
	}
	return in
}

// reads: a second later so much of these parts has been read
func (r *reader) reads(from, to float64, parts ...string) *reader {
	r.now = r.now.Add(time.Second)
	r.of.look(r.pages(from, to, parts...), r.now)
	return r
}

func (r *reader) is(stage, percent int) *reader {
	r.t.Helper()
	if h := r.of.far; h.stage != stage || h.percent != percent {
		r.t.Errorf("it %v, %d %%, and not %v, %d %%", h, h.percent, howFar{stage: stage}, percent)
	}
	return r
}

func TestCutDrive(t *testing.T) {
	b, _ := pretendDrive(t)
	name := filepath.Join(t.TempDir(), "plug.img")
	os.WriteFile(name, b[:len(b)-8<<20], 0o644)
	if _, err := newTrail(name, aPage); err == nil {
		t.Error("a file lies where nothing is")
	}
}

func TestHowFar(t *testing.T) {
	r := newReader(t)
	r.reads(0, 0).is(farNothing, 0)
	r.reads(0, 1, "top").is(farLooked, 0)
	r.reads(0, 1, "partition").is(farLooked, 0)
	r.reads(0, .5, "core").is(farLooked, 0)
	r.reads(.5, 1, "core").is(farHalf, 0)
	r.reads(0, 1, "menu", "top").is(farMenu, 0)
	r.reads(0, .5, "kernel").is(farLoads, 15)
	if began := r.of.far.began; began != r.now {
		t.Error("it began", began)
	}
	r.reads(.5, 1, "kernel").reads(0, .5, "system").is(farLoads, 65)
	was := r.of.far.at
	r.reads(0, 0).reads(0, 0).is(farLoads, 65)
	if r.of.far.at != was {
		t.Error("it reads nothing, and that counts")
	}
	r.reads(.5, 1, "system").is(farLoaded, 100)
	r.reads(0, 1, "top", "partition").is(farLoaded, 100) // the kernel looks at the drive

	// Switched on once more: from the beginning again, and the first part may come in two pieces
	r.reads(0, 1, "core").is(farLoaded, 100) // too early for that: it only looks around
	r.now = r.now.Add(farPause)
	r.reads(0, .6, "core").is(farLoaded, 100)
	r.reads(.6, 1, "core").is(farHalf, 0)
	if r.of.far.anew != r.now {
		t.Error("nobody can tell that it was switched on again")
	}
	r.reads(0, 1, "menu").is(farMenu, 0)
	r.now = r.now.Add(time.Hour)
	r.reads(0, .5, "core").is(farMenu, 0)
	r.now = r.now.Add(time.Minute) // these have nothing to do with each other
	r.reads(.5, 1, "core").is(farMenu, 0)

	// A newer computer
	r = newReader(t)
	r.reads(0, 1, "top", "partition").reads(0, .3, "shim").is(farLooked, 0)
	r.reads(.3, 1, "shim").is(farHalf, 0)
	r.reads(0, 1, "grub", "menu").is(farMenu, 0)
	r.reads(0, 1, "core", "shim").is(farMenu, 0)
	r.reads(0, 1, "kernel", "system").is(farLoaded, 100)
	r.now = r.now.Add(time.Minute)
	r.reads(0, 1, "top", "shim").is(farHalf, 0)
	r.reads(0, 1, "core", "grub", "menu").reads(0, .5, "kernel").is(farLoads, 15)
	r.reads(0, 1, "core").is(farLoads, 15) // it only looks around, and does not begin once more
	r.now = r.now.Add(time.Minute)
	r.reads(0, 1, "core").is(farHalf, 0) // now it starts like an old one. Some boards can do both

	// The memory of this device has fetched the start program for newer computers too, because it lies beside
	r = newReader(t)
	r.reads(0, 1, "core", "shim", "grub", "menu").reads(0, .8, "core").reads(0, 1, "core", "kernel", "system").is(farLoaded, 100)
	r.now = r.now.Add(time.Minute)
	r.reads(0, 1, "core", "menu", "kernel").is(farLoads, 30)
	r.reads(0, 1, "core", "shim").reads(0, 1, "system").is(farLoaded, 100)

	// Switched on once more, and somebody looks only when the menu and some of the kernel have come too
	r = newReader(t)
	r.reads(0, 1, "core", "menu", "kernel", "system").is(farLoaded, 100)
	r.now = r.now.Add(time.Minute)
	r.reads(0, .5, "core")
	r.now = r.now.Add(time.Second)
	in := make([]byte, len(r.of.seen))
	for _, a := range append(r.of.menu, stretch{r.of.big[0].from, r.of.big[0].from + 1000}, r.of.first[0][0]) {
		for i := a.from; i < a.to; i++ {
			in[i] = 1
		}
	}
	r.of.look(in, r.now)
	r.is(farLoads, 13)

	// Something of the first start was missed, and is new now. It is a new start all the same
	r = newReader(t)
	r.reads(0, .95, "core").reads(0, 1, "menu", "kernel", "system").is(farLoaded, 100)
	r.now = r.now.Add(time.Minute)
	r.reads(.4, 1, "core").is(farLoaded, 100)
	r.reads(0, .4, "core").is(farHalf, 0)

	// The memory was short, so some of it was gone before anybody looked
	r = newReader(t)
	r.reads(0, 1, "core", "menu").reads(0, .95, "kernel", "system").is(farLoads, 95)
	r = newReader(t)
	r.reads(0, 1, "core", "menu", "kernel").reads(0, .5, "system").reads(.55, 1, "system").is(farLoaded, 100)

	// An old system that copies files, and starts nothing
	r = newReader(t)
	r.reads(0, 1, "kernel", "system", "menu").is(farLooked, 0)

	r = newReader(t)
	r.reads(0, 1, "core", "menu").reads(0, .1, "system")
	h := r.of.far
	if h.left(h.began) != 0 {
		t.Error("nobody can know that yet")
	}
	h.loads(h.from, 700, h.began.Add(63*time.Second))
	if h.left(h.began.Add(63*time.Second)) != 0 {
		t.Error("what it had read before says nothing")
	}
	h.loads(h.from+50, h.from+650, h.began.Add(63*time.Second))
	if got := h.left(h.began.Add(63 * time.Second)); got < 12*time.Minute || got > 13*time.Minute {
		t.Error(h.percent, got)
	}
	if (howFar{stage: farLoaded, percent: 100}).left(r.now) != 0 {
		t.Error("nobody can know that")
	}
	r.of.look(nil, r.now) // nothing at all, and less than expected
	r.of.look([]byte{1}, r.now)
	r.is(farLoads, 7)
}

// With a real file, in the way it runs on the phone
func TestFollow(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(root+"/data/plug", 0o755)
	b, _ := pretendDrive(t)
	for _, name := range []string{itsFiles, theDrive} {
		f, err := os.Create(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		f.Write(b)
		f.Truncate(int64(pick(name == theDrive, 1<<30, len(b))))
		f.Sync()
		f.Close()
	}
	s := &Screen{root: root, plug: Plug{Card: "plug0"}}
	s.follower = follow(root, 10*time.Millisecond)
	defer func() {
		s.plug.Card = ""
		if s.tendHowFar(); s.follower != nil || s.howFar.stage != 0 {
			t.Error("it goes on")
		}
	}()
	time.Sleep(300 * time.Millisecond)
	if s.tendHowFar(); s.howFar.stage != farNothing {
		t.Fatal("nobody has read anything: ", s.howFar)
	}
	if runtime.GOOS != "linux" {
		return
	}
	f, err := os.Open(filepath.Join(root, theDrive))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	read := func(all []cable.Span) {
		for _, a := range all {
			io.Copy(io.Discard, io.NewSectionReader(f, a.From, a.To-a.From))
		}
	}
	wait := func(stage int) {
		t.Helper()
		for range 200 {
			if s.tendHowFar(); s.howFar.stage == stage {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("it %v, %d %%, and not %v", s.howFar, s.howFar.percent, howFar{stage: stage})
	}
	for i := range 2 { // the second time is another start
		time.Sleep(time.Duration(i) * (farPause + time.Second/5))
		read([]cable.Span{{From: 0, To: 150_000}})
		wait(farHalf)
		for i, name := range []string{"EFI/debian/grub.cfg", "plug/kernel", "plug/system"} {
			at, err := cable.Where(bytes.NewReader(b), name)
			if err != nil {
				t.Fatal(err)
			}
			read(at)
			wait(farMenu + i)
		}
	}
	s.farAnew()
	wait(farNothing)
}

// For tools/howfar-test.sh: HOWFAR is the folder with data/plug, and a virtual computer starts from that drive
func TestFollowForReal(t *testing.T) {
	root := os.Getenv("HOWFAR")
	if root == "" {
		t.Skip("no HOWFAR")
	}
	f, was, next := follow(root, time.Second), -1, ""
	for began := time.Now(); ; time.Sleep(100 * time.Millisecond) {
		h := f.far.Load()
		if h == nil {
			continue
		}
		if now := h.stage*1000 + h.percent/20; now != was {
			fmt.Printf("%.1f s: it %v, %d %%\n", time.Since(began).Seconds(), h, h.percent)
			was = now
		}
		if now := fmt.Sprintf("at %q, awake %v, well %v. It took way %d without %q, the next one is %d without %q", h.part, h.awake, h.well, h.now.Number, h.now.Without, h.next.Number, h.next.Without); h.stage >= farLoaded && now != next {
			fmt.Printf("%.1f s: %s\n", time.Since(began).Seconds(), now)
			next = now
		}
	}
}

// The minutes that are left go down and not up again, when the cable is as fast all the time. It
// reads in bites, and we look once in a second.
func TestTimeLeft(t *testing.T) {
	for i, all := range []time.Duration{70 * time.Second, 4 * time.Minute, 11 * time.Minute, 11 * time.Minute, 30 * time.Minute} {
		at, from := time.Now(), []int{0, 1, 1, 10, 10}[i] // the first part went by before we began to count
		h, was, last := howFar{stage: farLoads, began: at, from: from * 100, percent: from}, 99, 0*time.Second
		for past := time.Second; past < all; past += time.Second {
			if past%(3*time.Second) == 0 {
				h.loads(from*100+int(past*time.Duration(100-from)*100/all), 10000, at.Add(past))
			}
			d := h.left(at.Add(past))
			if d == 0 {
				continue
			}
			if off := d - (all - past); off > 40*time.Second || off < -40*time.Second {
				t.Errorf("%v after %v of %v", d, past, all)
			}
			if now := int(d.Round(time.Minute).Minutes()); now > was {
				t.Errorf("%d minutes after %d, when %v of %v are over", now, was, past, all)
			} else {
				was = now
			}
			last = d
		}
		if was > 1 || last > 10*time.Second {
			t.Error("at the end it says ", last)
		}
	}
	// It reads in uneven bites, a quick one and a slow one. The minutes may go up once, not all the time
	uneven, begun := howFar{stage: farLoads, began: time.Now()}, time.Now()
	uneven.began = begun
	ups, was := 0, 99
	for p, now := 1, begun; p <= 100; p++ {
		if now = now.Add(3 * time.Second); p/5%2 == 1 {
			now = now.Add(9 * time.Second)
		}
		uneven.loads(p, 101, now)
		if d := uneven.left(now); d != 0 {
			m := int(d.Round(time.Minute).Minutes())
			if m > was {
				ups++
			}
			was = m
		}
	}
	if ups > 1 {
		t.Error("the minutes went up so often: ", ups)
	}

	// It stands still for two minutes and goes on as before
	r := newReader(t)
	r.reads(0, 1, "core", "menu").reads(0, .02, "kernel")
	read := func(from, to float64) {
		for ; from < to; from += .02 {
			r.now = r.now.Add(3 * time.Second)
			r.reads(from, from+.02, "system")
		}
	}
	read(0, .5)
	before := r.of.far.left(r.now)
	r.now = r.now.Add(2 * time.Minute)
	read(.5, .54)
	if after := r.of.far.left(r.now); before == 0 || after > before || after < before/2 {
		t.Error("before it stood still ", before, ", and after that ", after)
	}

	// It gets slower, for example at a hub: then it follows
	at := time.Now()
	h := howFar{stage: farLoads, began: at}
	now := at
	for p := 1; p <= 90; p++ {
		if now = now.Add(time.Second); p > 30 {
			now = now.Add(4 * time.Second)
		}
		h.loads(p, 100, now)
	}
	if d := h.left(now); d < 20*time.Second || d > 80*time.Second {
		t.Error("ten more of five seconds each, and it says ", d)
	}
}

func TestFarPages(t *testing.T) {
	at := time.Now()
	for name, one := range map[string]struct {
		far  howFar
		ago  time.Duration
		want string
	}{
		"looked":  {howFar{stage: farLooked}, time.Minute, "did not start from it"},
		"menu":    {howFar{stage: farMenu}, time.Second, "Next it loads BytesOS"},
		"32bit":   {howFar{stage: farMenu}, time.Minute, "32-bit"},
		"loads":   {howFar{stage: farLoads, percent: 23, ends: at.Add(200 * time.Second)}, time.Second, "About 3 minutes to go"},
		"stopped": {howFar{stage: farLoads, percent: 43, ends: at.Add(4 * time.Minute)}, time.Minute, "It stopped after 43 %."},
		"starts":  {howFar{stage: farLoaded, percent: 100}, 15 * time.Second, "is starting it"},
		"long":    {howFar{stage: farLoaded, percent: 100}, time.Minute, "is starting it"},
		"silent":  {howFar{stage: farLoaded, percent: 100, now: cable.Way{Number: 1}, next: cable.Way{Number: 2}}, 5 * time.Minute, "I start it more carefully then"},
		"last":    {howFar{stage: farLoaded, percent: 100, now: cable.Way{Number: 2}, next: cable.Way{Number: 3}}, 5 * time.Minute, "the last way I know"},
		"lost":    {howFar{stage: farLoaded, percent: 100, now: cable.Way{Number: 3}, next: cable.Way{Number: 1}}, 5 * time.Minute, "I have tried all my ways"},
		"runs":    {howFar{stage: farRuns, percent: 100, part: "e1000e", partAt: at.Add(-time.Second)}, time.Second, "Now: e1000e"},
		"second":  {howFar{stage: farRuns, percent: 100, part: "ahci", partAt: at.Add(-50 * time.Second), now: cable.Way{Number: 1}, next: cable.Way{Number: 1, Without: []string{"aic7xxx"}}}, 50 * time.Second, "does not answer: ahci. After a minute it goes on without it."},
		"out":     {howFar{stage: farRuns, percent: 100, part: "ahci", partAt: at.Add(-110 * time.Second), now: cable.Way{Number: 1}, next: cable.Way{Number: 1, Without: []string{"ahci"}}}, 110 * time.Second, "I leave that part out then."},
		"ninth":   {howFar{stage: farRuns, percent: 100, part: "ahci", partAt: at.Add(-110 * time.Second), now: cable.Way{Number: 1}, next: cable.Way{Number: 2}}, 110 * time.Second, "I start it more carefully then."},
		"part":    {howFar{stage: farRuns, percent: 100, part: "aic7xxx", partAt: at.Add(-50 * time.Second)}, 50 * time.Second, "one part of the computer does not answer: aic7xxx"},
		"still":   {howFar{stage: farRuns, percent: 100, now: cable.Way{Number: 1}, next: cable.Way{Number: 2}}, 2 * time.Minute, "then stood still"},
		"well":    {howFar{stage: farRuns, percent: 100, well: true}, 2 * time.Minute, "That takes long"},
	} {
		for end, turn := range map[string]int{"": topLeft, "-tall": upright} {
			for _, alone := range []bool{false, true} {
				s := sample(false)
				s.now = at
				s.plug = Plug{Ready: true, Card: "plug0", Heard: true, Alone: alone}
				s.howFar = one.far
				s.howFar.at = s.now.Add(-one.ago)
				s.howFar.heard, s.howFar.loaded = s.howFar.at, s.howFar.at
				s.way = []visit{{page: "home"}, {page: "plug"}}
				c, err := newCanvas(1440, 2560, turn)
				if err != nil {
					t.Fatal(err)
				}
				s.draw(c)
				for _, p := range s.places {
					if p.x < 0 || p.y < 0 || p.x+p.w > c.w || p.y+p.h > c.h {
						t.Errorf("%s%s: a place is outside: %v", name, end, p.rect)
					}
				}
				if got := newWords(s, c); !strings.Contains(got, one.want) {
					t.Errorf("%s%s: %q", name, end, got)
				}
				if dir := os.Getenv("PICTURES"); dir != "" {
					f, _ := os.Create(dir + "/far-" + name + pick(alone, "-alone", "") + end + ".png")
					png.Encode(f, c.picture())
					f.Close()
				}
				if one.far.stage < farMenu {
					continue
				}
				read := s.howFar.at
				for _, s.howFar.at = range []time.Time{read, at.Add(-time.Second)} { // something is read now and then, and still it does not go on
					if got := newWords(s, c); strings.Contains(got, `ap "Once more"`) != (strings.Count(got, "Once more") > 1) {
						t.Errorf("%s: it speaks of a button that is not there", name)
					}
				}
				s.howFar.at = read
				s.draw(c)
				if stopped := name != "menu" && name != "loads" && name != "starts" && name != "runs"; stopped != slices.ContainsFunc(s.places, func(p place) bool { return p.say == "Once more" }) {
					t.Errorf("%s: one can try once more: %v", name, !stopped)
				} else if !stopped {
					continue
				}
				s.press(t, c, "Once more")
				if s.draw(c); s.howFar.stage != farNothing || strings.Contains(newWords(s, c), one.want) {
					t.Error("it is still there")
				}
			}
		}
	}
}
