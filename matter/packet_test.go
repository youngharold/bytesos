// SPDX-License-Identifier: GPL-2.0-only

package matter

import (
	"bytes"
	"encoding/hex"
	"errors"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

func TestCodes(t *testing.T) {
	for text, want := range map[string]Code{
		// PairingCodeSchemaTest.ts of matter.js
		"26318621095":              {34567890, 11, true},
		"MT:YNJV7VSC00CMVH7SR00":   {34567890, 2976, false},
		" mt:ynjv7vsc00cmvh7sr00 ": {34567890, 2976, false},
		// TestHelpers.h and TestQRCode.cpp of connectedhomeip
		"MT:M5L90MP500K64J00000": {2048, 128, false},
		"1604-371-4310":          {23456789, 7, true},
		// the example device of connectedhomeip
		"34970112332": {20202021, 0xf, true},
		// TestManualCode.cpp of connectedhomeip, where the check digit is left out
		withCheck("0000010000"):           {1, 0, true},
		withCheck("52927623630456200032"): {38728284, 0x5, true},
		withCheck("40000100000000100001"): {1, 0, true},
	} {
		if got, err := ParseCode(text); err != nil || got != want {
			t.Errorf("%s: %+v %v", text, got, err)
		}
	}
	// These two hold a passcode that no device may have, above 99999998.
	for _, digits := range []string{"2361087535", "63610875354536714526"} {
		if got, err := parseDigits(withCheck(digits)); err != nil || got != (Code{123456780, 0xa, true}) {
			t.Errorf("%s: %+v %v", digits, got, err)
		}
	}
	for _, text := range []string{
		withCheck("2361087535"), "", "1", "26318621096", "62318621095", "2631862109", "263186210951", "2631862109X", "24184.21968", "02684354589",
		"MT:", "MT:YNJV7VSC00CMVH7SR0", "MT:YNJV7VSC00", "MT:!NJV7VSC00CMVH7SR00", "MT:ZNJV7VSC00CMVH7SR00",
		"MT:YNJV7VSC00ANG46Y900", // holds the passcode 12345678
		strings.Repeat("9", 5000), "MT:" + strings.Repeat("A", 5000),
	} {
		if c, err := ParseCode(text); !errors.Is(err, ErrCode) {
			t.Errorf("%.30s accepted: %+v", text, c)
		}
	}
	for _, p := range []uint32{0, 11111111, 22222222, 88888888, 99999999, 12345678, 87654321, 1 << 27} {
		if goodPasscode(p) {
			t.Errorf("passcode %d accepted", p)
		}
	}
}

// withCheck adds the one digit that fits.
func withCheck(digits string) string {
	for d := '0'; ; d++ {
		if verhoeffGood(strings.ReplaceAll(digits, "-", "") + string(d)) {
			return digits + string(d)
		}
	}
}

func TestVerhoeff(t *testing.T) {
	// The usual examples of this check digit: 236 has 3, 12345 has 1.
	for _, s := range []string{"2363", "123451"} {
		if !verhoeffGood(s) {
			t.Error(s)
		}
	}
	good := "26318621095"
	for i := range good {
		for d := byte('0'); d <= '9'; d++ {
			if d != good[i] && verhoeffGood(good[:i]+string(d)+good[i+1:]) {
				t.Errorf("wrong digit at %d not found", i)
			}
		}
		if i > 0 && good[i] != good[i-1] && verhoeffGood(good[:i-1]+good[i:i+1]+good[i-1:i]+good[i+1:]) {
			t.Errorf("swap at %d not found", i)
		}
	}
}

func TestTLV(t *testing.T) {
	// Tags of appendix A.12 of the Matter Core Specification, as quoted in
	// TlvCodecTest.ts of matter.js; the value 42 is added.
	for s, tag := range map[string]int{
		"042a": noTag, "24012a": 1, "4401002a": otherTag, "64a08601002a": otherTag,
		"c4f1ffedde01002a": otherTag, "e4f1ffeddeedfe55aa2a": otherTag,
	} {
		e, err := readTLV(unhex(t, s))
		if n, ok := e.uint(255); err != nil || e.tag != tag || !ok || n != 42 {
			t.Errorf("%s: %+v %v", s, e, err)
		}
	}
	// Numbers of all sizes.
	for s, want := range map[string]int64{"00ef": -17, "01efff": -17, "02efffffff": -17, "03efffffffffffffff": -17, "002a": 42, "0290dcbbf6": -155460464} {
		if e, err := readTLV(unhex(t, s)); err != nil || e.kind != kindInt || int64(e.num) != want {
			t.Errorf("%s: %d %v", s, int64(e.num), err)
		}
	}
	for what, s := range map[string]string{
		"nothing": "", "end only": "18", "open struct": "1524012a", "rest": "042a00", "cut number": "05ff",
		"cut text": "0c0541", "huge text": "0fffffffffffffffff41", "bad text": "0c01ff", "unknown type": "19",
		"struct without tag": "15042a18", "array with tag": "1624012a18",
		"too deep": strings.Repeat("16", 40) + strings.Repeat("18", 40),
		"too many": "16" + strings.Repeat("14", 5000) + "18",
	} {
		if _, err := readTLV(unhex(t, s)); err == nil {
			t.Error(what, "accepted")
		}
	}
	var w tlvWriter
	w.open(noTag, kindStruct)
	w.uint(1, 0x100)
	w.bool(2, true)
	w.null(3)
	w.text(4, "Hi")
	w.uint(5, 1<<40)
	w.uint(6, 70000)
	w.bytes(7, []byte{9})
	w.close()
	same(t, "written", w.b, "1525010001"+"2902"+"3403"+"2c04024869"+"2705"+"0000000000010000"+"260670110100"+"30070109"+"18")
}

func TestPackets(t *testing.T) {
	// The first two messages of a real pairing.
	for _, name := range []string{"pbkdfRequest", "pbkdfResponse"} {
		b := unhex(t, recordedPackets[name])
		h, size, err := readHeader(b)
		if err != nil {
			t.Fatal(err)
		}
		m, err := readMessage(b[size:])
		if err != nil {
			t.Fatal(err)
		}
		if name == "pbkdfRequest" && (m.op != opParamRequest || !m.starter || !m.reliable || !h.hasSource || h.hasDest) ||
			name == "pbkdfResponse" && (m.op != opParamResponse || m.starter || !m.acks || h.hasSource || !h.hasDest) {
			t.Errorf("%s: %+v %+v", name, h, m)
		}
		same(t, name, append(h.bytes(), m.bytes()...), recordedPackets[name])
	}
	plain := unhex(t, recordedPackets["pbkdfRequest"])
	_, size, _ := readHeader(plain)
	want, _ := readMessage(plain[size:])
	for _, name := range []string{"withExtension", "withSecuredExtension"} {
		b := unhex(t, recordedPackets[name])
		_, size, err := readHeader(b)
		if err != nil {
			t.Fatal(name, err)
		}
		if m, err := readMessage(b[size:]); err != nil || !bytes.Equal(m.payload, want.payload) {
			t.Error(name, err)
		}
	}
	// The examples of the standard: TestMessageHeader.cpp of connectedhomeip.
	same(t, "header", header{session: 0x7788, counter: 0x11223344}.bytes(), "0088770044332211")
	for what, s := range map[string]string{
		"group": "02eeddc1403020105634", "newer version": "1000000001000000", "short": "00000000010000",
		"cut source": "04000000010000000102", "control": "0001004001000000", "cut extension": "0001002001000000ffff00",
	} {
		if _, _, err := readHeader(unhex(t, s)); err == nil {
			t.Error(what, "accepted")
		}
	}
}

func TestRecordedSession(t *testing.T) {
	b := unhex(t, recordedPackets["sealed"])
	h, size, err := readHeader(b)
	if err != nil {
		t.Fatal(err)
	}
	box, err := newCCM(unhex(t, recordedPackets["openKey"]), nonceSize, tagSize)
	if err != nil {
		t.Fatal(err)
	}
	text, err := box.Open(nil, nonce(h.security, h.counter, 0), b[size:], b[:size])
	if err != nil {
		t.Fatal(err)
	}
	m, err := readMessage(text)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "opened", m.payload, recordedPackets["opened"])

	// The other direction: a report, encrypted.
	if box, err = newCCM(unhex(t, recordedPackets["sealKey"]), nonceSize, tagSize); err != nil {
		t.Fatal(err)
	}
	h = header{session: 0x8d4b, counter: 12519906}
	report := unhex(t, recordedPackets["payload"])
	m = message{op: opReport, exchange: 0x048d, protocol: protocolInteraction, reliable: true, acks: true, ack: 0x00531422, payload: report}
	same(t, "sealed", box.Seal(nil, nonce(0, h.counter, 0), m.bytes(), h.bytes()), recordedPackets["sealedPayload"])
	e, err := readTLV(report)
	if err != nil {
		t.Fatal(err)
	}
	values, err := collect(nil, e.get(1))
	if err != nil || len(values) != 8 {
		t.Fatalf("%d values, %v", len(values), err)
	}
	if n, ok := find(values, 0, 0x28, 2).uint(0xffff); !ok || n != 0xfff1 {
		t.Errorf("maker is %#x in %+v", n, values)
	}
}

