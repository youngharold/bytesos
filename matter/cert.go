// SPDX-License-Identifier: GPL-2.0-only

package matter

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"math/bits"
	"time"
)

// Matter sends certificates in a short TLV form, but the signature in them is
// over the long X.509 form. So whoever checks one must rebuild every byte of
// the X.509 form from the short one.

const (
	certLimit = 400 // the standard allows no longer one

	nameNode   = 17 // tags in the name of a certificate
	nameRoot   = 20
	nameFabric = 21

	usageSign     = 0x01
	usageCertSign = 0x20
	usageCRLSign  = 0x40

	purposeServer = 1
	purposeClient = 2
)

type nameItem struct {
	tag  int // 0x80 is added for the text type PrintableString
	text string
	num  uint64
}

// extensions keeps the order in which the certificate lists them, because the
// signature depends on it.
type extension struct {
	tag      int
	ca       bool
	path     int // how many levels may follow, -1 if not said
	usage    uint16
	purposes []byte
	id       []byte
}

const (
	extBasic = iota + 1
	extUsage
	extPurpose
	extSubjectKey
	extIssuerKey
	extOther
)

type certificate struct {
	serial          []byte
	issuer, subject []nameItem
	from, to        uint32 // seconds since 2000; to = 0 means no end
	public          []byte
	extensions      []extension
	signature       []byte
}

var errCert = errors.New("malformed certificate")

func parseCert(b []byte) (*certificate, error) {
	if len(b) > certLimit {
		return nil, errCert
	}
	e, err := readTLV(b)
	if err != nil {
		return nil, err
	}
	if e.kind != kindStruct || len(e.kids) != 11 {
		return nil, errCert
	}
	for i, k := range e.kids {
		if k.tag != i+1 {
			return nil, errCert
		}
	}
	c := new(certificate)
	number := func(tag int, max uint64) uint64 {
		n, ok := e.get(tag).uint(max)
		if !ok {
			err = errCert
		}
		return n
	}
	text := func(tag, min, max int) []byte {
		b, ok := e.get(tag).bytes(min, max)
		if !ok {
			err = errCert
		}
		return b
	}
	c.serial = text(1, 1, 21) // 20 by the rules; one maker uses 21
	c.from = uint32(number(4, 1<<32-1))
	c.to = uint32(number(5, 1<<32-1))
	c.public = text(9, 65, 65)
	c.signature = text(11, 64, 64)
	// Only one kind of signature, key and curve exists: number 1 of each.
	if number(2, 1)*number(7, 1)*number(8, 1) != 1 || err != nil {
		return nil, errCert
	}
	if c.issuer, err = parseName(e.get(3)); err != nil {
		return nil, err
	}
	if c.subject, err = parseName(e.get(6)); err != nil {
		return nil, err
	}
	c.extensions, err = parseExtensions(e.get(10))
	return c, err
}

func parseName(e element) ([]nameItem, error) {
	if e.kind != kindList || len(e.kids) > 8 {
		return nil, errCert
	}
	var name []nameItem
	for _, k := range e.kids {
		item := nameItem{tag: k.tag, text: string(k.data)}
		if _, known := nameTypes[k.tag&0x7f]; !known || k.tag < 0 {
			return nil, errCert
		}
		if isNumber(k.tag) {
			if k.kind != kindUint || k.tag == nameTag && k.num > 0xffffffff {
				return nil, errCert
			}
			item.num = k.num
		} else if k.kind != kindText {
			return nil, errCert
		}
		name = append(name, item)
	}
	return name, nil
}

