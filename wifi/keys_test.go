package wifi

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"sync"
	"testing"
	"time"
)

func unhex(s string) []byte { b, _ := hex.DecodeString(s); return b }

// Published values: IEEE 802.11i annex H.4 and H.3, RFC 3394 section 4.1
func TestPublished(t *testing.T) {
	if k, _ := Key("password", "IEEE"); hex.EncodeToString(k) != "f42c6fc52df0ebef9ebb4b90b38a5f902e83fe1b135a70e23aed762e9710a12e" {
		t.Error("master key", hex.EncodeToString(k))
	}
	if k, _ := Key("ThisIsAPassword", "ThisIsASSID"); hex.EncodeToString(k) != "0dc0d6eb90555ed6419756b9a15ec3e3209b63df707dd508d14581f8982721af" {
		t.Error("master key", hex.EncodeToString(k))
	}
	if p := prf(bytes.Repeat([]byte{0x0b}, 20), "prefix", []byte("Hi There"), 64); hex.EncodeToString(p) != "bcd4c650b30b9684951829e0d75f9d54b862175ed9f00606e17d8da35402ffee75df78c3d31e0f889f012120c0862beb67753e7439ae242edb8373698356cf5a" {
		t.Error("prf")
	}
	kek, in := unhex("000102030405060708090a0b0c0d0e0f"), unhex("1fa68b0a8112b447aef34bd8fb5a7b829d3e862371d2cfe5")
	if hex.EncodeToString(unwrap(kek, in)) != "00112233445566778899aabbccddeeff" {
		t.Error("unwrap")
	}
	in[5] ^= 1
	if unwrap(kek, in) != nil {
		t.Error("a changed key was taken")
	}
	for _, x := range []struct{ password, network string }{{"short", "x"}, {"long enough", ""}, {"long enough", string(make([]byte, 33))}} {
		if _, err := Key(x.password, x.network); err == nil {
			t.Error("took", x)
		}
	}
}

type pretended struct {
	pairs, groups [][]byte
	opened        int
}

func (p *pretended) pair(k []byte) error { p.pairs = append(p.pairs, bytes.Clone(k)); return nil }
func (p *pretended) group(i int, k, seq []byte) error {
	p.groups = append(p.groups, bytes.Clone(k))
	return nil
}
func (p *pretended) open() error { p.opened++; return nil }

// point is the other side: an access point as the standard describes it
type other struct {
	x      *exchange // of the station, for the numbers that both know
	pmk    []byte
	anonce []byte
	ptk    []byte
	count  uint64
}

func (p *other) message(info int, data []byte) []byte {
	p.count++
	b := make([]byte, header)
	b[0], b[1], b[4] = 2, 3, 2
	if info&infoCrypt != 0 {
		for len(data)%8 != 0 || len(data) < 16 {
			if data = append(data, 0xdd); len(data)%8 != 0 {
				data = append(data, make([]byte, 8-len(data)%8)...)
			}
		}
		data = wrap(p.ptk[16:32], data)
	}
	binary.BigEndian.PutUint16(b[2:], uint16(header-4+len(data)))
	binary.BigEndian.PutUint16(b[5:], uint16(info|2|infoAck))
	binary.BigEndian.PutUint64(b[9:], p.count)
	copy(b[17:49], p.anonce)
	binary.BigEndian.PutUint16(b[97:], uint16(len(data)))
	b = append(b, data...)
	if info&infoMIC != 0 {
		copy(b[81:97], mac(p.ptk[:16], b))
	}
	return b
}

func gtk(i byte, key []byte) []byte {
	return append([]byte{0xdd, 22, 0, 0x0f, 0xac, 1, i, 0}, key...)
}

var known sync.Map

func keyOf(password string) []byte {
	if k, ok := known.Load(password); ok {
		return k.([]byte)
	}
	k, _ := Key(password, "home")
	known.Store(password, k)
	return k
}