// Our own questions against the recorded one.
func TestReadRequest(t *testing.T) {
	want := unhex(t, recordedPackets["opened"])
	want[len(want)-2] = revision
	all := func(cluster, attribute uint32) path { return path{everyEndpoint, cluster, attribute} }
	root := func(cluster, attribute uint32) path { return path{0, cluster, attribute} }
	got := readRequest(true, all(0x31, 0xfffc), root(0x30, 0), root(0x30, 1), root(0x30, 2), root(0x30, 3), root(0x28, 2), root(0x28, 4), all(0x31, 3))
	same(t, "read request", got, hex.EncodeToString(want))
}

func TestRecordedCase(t *testing.T) {
	v := func(name string) []byte { return unhex(t, recordedCase[name]) }
	key, err := sigmaKey(v("2.shared"), "Sigma2", v("ipk"), v("2.random"), v("2.responderKey"), hashOf(v("2.sigma1")))
	if err != nil {
		t.Fatal(err)
	}
	same(t, "key of sigma 2", key, recordedCase["2.key"])
	signed := signedKeys(v("2.noc"), nil, v("2.responderKey"), v("2.initiatorKey"))
	same(t, "signed in sigma 2", signed, recordedCase["2.signed"])
	noc, err := parseCert(v("2.noc"))
	if err != nil {
		t.Fatal(err)
	}
	if !signedBy(noc.public, v("2.signature"), signed) || signedBy(noc.public, v("2.signature"), signed[1:]) {
		t.Error("signature in sigma 2")
	}
	box, err := newCCM(key, nonceSize, tagSize)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "sigma 2", box.Seal(nil, []byte(nonceSigma2), v("2.plain"), nil), recordedCase["2.sealed"])

	if key, err = sigmaKey(v("3.shared"), "Sigma3", v("ipk"), hashOf(v("3.sigma1"), v("3.sigma2"))); err != nil {
		t.Fatal(err)
	}
	same(t, "key of sigma 3", key, recordedCase["3.key"])
	sigma3, err := readTLV(v("3.sigma3"))
	if err != nil {
		t.Fatal(err)
	}
	if box, err = newCCM(key, nonceSize, tagSize); err != nil {
		t.Fatal(err)
	}
	plain, err := box.Open(nil, []byte(nonceSigma3), sigma3.get(1).data, nil)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "sigma 3", plain, recordedCase["3.plain"])
	inner, err := readTLV(plain)
	if err != nil {
		t.Fatal(err)
	}
	noc3 := inner.get(1).data
	signed = signedKeys(noc3, nil, v("3.initiatorKey"), v("3.responderKey"))
	same(t, "signed in sigma 3", signed, recordedCase["3.signed"])
	c, err := parseCert(noc3)
	if err != nil {
		t.Fatal(err)
	}
	if !signedBy(c.public, inner.get(3).data, signed) {
		t.Error("signature in sigma 3")
	}
	keys, err := derive(v("3.shared"), append(v("ipk"), hashOf(v("3.sigma1"), v("3.sigma2"), v("3.sigma3"))...), "SessionKeys", 48)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "session key", keys[:16], recordedCase["3.sessionKey"])
}

