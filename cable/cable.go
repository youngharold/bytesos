// Package cable starts another computer over its network cable, without a stick and without
// the phone. home does it with reach start, and a computer with BytesOS at its own screen.
package cable

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"path"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// Most computers can start over their network cable, without a stick and without the
// phone. Such a computer asks two things into its network: which address is mine, and who
// has a system for me? The router of the house answers the first one as always. This here
// answers only the second one, and only to one computer. On a cable that goes straight from
// one computer to the other there is no router, and then it answers both.

// asks is what we want to know about a computer that wants to be started
type asks struct {
	id    []byte // its own number of this question
	card  net.HardwareAddr
	from  []byte // the relay between us, or nothing
	at    []byte // the address that it has already
	kind  uint16 // of its BIOS
	what  byte
	mark  []byte // the number of the computer, it wants to hear it again
	thing string // who made it do that
	whom  []byte // the one whose address it takes
}

const (
	oldBIOS, uefi32           = 0, 6
	uefi64, uefi64too         = 7, 9 // makers mix these two up
	wants, offers, asksForOne = 1, 2, 3
	agrees                    = 5
	aHeader                   = 240
	forOld                    = "bytesos.pxe"
)

var cookie = []byte{99, 130, 83, 99}

// startAsked reads such a question. Everything else in this network is none of our business
func startAsked(b []byte) *asks {
	if len(b) < aHeader || b[0] != 1 || b[1] != 1 || b[2] != 6 || !bytes.Equal(b[236:240], cookie) {
		return nil
	}
	q := &asks{id: b[4:8], card: net.HardwareAddr(b[28:34]), at: b[12:16], from: b[24:28], kind: 0xffff}
	for o := b[aHeader:]; len(o) > 0 && o[0] != 255; {
		if o[0] == 0 {
			o = o[1:]
			continue
		}
		if len(o) < 2 || len(o) < 2+int(o[1]) {
			return nil
		}
		v := o[2 : 2+int(o[1])]
		switch {
		case o[0] == 53 && len(v) == 1:
			q.what = v[0]
		case o[0] == 54 && len(v) == 4:
			q.whom = v
		case o[0] == 60:
			q.thing = string(v)
		case o[0] == 93 && len(v) >= 2:
			q.kind = binary.BigEndian.Uint16(v)
		case o[0] == 97 && len(v) == 17:
			q.mark = v
		}
		o = o[2+len(v):]
	}
	if !strings.HasPrefix(q.thing, "PXEClient") || q.kind == 0xffff || q.what != wants && q.what != asksForOne || q.card[0]&1 != 0 {
		return nil
	}
	return q
}

func (q *asks) can() bool { return q.kind == oldBIOS || q.kind == uefi64 || q.kind == uefi64too }

func (q *asks) file() string {
	if q.kind == oldBIOS {
		return forOld
	}
	return "shimx64.efi" // signed by Microsoft, so Secure Boot can stay on
}

// answer says who has a system. It gives no address: that is the router's job
func (q *asks) answer(us net.IP, what byte) []byte {
	b := make([]byte, aHeader, 400)
	b[0], b[1], b[2] = 2, 1, 6
	copy(b[4:], q.id)
	if what == offers {
		b[10] = 0x80 // it has no address yet, so everybody hears this
	} else {
		copy(b[12:], q.at)
	}
	copy(b[20:], us.To4())
	copy(b[24:], q.from)
	copy(b[28:], q.card)
	copy(b[44:107], us.String())
	copy(b[108:235], q.file())
	copy(b[236:], cookie)
	add := func(n byte, v []byte) { b = append(append(b, n, byte(len(v))), v...) }
	add(53, []byte{what})
	add(54, us.To4())
	add(60, []byte("PXEClient"))
	if q.mark != nil {
		add(97, q.mark)
	}
	if q.kind == oldBIOS {
		// Do not look for more, take this file. Newer ones get none of this, and ask again at
		// the second door: many of them do not understand it, as Pixiecore found out
		add(43, []byte{6, 1, 8, 255})
	}
	b = append(b, 255)
	return append(b, make([]byte, max(0, 300-len(b)))...) // old ones drop shorter answers
}