func both(password string) (*exchange, *pretended, *other, *[][]byte) {
	pmk, mine := keyOf("the right one"), keyOf(password)
	card, sent := &pretended{}, &[][]byte{}
	clock := int64(0)
	x := &exchange{ap: [6]byte{2, 0, 0, 0, 0, 1}, me: [6]byte{2, 0, 0, 0, 0, 2}, pmk: mine, rsn: ours[2:], card: card,
		send: func(b []byte) error { *sent = append(*sent, b); return nil }, now: func() time.Time { clock++; return time.Unix(clock, 0) }}
	return x, card, &other{x: x, pmk: pmk, anonce: bytes.Repeat([]byte{7}, 32)}, sent
}

// hears reads message 2 as an access point does, and says whether the password was right
func (p *other) hears(b []byte) bool {
	s := &exchange{ap: p.x.ap, me: p.x.me, pmk: p.pmk, snonce: b[17:49]}
	p.ptk = s.pairKey(p.anonce)
	got := bytes.Clone(b[81:97])
	b = bytes.Clone(b)
	clear(b[81:97])
	return bytes.Equal(mac(p.ptk[:16], b)[:16], got)
}

func TestExchange(t *testing.T) {
	x, card, p, sent := both("the right one")
	key := bytes.Repeat([]byte{9}, 16)
	if up, err := x.on(x.ap, p.message(infoPair, nil)); up || err != nil || len(*sent) != 1 || !p.hears((*sent)[0]) {
		t.Fatal("message 1", up, err, len(*sent))
	}
	three := p.message(infoPair|infoMIC|infoInstall|infoSecure|infoCrypt, append(bytes.Clone(ours), gtk(1, key)...))
	if up, err := x.on([6]byte{1}, three); up || err != nil || len(card.pairs) != 0 {
		t.Fatal("somebody else was heard")
	}
	for i := range three { // whatever a stranger changes, no key is set
		bad := bytes.Clone(three)
		bad[i] ^= 0x10
		x.on(x.ap, bad)
		if len(card.pairs)+len(card.groups)+card.opened != 0 && i != 0 {
			t.Fatal("a changed message set a key, byte", i)
		}
		if i == 0 { // the version may be any
			x, card, p, sent = both("the right one")
			x.on(x.ap, p.message(infoPair, nil))
			p.hears((*sent)[0])
			three = p.message(infoPair|infoMIC|infoInstall|infoSecure|infoCrypt, append(bytes.Clone(ours), gtk(1, key)...))
		}
	}
	if up, err := x.on(x.ap, three); !up || err != nil || len(card.pairs) != 1 || !bytes.Equal(card.pairs[0], p.ptk[32:48]) || len(card.groups) != 1 || !bytes.Equal(card.groups[0], key) || card.opened != 1 {
		t.Fatal("message 3", up, err, card)
	}
	if up, _ := x.on(x.ap, three); up || len(card.pairs) != 1 {
		t.Fatal("the same message counted twice")
	}
	// The access point has not heard our answer and says it again, with a new number
	n := len(*sent)
	if up, err := x.on(x.ap, p.message(infoPair|infoMIC|infoInstall|infoSecure|infoCrypt, append(bytes.Clone(ours), gtk(1, key)...))); !up || err != nil || len(card.pairs) != 1 || len(card.groups) != 1 || len(*sent) != n+1 {
		t.Fatal("a repeated message 3 must be answered and must not set a key again")
	}
	other := bytes.Repeat([]byte{8}, 16)
	if _, err := x.on(x.ap, p.message(infoMIC|infoSecure|infoCrypt, gtk(2, other))); err != nil || len(card.groups) != 2 || !bytes.Equal(card.groups[1], other) {
		t.Fatal("a new group key", err)
	}
	// All keys anew, an hour later
	p.anonce = bytes.Repeat([]byte{6}, 32)
	x.on(x.ap, p.message(infoPair, nil))
	if !p.hears((*sent)[len(*sent)-1]) {
		t.Fatal("the second exchange")
	}
	if up, err := x.on(x.ap, p.message(infoPair|infoMIC|infoInstall|infoSecure|infoCrypt, append(bytes.Clone(ours), gtk(1, bytes.Repeat([]byte{5}, 16))...))); !up || err != nil || len(card.pairs) != 2 {
		t.Fatal("the second exchange", err)
	}
}