func TestMemberName(t *testing.T) {
	// The example of the standard for operational discovery.
	if s := memberName(unhex(t, "87e1b004e235a130"), 0x8FC7772401CD0696); s != "87E1B004E235A130-8FC7772401CD0696" {
		t.Error(s)
	}
	// TestServiceNaming.cpp of connectedhomeip.
	if s := memberName(unhex(t, "1122334455667788"), 0x123456789abcdef); s != "1122334455667788-0123456789ABCDEF" {
		t.Error(s)
	}
	if s := (Code{Discriminator: 3, Short: true}).service(); s != "_S3._sub._matterc._udp" {
		t.Error(s)
	}
	if s := (Code{Discriminator: 4095}).service(); s != "_L4095._sub._matterc._udp" {
		t.Error(s)
	}
}

func TestWindow(t *testing.T) {
	w := newWindow()
	for i, step := range []struct {
		counter uint32
		want    bool
	}{
		{100, true}, {100, false}, {99, true}, {99, false}, {102, true}, {101, true}, {101, false}, {100, false},
		{70, true}, {69, false}, {5000, true}, {4968, true}, {4968, false}, {4967, false}, {102, false}, {5032, true}, {5000, false}, {5001, true}, {0, false},
	} {
		if w.isNew(step.counter) != step.want {
			t.Errorf("step %d, counter %d: want %v", i, step.counter, step.want)
		}
	}
}