const lent = time.Hour // it needs its address only until BytesOS runs there

// lend gives it an address too, and says in the oldest way where its system is: each BIOS
// that can start from a network knows that one.
func (q *asks) lend(us net.IP, mask net.IPMask, what byte) []byte {
	b := make([]byte, aHeader, 400)
	b[0], b[1], b[2], b[10] = 2, 1, 6, 0x80
	copy(b[4:], q.id)
	copy(b[16:], nextTo(us))
	copy(b[20:], us.To4())
	copy(b[28:], q.card)
	copy(b[44:107], us.String())
	copy(b[108:235], q.file())
	copy(b[236:], cookie)
	add := func(n byte, v []byte) { b = append(append(b, n, byte(len(v))), v...) }
	add(53, []byte{what})
	add(54, us.To4())
	add(51, binary.BigEndian.AppendUint32(nil, uint32(lent/time.Second)))
	add(1, mask)
	add(66, []byte(us.String()))
	add(67, []byte(q.file()+"\x00")) // some write a zero behind it, and would hit the next one
	if q.mark != nil {
		add(97, q.mark)
	}
	b = append(b, 255)
	return append(b, make([]byte, max(0, 300-len(b)))...)
}

// nextTo is the address of the other end
func nextTo(us net.IP) net.IP {
	ip := bytes.Clone(us.To4())
	ip[3]++
	return ip
}

// way is where something came from: the network card here, and our address there
type way struct {
	card int
	us   net.IP
}

// info is what the kernel tells about the way of a packet, the same on Linux and on a Mac
type info struct {
	card     int32
	src, dst [4]byte
}

func infoNumber() int {
	if runtime.GOOS == "darwin" {
		return 26
	}
	return 8
}

type gate struct{ *net.UDPConn }

const LowDoors = "Allow it to this program once, and again when it is built anew: sudo setcap cap_net_bind_service=+ep out/reach\nThen start it without sudo"

func openGate(n int) (*gate, error) {
	u, err := net.ListenUDP("udp4", &net.UDPAddr{Port: n}) // a Mac lets everybody have such a low number, but only for all of its addresses at once
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return nil, fmt.Errorf("this machine does not let everybody answer at door %d. %s", n, LowDoors)
		}
		return nil, fmt.Errorf("door %d of this machine is taken. Does it start another computer already? Then end that first: %w", n, err)
	}
	raw, err := u.SyscallConn()
	if err == nil {
		err = errors.Join(raw.Control(func(s uintptr) {
			err = errors.Join(syscall.SetsockoptInt(int(s), syscall.IPPROTO_IP, infoNumber(), 1), syscall.SetsockoptInt(int(s), syscall.SOL_SOCKET, syscall.SO_BROADCAST, 1))
		}), err)
	}
	if err != nil {
		u.Close()
		return nil, err
	}
	return &gate{u}, nil
}

func (g *gate) hear(b []byte) (n int, from *net.UDPAddr, w way, err error) {
	more := make([]byte, 256)
	n, m, _, from, err := g.ReadMsgUDP(b, more)
	if err != nil {
		return
	}
	all, _ := syscall.ParseSocketControlMessage(more[:m])
	for _, c := range all {
		if c.Header.Level == syscall.IPPROTO_IP && int(c.Header.Type) == infoNumber() && len(c.Data) >= int(unsafe.Sizeof(info{})) {
			w.card = int(binary.NativeEndian.Uint32(c.Data))
		}
	}
	w.us = homeOn(w.card, from.IP)
	return
}

func (g *gate) say(b []byte, to *net.UDPAddr, w way) error {
	i := info{card: int32(w.card), src: [4]byte(w.us.To4())}
	more := make([]byte, syscall.CmsgSpace(int(unsafe.Sizeof(i))))
	h := (*syscall.Cmsghdr)(unsafe.Pointer(&more[0]))
	h.Level, h.Type = syscall.IPPROTO_IP, int32(infoNumber())
	h.SetLen(syscall.CmsgLen(int(unsafe.Sizeof(i))))
	copy(more[syscall.CmsgLen(0):], (*[unsafe.Sizeof(info{})]byte)(unsafe.Pointer(&i))[:])
	_, _, err := g.WriteMsgUDP(b, more, to)
	return err
}