func parseExtensions(e element) ([]extension, error) {
	if e.kind != kindList || len(e.kids) > 12 {
		return nil, errCert
	}
	var list []extension
	seen := 0
	for _, k := range e.kids {
		x := extension{tag: k.tag, path: -1}
		ok := k.tag >= extBasic && k.tag <= extOther && (k.tag == extOther || seen>>k.tag&1 == 0)
		switch k.tag {
		case extBasic:
			ok = ok && k.kind == kindStruct && k.get(1).kind == kindBool
			x.ca = k.get(1).isTrue()
			if p := k.get(2); p.kind != kindNone {
				n, small := p.uint(127)
				ok = ok && small
				x.path = int(n)
			}
		case extUsage:
			n, small := k.uint(0x1ff)
			ok = ok && small && n != 0
			x.usage = uint16(n)
		case extPurpose:
			ok = ok && k.kind == kindArray && len(k.kids) > 0 && len(k.kids) <= 6
			for _, p := range k.kids {
				n, small := p.uint(6)
				ok = ok && small && n > 0
				x.purposes = append(x.purposes, byte(n))
			}
		case extSubjectKey, extIssuerKey:
			var right bool
			x.id, right = k.bytes(20, 20)
			ok = ok && right
		case extOther:
			var right bool
			x.id, right = k.bytes(1, certLimit)
			ok = ok && right
		}
		if !ok {
			return nil, errCert
		}
		seen |= 1 << k.tag
		list = append(list, x)
	}
	return list, nil
}

// tlv writes the short form.
func (c *certificate) tlv() []byte {
	var w tlvWriter
	w.open(noTag, kindStruct)
	w.bytes(1, c.serial)
	w.uint(2, 1)
	writeName(&w, 3, c.issuer)
	w.uint(4, uint64(c.from))
	w.uint(5, uint64(c.to))
	writeName(&w, 6, c.subject)
	w.uint(7, 1)
	w.uint(8, 1)
	w.bytes(9, c.public)
	w.open(10, kindList)
	for _, x := range c.extensions {
		x.write(&w)
	}
	w.close()
	w.bytes(11, c.signature)
	w.close()
	return w.b
}

func writeName(w *tlvWriter, tag int, name []nameItem) {
	w.open(tag, kindList)
	for _, item := range name {
		if isNumber(item.tag) {
			w.uint(item.tag, item.num)
		} else {
			w.text(item.tag, item.text)
		}
	}
	w.close()
}

func (x *extension) write(w *tlvWriter) {
	switch x.tag {
	case extBasic:
		w.open(x.tag, kindStruct)
		w.bool(1, x.ca)
		if x.path >= 0 {
			w.uint(2, uint64(x.path))
		}
		w.close()
	case extUsage:
		w.uint(x.tag, uint64(x.usage))
	case extPurpose:
		w.open(x.tag, kindArray)
		for _, p := range x.purposes {
			w.uint(noTag, uint64(p))
		}
		w.close()
	default:
		w.bytes(x.tag, x.id)
	}
}

// From here on: X.509. The numbers in front are the DER types.

func der(kind byte, parts ...[]byte) []byte {
	body := bytes.Join(parts, nil)
	n := len(body)
	switch {
	case n < 0x80:
		return append([]byte{kind, byte(n)}, body...)
	case n < 0x100:
		return append([]byte{kind, 0x81, byte(n)}, body...)
	default:
		return append([]byte{kind, 0x82, byte(n >> 8), byte(n)}, body...)
	}
}

func derNumber(n *big.Int) []byte {
	b := n.Bytes()
	if len(b) == 0 || b[0]&0x80 != 0 {
		b = append([]byte{0}, b...)
	}
	return der(0x02, b)
}

const (
	nameTag    = 22 // a group of controllers, 8 hexadecimal digits instead of 16
	nameDomain = 16
)

// nameTypes are the object identifiers for the tags 1 to 22 of a name.
var nameTypes = map[int]string{
	1: "\x55\x04\x03", 2: "\x55\x04\x04", 3: "\x55\x04\x05", 4: "\x55\x04\x06",
	5: "\x55\x04\x07", 6: "\x55\x04\x08", 7: "\x55\x04\x0a", 8: "\x55\x04\x0b",
	9: "\x55\x04\x0c", 10: "\x55\x04\x29", 11: "\x55\x04\x2a", 12: "\x55\x04\x2b",
	13: "\x55\x04\x2c", 14: "\x55\x04\x2e", 15: "\x55\x04\x41",
	nameDomain: "\x09\x92\x26\x89\x93\xf2\x2c\x64\x01\x19",
	17:         matterName + "\x01", 18: matterName + "\x02", 19: matterName + "\x03",
	20: matterName + "\x04", 21: matterName + "\x05", 22: matterName + "\x06",
}