func TestBackOff(t *testing.T) {
	// 300 ms with the constants of the standard: 1.1, 1.6 and up to a quarter more.
	for try, want := range []int{330, 330, 528, 844, 1351} {
		low := backOff(300*time.Millisecond, try, 0).Milliseconds()
		high := backOff(300*time.Millisecond, try, 1).Milliseconds()
		if low != int64(want) || high < low*5/4 || high > low*5/4+2 {
			t.Errorf("try %d: %d to %d ms, want %d", try, low, high, want)
		}
	}
	d := defaultTiming()
	d.set(1, 1<<40)
	d.set(2, 0)
	if d.idle > slowest || d.active < 20*time.Millisecond {
		t.Error("the device can choose any pause:", d)
	}
}

func TestLevels(t *testing.T) {
	l := Light{Min: 1, Max: 254}
	for percent, want := range map[int]uint8{1: 3, 50: 127, 100: 254, 300: 254} {
		if got := l.level(percent); got != want {
			t.Errorf("%d %%: %d, want %d", percent, got, want)
		}
	}
	if got := (Light{Min: 20, Max: 200}).level(1); got != 21 {
		t.Error("the lowest step means off:", got)
	}
}

// damaged calls f with many changed and cut copies of good input. f must come
// back, whatever it gets.
func damaged(good [][]byte, f func([]byte)) {
	chance := rand.New(rand.NewPCG(3, 4))
	for range 40000 {
		b := bytes.Clone(good[chance.IntN(len(good))])
		for range 1 + chance.IntN(4) {
			b[chance.IntN(len(b))] = byte(chance.Uint32())
		}
		if chance.IntN(3) == 0 {
			b = b[:chance.IntN(len(b)+1)]
		}
		f(b)
	}
}

func TestDamagedInput(t *testing.T) {
	var certs, packets, payloads [][]byte
	for _, c := range publishedChains {
		certs = append(certs, unhex(t, c.tlv))
	}
	for _, name := range []string{"pbkdfRequest", "pbkdfResponse", "withExtension", "withSecuredExtension", "sealed"} {
		packets = append(packets, unhex(t, recordedPackets[name]))
	}
	for _, name := range []string{"payload", "opened"} {
		payloads = append(payloads, unhex(t, recordedPackets[name]))
	}
	damaged(certs, tryCert)
	damaged(packets, tryPacket)
	damaged(payloads, tryPayload)
}

func tryCert(b []byte) {
	keyOfRequest(b)
	c, err := parseCert(b)
	if err != nil {
		return
	}
	c.x509()
	if again, err := parseCert(c.tlv()); err != nil || !bytes.Equal(again.signed(), c.signed()) {
		panic("a certificate changes when it is written again")
	}
}

func tryPacket(b []byte) {
	_, size, err := readHeader(b)
	if err != nil {
		return
	}
	if m, err := readMessage(b[size:]); err == nil {
		expect(m, m.op)
		readStatus(m.payload)
		tryPayload(m.payload)
	}
}

func tryPayload(b []byte) {
	e, err := readTLV(b)
	if err != nil {
		return
	}
	if values, err := collect(nil, e.get(1)); err == nil {
		lightsOf(Device{}, values)
	}
}

func FuzzPayload(f *testing.F) {
	f.Add(unhex(f, recordedPackets["payload"]))
	f.Fuzz(func(_ *testing.T, b []byte) { tryPayload(b) })
}

func FuzzPacket(f *testing.F) {
	f.Add(unhex(f, recordedPackets["pbkdfResponse"]))
	f.Fuzz(func(_ *testing.T, b []byte) { tryPacket(b) })
}

func FuzzCertificate(f *testing.F) {
	f.Add(unhex(f, publishedChains[0].tlv))
	f.Fuzz(func(_ *testing.T, b []byte) { tryCert(b) })
}

func FuzzCode(f *testing.F) {
	f.Add("26318621095")
	f.Fuzz(func(_ *testing.T, s string) { ParseCode(s) })
}