// homeOn is our address on this card, best one in the same network as somebody there
func homeOn(card int, near net.IP) (us net.IP) {
	c, err := net.InterfaceByIndex(card)
	if err != nil || c.Flags&net.FlagBroadcast == 0 {
		return nil
	}
	all, _ := c.Addrs()
	for _, a := range all {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
			if n.Contains(near) {
				return n.IP.To4()
			}
			if us == nil && (near == nil || near.IsUnspecified()) {
				us = n.IP.To4()
			}
		}
	}
	return
}

// starter gives BytesOS to one computer
type starter struct {
	files   map[string][]byte
	only    net.HardwareAddr  // or whoever asks first
	alone   map[int]net.IPNet // the cards whose cable goes straight to the other one, and our address there
	home    string
	ai      string // and what is said about its AI
	whole   string // how big the whole drive is, and its sum, when somebody may fetch it
	tell    func(string)
	mu      sync.Mutex
	routers []int // of those cards in alone: here a router has shown itself
	begun   bool  // the one computer has asked
	told    map[string]bool
	fed     map[string]bool
	done    chan bool // it has all it needs
	way     Way       // how it shall start
	since   time.Time // when it had all it needs
	mark    string    // what only a computer that was started this time can know
	ways    bool      // this drive knows more than one way
	runs    bool      // BytesOS has said so from there, or has fetched itself for the disk
	given   bool      // no way has helped
}

// again is about the computer that has everything already and asks once more. When BytesOS runs
// there, or did, it gets nothing: many computers ask their network first at every start, and this one shall
// go on from its disk. When BytesOS has never said a word from there, that start came to nothing. Then it gets
// everything once more, and goes a way that asks less of it
func (s *starter) again(card net.HardwareAddr) (yes bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runs || s.given {
		return false
	}
	if s.since.IsZero() {
		return true
	}
	if !s.ways || time.Since(s.since) < soonest {
		return false
	}
	if s.given = s.way.Number >= Ways; s.given {
		s.tell(fmt.Sprintf("%s has come back again without a word from BytesOS. "+NothingMore+" BytesOS cannot start on it yet, or does not know its network card. Its screen says which.", card))
		return false
	}
	s.way.Number++
	s.since, s.fed = time.Time{}, map[string]bool{}
	select {
	case s.done <- true: // the half hour begins anew
	default:
	}
	s.tell(fmt.Sprintf("%s has come back without a word from BytesOS. This time it starts %s.", card, map[int]string{2: "in a careful way", 3: "with as little as possible, which is slow"}[s.way.Number]))
	return true
}

// soonest is less than any computer needs from the last piece of BytesOS to its next question
var soonest = 5 * time.Second

func (s *starter) itRuns() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.runs {
		s.runs = true
		s.tell(ItRuns)
	}
}

// These two are said to a person
const ItRuns, NothingMore = "BytesOS runs there.", "It gets nothing more."

// Mark is the word in the start line that is another one each time. Without it a computer that was started
// before could still say that it runs, and we would take it for the next one
const Mark = "plug.mark="

// runsHere is what BytesOS asks for in place of a sum, when it runs
func runsHere(mark string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte("BytesOS runs here "+mark)))
}

func (s *starter) say(once, text string, a ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.told[once] && len(s.told) < 100 { // anybody can make up cards
		s.told[once] = true
		s.tell(fmt.Sprintf(text, a...))
	}
}

// may says whether this one gets it, and remembers the first one
func (s *starter) may(q *asks) bool {
	if !q.can() {
		s.say(q.card.String(), "%s asks too, but its processor or its BIOS is of a kind that BytesOS cannot start on yet.", q.card)
		return false
	}
	s.mu.Lock()
	if s.only == nil {
		s.only = bytes.Clone(q.card)
	}
	yes := bytes.Equal(s.only, q.card)
	s.begun = s.begun || yes
	s.mu.Unlock()
	if !yes {
		s.say(q.card.String(), "%s asks too. It gets no answer.", q.card)
		return false
	}
	if !s.again(q.card) {
		return false
	}
	s.say(q.card.String(), "%s asks for a system. It gets BytesOS.", q.card)
	return true
}