const matterName = "\x2b\x06\x01\x04\x01\x82\xa2\x7c\x01"

func isNumber(tag int) bool { return tag >= nameNode && tag <= nameTag }

func derName(name []nameItem) []byte {
	var parts [][]byte
	for _, item := range name {
		kind, text := byte(0x0c), item.text
		switch {
		case item.tag == nameTag:
			text = fmt.Sprintf("%08X", item.num)
		case isNumber(item.tag):
			text = fmt.Sprintf("%016X", item.num)
		case item.tag == nameDomain:
			kind = 0x16
		case item.tag&0x80 != 0:
			kind = 0x13
		}
		id := der(0x06, []byte(nameTypes[item.tag&0x7f]))
		parts = append(parts, der(0x31, der(0x30, id, der(kind, []byte(text)))))
	}
	return der(0x30, parts...)
}

var year2000 = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

func derTime(seconds uint32, end bool) []byte {
	if end && seconds == 0 {
		return der(0x18, []byte("99991231235959Z"))
	}
	t := year2000.Add(time.Duration(seconds) * time.Second)
	if t.Year() >= 2050 {
		return der(0x18, []byte(t.Format("20060102150405Z")))
	}
	return der(0x17, []byte(t.Format("060102150405Z")))
}

func (x *extension) der() []byte {
	if x.tag == extOther {
		return x.id // the short form already carries it whole
	}
	var number byte
	var critical, value []byte
	yes := der(0x01, []byte{0xff})
	switch x.tag {
	case extBasic:
		number, critical = 19, yes
		var parts [][]byte
		if x.ca {
			parts = append(parts, yes)
		}
		if x.path >= 0 {
			parts = append(parts, der(0x02, []byte{byte(x.path)}))
		}
		value = der(0x30, parts...)
	case extUsage:
		number, critical = 15, yes
		value = derBits(x.usage)
	case extPurpose:
		number, critical = 37, yes
		var parts [][]byte
		for _, p := range x.purposes {
			last := [7]byte{0, 1, 2, 3, 4, 8, 9}[p]
			parts = append(parts, der(0x06, []byte{0x2b, 6, 1, 5, 5, 7, 3, last}))
		}
		value = der(0x30, parts...)
	case extSubjectKey:
		number, value = 14, der(0x04, x.id)
	case extIssuerKey:
		number, value = 35, der(0x30, der(0x80, x.id))
	}
	return der(0x30, der(0x06, []byte{0x55, 0x1d, number}), critical, der(0x04, value))
}

// derBits writes a bit string: X.509 counts bits from the left and leaves out
// the zeros at the end.
func derBits(v uint16) []byte {
	turned := bits.Reverse16(v)
	b := []byte{byte(turned >> 8), byte(turned)}
	if b[1] == 0 {
		b = b[:1]
	}
	unused := byte(bits.TrailingZeros8(b[len(b)-1]))
	return der(0x03, []byte{unused}, b)
}

var (
	derECDSA = der(0x30, der(0x06, []byte{0x2a, 0x86, 0x48, 0xce, 0x3d, 4, 3, 2}))
	derP256  = der(0x30, der(0x06, []byte{0x2a, 0x86, 0x48, 0xce, 0x3d, 2, 1}),
		der(0x06, []byte{0x2a, 0x86, 0x48, 0xce, 0x3d, 3, 1, 7}))
)