func TestWrong(t *testing.T) {
	x, card, p, sent := both("the wrong one")
	x.on(x.ap, p.message(infoPair, nil))
	if p.hears((*sent)[0]) {
		t.Fatal("a wrong password was taken")
	}
	if up, _ := x.on(x.ap, p.message(infoPair|infoMIC|infoInstall|infoCrypt, append(bytes.Clone(ours), gtk(1, make([]byte, 16))...))); up || len(card.pairs) != 0 {
		t.Fatal("a network that does not know the password was taken")
	}
	// Somebody has announced weaker security than the network really has
	x, card, p, sent = both("the right one")
	x.on(x.ap, p.message(infoPair, nil))
	p.hears((*sent)[0])
	weak := bytes.Clone(ours)
	weak[7] = 2
	if up, err := x.on(x.ap, p.message(infoPair|infoMIC|infoInstall|infoCrypt, append(weak, gtk(1, make([]byte, 16))...))); up || err != errOther || len(card.pairs) != 0 {
		t.Fatal("another security was taken", err)
	}
}

func TestFits(t *testing.T) {
	good := ours[2:]
	if !fits(good) || !fits(good[:len(good)-2]) {
		t.Fatal("ours does not fit")
	}
	mixed := unhex("0100000fac040100000fac040200000fac02000fac088000") // WPA2 and WPA3, protected frames possible
	if !fits(mixed) {
		t.Fatal("a network with both does not fit")
	}
	for name, s := range map[string]string{
		"WPA3 only":           "0100000fac040100000fac040100000fac08c000",
		"insists":             "0100000fac040100000fac040200000fac02000fac08c000",
		"TKIP for all":        "0100000fac020100000fac040100000fac020000",
		"TKIP":                "0100000fac040100000fac020100000fac020000",
		"company":             "0100000fac040100000fac040100000fac010000",
		"a count that is far": "0100000fac04ffff000fac040100000fac020000",
		"cut":                 "0100000fac0401",
		"nothing":             "",
	} {
		if fits(unhex(s)) {
			t.Error(name, "fits")
		}
	}
}

func FuzzMessages(f *testing.F) {
	_, _, p, _ := both("the right one")
	f.Add(p.message(infoPair, nil))
	p.ptk = make([]byte, 48)
	f.Add(p.message(infoPair|infoMIC|infoInstall|infoCrypt, append(bytes.Clone(ours), gtk(1, make([]byte, 16))...)))
	f.Fuzz(func(t *testing.T, b []byte) {
		x, card, _, _ := both("the right one")
		x.on(x.ap, b)
		x.on(x.ap, b)
		fits(b)
		element(b, rsnID)
		unwrap(make([]byte, 16), b)
		x.groupKey(b, make([]byte, 8))
		if len(card.pairs)+card.opened != 0 {
			t.Fatal("a stranger set a key")
		}
	})
}

// Somebody who sends many first messages must not keep out the genuine one
func TestManyFirstMessages(t *testing.T) {
	x, card, p, sent := both("the right one")
	x.now = func() time.Time { return time.Unix(5, 0) } // all of it in one second
	one := p.message(infoPair, nil)
	for i := range 150 {
		b := bytes.Clone(one)
		b[17] = byte(i) // another number each time
		x.on(x.ap, b)
	}
	before := len(*sent)
	if up, err := x.on(x.ap, one); up || err != nil || len(*sent) != before+1 {
		t.Fatal("the genuine one got no answer", err)
	}
	for range 1000 {
		x.on(x.ap, one)
	}
	if len(*sent) != 200 || len(card.pairs) != 0 {
		t.Fatal("no limit", len(*sent))
	}
}