// listen hears until the gate is closed. A network that is gone for a moment is no reason to stop
func listen(p *gate, do func(b []byte, from *net.UDPAddr, w way)) error {
	b := make([]byte, 1500)
	for bad := 0; ; {
		n, from, w, err := p.hear(b)
		if errors.Is(err, net.ErrClosed) {
			return nil
		} else if err != nil {
			if bad++; bad == 50 {
				return err
			}
			time.Sleep(100 * time.Millisecond)
			continue
		}
		if bad = 0; w.us != nil { // else it is not in the same network
			do(b[:n], from, w)
		}
	}
}

func (s *starter) questions(p *gate, second bool) error {
	return listen(p, func(b []byte, from *net.UDPAddr, w way) {
		q := startAsked(b)
		if q == nil {
			return
		}
		b = s.reply(q, w, second)
		if b == nil {
			return
		}
		if !second {
			from = &net.UDPAddr{IP: net.IPv4bcast, Port: 68}
		}
		if err := p.say(b, from, w); err != nil {
			s.say(err.Error(), "The answer did not go out: %v", err)
		}
	})
}

// reply is the answer for this one, or nothing
func (s *starter) reply(q *asks, w way, second bool) []byte {
	if len(s.alone) > 0 {
		at, is := s.alone[w.card]
		if !is || second || !net.IP(q.from).Equal(net.IPv4zero) || s.hasRouter(w.card) {
			return nil // only the one at the other end of that cable. A relay means that it goes into a network
		}
		what := byte(offers)
		if q.what == asksForOne {
			if what = agrees; !bytes.Equal(q.whom, at.IP.To4()) {
				if q.whom != nil { // it takes the address of another one
					s.mu.Lock()
					s.routers = append(s.routers, w.card)
					s.mu.Unlock()
					s.say("router", "This cable goes into a network with a router after all, so I give out nothing more there. Press Esc and begin again.")
				}
				return nil
			}
		}
		if !s.may(q) {
			return nil
		}
		return q.lend(at.IP, at.Mask, what)
	}
	if !second && q.what != wants || !s.may(q) {
		return nil
	}
	if second {
		return q.answer(w.us, agrees)
	}
	return q.answer(w.us, offers)
}

func (s *starter) hasRouter(card int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Contains(s.routers, card)
}

// hands gives out the files, and nothing but these. This way of doing it is as old as
// 1981, and every computer knows it.
func (s *starter) hands(p *gate) error {
	busy := make(chan bool, 8)
	return listen(p, func(b []byte, from *net.UDPAddr, w way) {
		s.mu.Lock()
		begun := s.begun && (s.since.IsZero() || time.Since(s.since) < time.Second)
		s.mu.Unlock()
		name, how := fileAsked(b)
		if name == "" || !begun { // nobody has a reason to ask
			return
		}
		select {
		case busy <- true:
			go func() { defer func() { <-busy }(); s.hand(name, how, from, w) }()
		default:
		}
	})
}

// withHome writes our address into the start program for old BIOSes. Such a BIOS keeps
// only what the router has said, and the router does not know who has the files. So the
// program would ask the router for them. tools/make-plug.sh has left room for it, in a
// part that is not used.
func withHome(program []byte, us net.IP) []byte {
	if len(program) < homeAt+4 || string(program[homeAt-len(homeIs):homeAt]) != homeIs {
		return program
	}
	b := bytes.Clone(program)
	copy(b[homeAt:], us.To4())
	return b
}

const homeAt, homeIs = 0x48, "HOME IS "