// signed is the part of the X.509 form that the signature covers.
func (c *certificate) signed() []byte {
	var list [][]byte
	for i := range c.extensions {
		list = append(list, c.extensions[i].der())
	}
	return der(0x30,
		der(0xa0, der(0x02, []byte{2})),
		der(0x02, c.serial),
		derECDSA,
		derName(c.issuer),
		der(0x30, derTime(c.from, false), derTime(c.to, true)),
		derName(c.subject),
		der(0x30, derP256, der(0x03, []byte{0}, c.public)),
		der(0xa3, der(0x30, list...)))
}

// x509 is the whole X.509 form.
func (c *certificate) x509() []byte {
	r, s := signatureNumbers(c.signature)
	return der(0x30, c.signed(), derECDSA, der(0x03, []byte{0}, der(0x30, derNumber(r), derNumber(s))))
}

func signatureNumbers(b []byte) (r, s *big.Int) {
	return new(big.Int).SetBytes(b[:32]), new(big.Int).SetBytes(b[32:])
}

// sign and signedBy use the form of Matter: two numbers of 32 bytes.
func sign(key *ecdsa.PrivateKey, parts ...[]byte) ([]byte, error) {
	r, s, err := ecdsa.Sign(rand.Reader, key, hashOf(parts...))
	if err != nil {
		return nil, err
	}
	b := make([]byte, 64)
	r.FillBytes(b[:32])
	s.FillBytes(b[32:])
	return b, nil
}

func signedBy(public, signature []byte, parts ...[]byte) bool {
	key, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), public)
	if err != nil || len(signature) != 64 {
		return false
	}
	r, s := signatureNumbers(signature)
	return ecdsa.Verify(key, hashOf(parts...), r, s)
}

func (c *certificate) extension(tag int) extension {
	for _, x := range c.extensions {
		if x.tag == tag {
			return x
		}
	}
	return extension{path: -1}
}

// one returns the number with this tag if the name has exactly one of them.
func one(name []nameItem, tag int) (n uint64, ok bool) {
	for _, item := range name {
		if item.tag == tag {
			if ok {
				return 0, false
			}
			n, ok = item.num, true
		}
	}
	return n, ok
}

// isIssuerOf says whether c may sign certificates and has signed this one.
func (c *certificate) isIssuerOf(child *certificate) bool {
	return c.extension(extBasic).ca &&
		c.extension(extUsage).usage&usageCertSign != 0 &&
		bytes.Equal(derName(c.subject), derName(child.issuer)) &&
		len(child.extension(extIssuerKey).id) == 20 &&
		bytes.Equal(c.extension(extSubjectKey).id, child.extension(extIssuerKey).id) &&
		signedBy(c.public, child.signature, child.signed())
}

// checkChain checks the certificate of a node, with or without one certificate
// between it and the root, and returns it. Dates are not looked at: an old phone
// often has a wrong clock, and all certificates of our own fabric come from this
// program, which gives them no end.
func checkChain(root *certificate, middle, node []byte, fabric, id uint64) (*certificate, error) {
	c, err := parseCert(node)
	if err != nil {
		return nil, err
	}
	issuer := root
	if middle != nil {
		if issuer, err = parseCert(middle); err != nil {
			return nil, err
		}
		if f, has := one(issuer.subject, nameFabric); has && f != fabric {
			return nil, errors.New("certificate in the middle is from another fabric")
		}
		if !root.isIssuerOf(issuer) || root.extension(extBasic).path == 0 {
			return nil, errors.New("certificate in the middle is not from our root")
		}
	}
	if !issuer.isIssuerOf(c) {
		return nil, errors.New("certificate of the node is not from our root")
	}
	purposes := c.extension(extPurpose).purposes
	if c.extension(extBasic).ca || c.extension(extUsage).usage&usageSign == 0 ||
		!bytes.Contains(purposes, []byte{purposeClient}) || !bytes.Contains(purposes, []byte{purposeServer}) {
		return nil, errors.New("certificate is not one of a node")
	}
	f, okF := one(c.subject, nameFabric)
	n, okN := one(c.subject, nameNode)
	if !okF || !okN || f != fabric || n != id {
		return nil, errors.New("certificate is from another node")
	}
	return c, nil
}