func fileAsked(b []byte) (string, map[string]int) {
	if len(b) < 6 || b[0] != 0 || b[1] != 1 {
		return "", nil
	}
	w := strings.Split(string(b[2:]), "\x00")
	if len(w) < 3 || !strings.EqualFold(w[1], "octet") {
		return "", nil
	}
	name, _, _ := strings.Cut(w[0], "\xff") // some forget to end it
	how := map[string]int{}
	for i := 2; i+1 < len(w); i += 2 {
		if n, err := strconv.Atoi(w[i+1]); err == nil {
			how[strings.ToLower(w[i])] = n
		}
	}
	return strings.ToLower(path.Base(strings.ReplaceAll(name, `\`, "/"))), how
}

func (s *starter) hand(name string, how map[string]int, to *net.UDPAddr, w way) {
	u, err := net.DialUDP("udp4", &net.UDPAddr{IP: w.us}, to)
	if err != nil {
		return
	}
	defer u.Close()
	file, ok := s.files[name]
	if name == "home.cfg" {
		file, ok = s.whose(besides(w.card)), true
	}
	if !ok {
		u.Write([]byte("\x00\x05\x00\x01there is no such file\x00"))
		return
	}
	if name == forOld {
		file = withHome(file, w.us)
	}
	size, window, wait := 512, 1, time.Second
	yes := []byte{0, 6}
	agree := func(k string, v int) { yes = append(yes, fmt.Sprintf("%s\x00%d\x00", k, v)...) }
	if n, ok := how["blksize"]; ok && n >= 8 {
		size = min(n, 1428)
		agree("blksize", size)
	}
	if _, ok := how["tsize"]; ok {
		agree("tsize", len(file))
	}
	if n, ok := how["windowsize"]; ok && n >= 1 {
		window = min(n, 16)
		agree("windowsize", window)
	}
	if n, ok := how["timeout"]; ok && n >= 1 && n <= 255 {
		agree("timeout", n)
	}
	in := make([]byte, 600)
	// heard waits for the number of a part that has arrived
	heard := func(end time.Time) (uint16, bool, error) {
		for {
			u.SetReadDeadline(end)
			n, err := u.Read(in)
			if errors.Is(err, os.ErrDeadlineExceeded) {
				return 0, false, nil
			} else if err != nil {
				return 0, false, err
			}
			if n >= 4 && in[1] == 4 {
				return binary.BigEndian.Uint16(in[2:]), true, nil
			} else if n >= 2 && in[1] == 5 { // it only wanted to know how big it is
				return 0, false, io.EOF
			}
		}
	}
	const tries = 6
	if len(yes) > 2 {
		ok := false
		for i := 0; i < tries && !ok; i++ {
			u.Write(yes)
			n, got, err := heard(time.Now().Add(wait))
			if err != nil {
				return
			}
			ok = got && n == 0
		}
		if !ok {
			return
		}
	}
	parts := len(file)/size + 1 // the last one is shorter, so the other side knows
	b := make([]byte, 4, 4+size)
	b[1] = 3
	// Who has the last part goes on, and does not wait whether we have heard its thanks
	last := func(done int) bool {
		if done == parts-1 {
			s.had(name)
		}
		return done == parts-1
	}
	for done, tried := 0, 0; done < parts; {
		for i := done; i < min(done+window, parts); i++ {
			binary.BigEndian.PutUint16(b[2:], uint16(i+1))
			if _, err := u.Write(append(b[:4], file[i*size:min((i+1)*size, len(file))]...)); err != nil {
				last(done)
				return
			}
		}
		for end := time.Now().Add(wait); ; {
			n, got, err := heard(end)
			if err != nil {
				last(done)
				return
			}
			if !got {
				if tried++; tried == tries {
					if last(done) {
						return
					}
					s.say(name+to.IP.String(), "%s has stopped in the middle of %s.", to.IP, name)
					return
				}
				break
			}
			if more := int(n - uint16(done)); more >= 1 && more <= min(window, parts-done) {
				done, tried = done+more, 0
				break
			} // an old answer: to send again for each of these would double everything
		}
	}
	s.had(name)
}

func (s *starter) had(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fed[name] = true; s.fed["kernel"] && s.fed["system"] {
		if s.since.IsZero() {
			s.since = time.Now()
		}
		select {
		case s.done <- true:
		default:
		}
	}
}

// whose is what the other one shall know: who its home is, and where the whole drive is
func (s *starter) whose(at string) []byte {
	text := "# BytesOS\n"
	if s.home != "" {
		text += "set whose=plug.home=" + s.home + "\n"
	}
	if s.whole != "" && at != "" {
		text += "set from=" + From + at + "/" + s.whole + "\n"
		if s.mark != "" {
			text += "set mark=" + Mark + s.mark + "\n"
		}
		if s.ai != "" {
			text += "set ai=" + AI + s.ai + "\n"
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]byte(text), bytes.TrimRight(s.way.file(), "\n")...)
}

// Give is what this computer has for another one
type Give struct {
	Drive io.ReaderAt // as tools/make-plug.sh makes it
	Size  int64
	Home  string            // whose the other one will be. With none it is nobody's yet
	AI    string            // what the start line says about its AI, see AIOn. With none it gets none
	Parts map[string]Part   // the files of that AI, by their sums
	Only  net.HardwareAddr  // or whoever asks first
	Alone map[int]net.IPNet // the numbers of the cards without a router, and our address there. The other one gets the next, and nobody on another card gets anything
	Tell  func(string)      // for a person
	Done  func(whole bool)  // it has all it needs to start. whole: and it can fetch the drive for its disk
}

const (
	toStart = 20 * time.Minute // for somebody to walk there and find the right key
	toFetch = 30 * time.Minute // and to put it on a disk
)

// Start waits for one computer and gives it BytesOS. After that it stays for a while, so
// that BytesOS can go onto a disk at the screen of the other one, and so that one that stood still
// can try again.
func (g Give) Start(ctx context.Context) error {
	size, err := wholeOf(g.Drive, g.Size)
	if err != nil {
		return err
	}
	drive := io.NewSectionReader(g.Drive, 0, size)
	files, err := filesOf(drive)
	if err != nil {
		return err
	}
	sum := sha256.New()
	if _, err := io.Copy(sum, drive); err != nil {
		return err
	}
	s := &starter{files: files, only: g.Only, alone: g.Alone, home: g.Home, tell: g.Tell, told: map[string]bool{}, fed: map[string]bool{}, done: make(chan bool, 1), way: Way{Number: 1},
		mark: rand.Text()[:16], ways: bytes.Contains(files["grub.cfg"], []byte("$mark"))}
	l, err := net.Listen("tcp6", fmt.Sprintf("[::]:%d", wholeDoor))
	if err != nil {
		g.Tell("The other computer cannot put it on a disk at its own screen: " + err.Error())
	} else {
		defer l.Close()
		s.whole, s.ai = fmt.Sprintf("%d/%x", size, sum.Sum(nil)), g.AI
		parts := map[string]Part{fmt.Sprintf("%x", sum.Sum(nil)): {Of: drive, Size: size, Say: "It has fetched BytesOS for its disk. You can end this when its own screen says that it is done."}}
		maps.Copy(parts, g.Parts)
		parts[runsHere(s.mark)] = Part{Of: strings.NewReader("1"), Size: 1}
		go s.serve(l, parts)
	}
	return s.start(ctx, func() bool {
		if g.Done != nil {
			g.Done(s.whole != "")
		}
		return s.whole != ""
	})
}

// start gives everything to one computer, and nobody else gets anything. When it has all it needs,
// stays says whether it may still want something. See again for what it gets when it asks once more.
func (s *starter) start(ctx context.Context, stays func() bool) error {
	first, stop := context.WithTimeout(ctx, toStart)
	defer stop()
	var gates []*gate
	defer func() {
		for _, p := range gates {
			p.Close()
		}
	}()
	for _, n := range []int{67, 4011, 69} {
		p, err := openGate(n)
		if err != nil {
			return err
		}
		gates = append(gates, p)
	}
	ended := make(chan error, len(gates))
	go func() { ended <- s.questions(gates[0], false) }()
	go func() { ended <- s.questions(gates[1], true) }()
	go func() { ended <- s.hands(gates[2]) }()
	select {
	case <-s.done:
		time.Sleep(time.Second) // for its last thank you
	case err := <-ended:
		return err
	case <-first.Done():
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.begun {
			return errors.New("a computer has asked, but it did not take everything. What does its screen say?")
		}
		return errors.New("no computer has asked. Is it on the cable, is the network switched on in its BIOS, and does no firewall on this machine keep it away?")
	}
	for more := stays(); more; {
		select {
		case <-ctx.Done():
			more = false
		case <-time.After(toFetch):
			more = false
		case <-s.done: // once more
		}
	}
	return nil
}
