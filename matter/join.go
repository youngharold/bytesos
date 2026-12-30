// SPDX-License-Identifier: GPL-2.0-only

package matter

import (
	"bytes"
	"cmp"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"encoding/asn1"
	"errors"
	"fmt"
	"time"

	"bytesos/matter/mdns"
)

const (
	clusterBasic      = 0x0028
	clusterCommission = 0x0030
	clusterCredential = 0x003e

	attrMaker     = 0x01
	attrMakerID   = 0x02
	attrProduct   = 0x03
	attrProductID = 0x04
	attrLabel     = 0x05

	cmdArmFailSafe = 0x00
	cmdComplete    = 0x04

	cmdCertificate  = 0x02
	cmdRequest      = 0x04
	cmdAddNode      = 0x06
	cmdRemoveFabric = 0x0a
	cmdAddRoot      = 0x0b

	attrFabrics     = 0x01
	attrFabricIndex = 0x05

	// failSafe is how long the device keeps half-made settings if this side
	// disappears. Then it goes back to how it was before.
	failSafe = 120

	// This controller has no number from the alliance, so it takes one of those
	// that are kept free for tests.
	vendorTest = 0xfff1

	// Several devices can have the same hint. Each has some time for itself, so
	// that others are not bothered without need; then the next is tried as well.
	headStart = time.Second
	maxTried  = 16
)

// Join makes a device a member of this controller's fabric with the code from
// its sharing page. The apps it already belongs to keep it. If something goes
// wrong on the way, the device is set back to how it was. A device that is still
// a member from an earlier time comes back under its old node number.
func (c *Controller) Join(ctx context.Context, code string) (Device, error) {
	want, err := ParseCode(code)
	if err != nil {
		return Device{}, err
	}
	look, stop := context.WithTimeout(ctx, c.look)
	defer stop()
	found := make(chan mdns.Service, 8)
	looked := make(chan error, 1)
	go func() {
		looked <- c.find.Watch(look, want.service(), func(s mdns.Service) bool {
			if want.fits(s) {
				select {
				case found <- s:
				default: // so many devices with this hint cannot be true
				}
			}
			return false
		})
		close(found)
	}()
	right := c.pick(ctx, found, want.Passcode, func() {
		time.AfterFunc(c.look/5, stop) // another one would have answered by then
	})
	stop()
	if right.line != nil {
		defer right.line.close()
		return c.admit(ctx, right.line, right.where)
	}
	if ctx.Err() != nil {
		return Device{}, because(ErrStopped, ctx.Err())
	}
	if err := <-looked; err != nil {
		return Device{}, because(ErrNetwork, err)
	}
	return Device{}, right.err
}

// attempt is what came out of one device: an open line, or an error.
type attempt struct {
	line  *session
	where place
	err   error
}

// pick speaks to the devices that were found, until one knows the passcode. It
// calls failed for every one that does not.
func (c *Controller) pick(ctx context.Context, found <-chan mdns.Service, passcode uint32, failed func()) attempt {
	ctx, end := context.WithCancel(ctx)
	defer end()
	best := attempt{err: because(ErrNotFound, errors.New("no announcement fits"))}
	results := make(chan attempt)
	running, tried := 0, 0
	turn := time.NewTimer(0)
	defer turn.Stop()
	var next <-chan mdns.Service // found when it is the turn of the next one, else nothing
	for found != nil || running > 0 {
		select {
		case <-turn.C:
			next = found
		case s, more := <-next:
			next = nil
			if !more || tried == maxTried {
				found = nil
				break
			}
			tried++
			running++
			go func() {
				where := placeOf(s)
				c.road(ctx, where)
				line, err := c.link.pase(ctx, where.to, where.timing, passcode)
				results <- attempt{line, where, err}
			}()
			turn.Reset(headStart)
		case a := <-results:
			running--
			switch {
			case best.line != nil:
				if a.line != nil {
					a.line.close() // two with the same code; one is enough
				}
			case a.line != nil:
				best, found, next = a, nil, nil
				end()
			default:
				if errors.Is(best.err, ErrNotFound) || errors.Is(best.err, ErrNoAnswer) {
					best.err = a.err // one that answered says more than one that did not
				}
				failed()
				turn.Reset(0)
			}
		}
	}
	return best
}

func (c Code) service() string {
	if c.Short {
		return fmt.Sprintf("_S%d._sub.%s", c.Discriminator, serviceShared)
	}
	return fmt.Sprintf("_L%d._sub.%s", c.Discriminator, serviceShared)
}

// fits checks that the device has this hint and waits for a controller now.
func (c Code) fits(s mdns.Service) bool {
	var d uint16
	if n, err := fmt.Sscanf(s.Text["d"], "%d", &d); n != 1 || err != nil || d > 0xfff {
		return false
	}
	if c.Short {
		d >>= 8
	}
	return d == c.Discriminator && s.Text["cm"] != "" && s.Text["cm"] != "0"
}

// admit does everything between the first contact and the full membership.
func (c *Controller) admit(ctx context.Context, line *session, where place) (d Device, err error) {
	node := randomID()
	if err := line.arm(ctx, failSafe); err != nil {
		return Device{}, err
	}
	var member *session
	completing := false
	defer func() {
		if err != nil {
			d = Device{}
			// Also when the caller has given up: the device must not wait.
			undo, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer stop()
			line.undo(undo, member, completing)
		}
	}()

	if d, err = line.describe(ctx); err != nil {
		return d, err
	}
	d.Node = node
	public, err := line.nodeKey(ctx, &d)
	if err != nil {
		return d, err
	}
	cert, err := nodeCert(c.m.rootKey, c.m.root, c.m.ID, node, public)
	if err != nil {
		return d, err
	}
	if err = line.addNode(ctx, c.m, cert); errors.Is(err, ErrTwice) {
		return c.takeOver(ctx, line, where, d)
	}
	if err != nil {
		return d, err
	}
	if member, err = c.meet(ctx, where, node); err != nil {
		return d, err
	}
	completing = true
	if err = member.complete(ctx); err != nil {
		return d, err
	}
	c.keep(node, member)
	return d, nil
}

// undo sets a device back that did not join. If the last step was on its way,
// the device may have done it. Then line is closed, or the end of the fail-safe
// changes nothing any more, and the member must be removed.
func (line *session) undo(ctx context.Context, member *session, completing bool) {
	line.reuse() // neither of them is worth a long wait
	if member != nil {
		defer member.close()
		member.reuse()
	}
	err := line.arm(ctx, 0)
	switch {
	case completing:
		member.remove(ctx)
	case err != nil && member != nil:
		member.arm(ctx, 0)
	}
}

// meet opens the first session with a new member. Its new name comes up in the
// network now. If the announcement gets lost, the device is most likely still
// where it was.
func (c *Controller) meet(ctx context.Context, where place, node uint64) (*session, error) {
	if there, err := c.findMember(ctx, node, c.look); err == nil {
		where = there
	}
	return c.link.openCase(ctx, c.m, where.to, where.timing, node)
}

// takeOver takes back a device that is still a member of our fabric: this side
// did not hear that it had joined, or could not reach it to remove it.
func (c *Controller) takeOver(ctx context.Context, line *session, where place, d Device) (Device, error) {
	node, err := line.memberAs(ctx, c.m)
	if err != nil {
		return d, err
	}
	if err := line.arm(ctx, 0); err != nil { // nothing new is needed from it
		return d, err
	}
	member, err := c.meet(ctx, where, node)
	if err != nil {
		return d, err
	}
	// The number is only what the device said. It must not be the one of another
	// device of ours, so both must have the same certificate of the maker; the
	// one with the code has already proven that it is its own.
	cert, err := member.makerCert(ctx, 1)
	if err == nil && !bytes.Equal(cert, d.MakerCertificates[0]) {
		err = because(ErrTrust, errors.New("the device named the number of another one"))
	}
	if err != nil {
		member.close()
		return d, err
	}
	d.Node = node
	c.keep(node, member)
	return d, nil
}

// memberAs returns the number that the device has in our fabric.
func (s *session) memberAs(ctx context.Context, m *membership) (uint64, error) {
	// Not filtered, because a line made with a code belongs to no fabric.
	values, err := s.readReports(ctx, readRequest(false, path{0, clusterCredential, attrFabrics}))
	if err != nil {
		return 0, err
	}
	for _, f := range find(values, 0, clusterCredential, attrFabrics).kids {
		public, _ := f.get(1).bytes(65, 65)
		fabric, _ := f.get(3).uint(1<<64 - 1)
		node, _ := f.get(4).uint(1<<64 - 1)
		if bytes.Equal(public, m.root.public) && fabric == m.ID && node != 0 {
			return node, nil
		}
	}
	return 0, because(ErrTwice, errors.New("but it does not list this controller"))
}

// commissioned reads the answer of the commands that build up a membership.
func commissioned(e element, err error) error {
	if err != nil {
		return err
	}
	code, ok := e.get(0).uint(0xff)
	switch {
	case !ok:
		return because(ErrStrange, errMessage)
	case code == 0:
		return nil
	case code == codeOtherAdmin:
		return because(ErrBusy, commissionError(code))
	}
	return because(ErrRefused, commissionError(code))
}

const (
	codeNoFailSafe = 3
	codeOtherAdmin = 4
)

type commissionError uint64

func (c commissionError) Error() string { return fmt.Sprintf("commissioning error %d", uint64(c)) }

// arm starts the fail-safe of the device, or ends it with 0 seconds: then the
// device forgets everything since the start.
func (s *session) arm(ctx context.Context, seconds uint64) error {
	return commissioned(s.invoke(ctx, 0, clusterCommission, cmdArmFailSafe, func(w *tlvWriter) {
		w.uint(0, seconds)
		w.uint(1, 0)
	}))
}

// complete makes the membership last. If the answer is lost, the device may
// have done it already; then it says the second time that no fail-safe runs.
func (s *session) complete(ctx context.Context) error {
	err := commissioned(s.invoke(ctx, 0, clusterCommission, cmdComplete, nil))
	if ctx.Err() != nil || !errors.Is(err, errLate) && !errors.Is(err, errUnheard) {
		return err
	}
	err = commissioned(s.invoke(ctx, 0, clusterCommission, cmdComplete, nil))
	var code commissionError
	if errors.As(err, &code) && code == codeNoFailSafe {
		return nil
	}
	return err
}

func (s *session) describe(ctx context.Context) (Device, error) {
	var paths []path
	for _, a := range []uint32{attrMaker, attrMakerID, attrProduct, attrProductID, attrLabel} {
		paths = append(paths, path{0, clusterBasic, a})
	}
	values, err := s.read(ctx, paths...)
	if err != nil {
		return Device{}, err
	}
	get := func(a uint32) element { return find(values, 0, clusterBasic, a) }
	vendor, _ := get(attrMakerID).uint(0xffff)
	product, _ := get(attrProductID).uint(0xffff)
	d := Device{
		Name: clean(get(attrLabel)), Maker: clean(get(attrMaker)), Product: clean(get(attrProduct)),
		VendorID: uint16(vendor), ProductID: uint16(product),
	}
	if d.Name == "" {
		d.Name = d.Product
	}
	return d, nil
}

// makerCert returns a certificate that the maker has put into the device: 1 is
// its own, 2 the one above.
func (s *session) makerCert(ctx context.Context, kind uint64) ([]byte, error) {
	e, err := s.invoke(ctx, 0, clusterCredential, cmdCertificate, func(w *tlvWriter) { w.uint(0, kind) })
	if err != nil {
		return nil, err
	}
	b, ok := e.get(0).bytes(1, 600)
	if !ok {
		return nil, because(ErrStrange, errMessage)
	}
	return bytes.Clone(b), nil
}

// nodeKey lets the device make a new key for our fabric and returns the public
// half. The device signs it with the key that its maker gave it.
func (s *session) nodeKey(ctx context.Context, d *Device) ([]byte, error) {
	for kind := uint64(1); kind <= 2; kind++ {
		cert, err := s.makerCert(ctx, kind)
		if err != nil {
			return nil, err
		}
		d.MakerCertificates = append(d.MakerCertificates, cert)
	}
	nonce := randomBytes(32)
	e, err := s.invoke(ctx, 0, clusterCredential, cmdRequest, func(w *tlvWriter) { w.bytes(0, nonce) })
	if err != nil {
		return nil, err
	}
	content, ok1 := e.get(0).bytes(1, 900)
	signature, ok2 := e.get(1).bytes(64, 64)
	if !ok1 || !ok2 {
		return nil, because(ErrStrange, errMessage)
	}
	if err := signedByMaker(d.MakerCertificates[0], signature, content, s.challenge); err != nil {
		return nil, because(ErrTrust, err)
	}
	inner, err := readTLV(content)
	if err != nil {
		return nil, because(ErrStrange, err)
	}
	request, ok1 := inner.get(1).bytes(1, 900)
	echo, ok2 := inner.get(2).bytes(32, 32)
	if !ok1 || !ok2 || !bytes.Equal(echo, nonce) {
		return nil, because(ErrTrust, errors.New("answer belongs to another question"))
	}
	public, err := keyOfRequest(request)
	if err != nil {
		return nil, because(ErrStrange, err)
	}
	return public, nil
}

// signedByMaker checks that the device has the key of the certificate it
// showed. This does not check the maker: nobody has compared the certificate
// with a list of true makers. The key is taken out where it stands, since it has
// the same form in all these certificates. Go's strict reader could refuse one
// for a small fault that a maker has long built into its devices, and nothing
// would be safer for it.
func signedByMaker(certificate, signature []byte, parts ...[]byte) error {
	_, key, found := bytes.Cut(certificate, append(bytes.Clone(derP256), 0x03, 66, 0))
	if !found || len(key) < 65 {
		return errors.New("certificate of the maker has another kind of key")
	}
	if !signedBy(key[:65], signature, parts...) {
		return errors.New("signature with the key of the maker does not fit")
	}
	return nil
}

// keyOfRequest takes the new key out of a request for a certificate (PKCS #10)
// and checks that the device has the private half. Go's own reader refuses a
// request without the field for attributes, but nothing here needs that field.
func keyOfRequest(b []byte) ([]byte, error) {
	var r struct {
		Signed struct {
			Raw        asn1.RawContent
			Version    int
			Name       asn1.RawValue
			Key        asn1.RawValue
			Attributes asn1.RawValue `asn1:"optional,tag:0"`
		}
		Method    asn1.RawValue
		Signature asn1.BitString
	}
	if rest, err := asn1.Unmarshal(b, &r); err != nil || len(rest) != 0 {
		return nil, fmt.Errorf("request for a certificate, %d bytes too many: %w", len(rest), cmp.Or(err, errMessage))
	}
	field := r.Signed.Key.FullBytes
	public := field[max(0, len(field)-65):]
	if !bytes.Equal(field, der(0x30, derP256, der(0x03, []byte{0}, public))) {
		return nil, errors.New("request has another kind of key")
	}
	key, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), public)
	if err != nil {
		return nil, err
	}
	// There is only one way to sign with this key, so its name needs no look.
	if !ecdsa.VerifyASN1(key, hashOf(r.Signed.Raw), r.Signature.Bytes) {
		return nil, errors.New("signature of the request does not fit")
	}
	return bytes.Clone(public), nil
}

// addNode gives the device our root and its own certificate.
func (s *session) addNode(ctx context.Context, m *membership, cert []byte) error {
	if _, err := s.invoke(ctx, 0, clusterCredential, cmdAddRoot, func(w *tlvWriter) {
		w.bytes(0, m.RootCert)
	}); err != nil {
		return err
	}
	return credential(s.invoke(ctx, 0, clusterCredential, cmdAddNode, func(w *tlvWriter) {
		w.bytes(0, cert)
		w.bytes(2, m.GroupKey)
		w.uint(3, m.Node) // who may give orders: only this controller
		w.uint(4, vendorTest)
	}))
}

type credentialError uint64

func (c credentialError) Error() string { return fmt.Sprintf("credential status %d", uint64(c)) }

// credential reads the answer of the commands that change memberships.
func credential(e element, err error) error {
	if err != nil {
		return err
	}
	code, ok := e.get(0).uint(0xff)
	switch {
	case !ok:
		return because(ErrStrange, errMessage)
	case code == 0:
		return nil
	case code == 5:
		return because(ErrFull, credentialError(code))
	case code == 9:
		return because(ErrTwice, credentialError(code))
	}
	return because(ErrRefused, credentialError(code))
}

// Leave removes this controller from the device. Its other apps keep it.
// ErrForgotten means that the device knew nothing of this controller any more:
// there is nothing left to do. After every other error it may still be a member;
// if it is shared once more, Join takes it over.
func (c *Controller) Leave(ctx context.Context, d Device) error {
	err := c.with(ctx, d.Node, func(s *session) error { return s.remove(ctx) })
	if err == nil || errors.Is(err, ErrForgotten) {
		c.mu.Lock()
		l := c.lines[d.Node]
		delete(c.lines, d.Node)
		c.mu.Unlock()
		if l != nil {
			l.close()
		}
	}
	return err
}

// remove takes our fabric out of the device. Only a member can do that.
func (s *session) remove(ctx context.Context) error {
	values, err := s.read(ctx, path{0, clusterCredential, attrFabricIndex})
	if err != nil {
		return err
	}
	index, ok := find(values, 0, clusterCredential, attrFabricIndex).uint(254)
	if !ok || index == 0 {
		return because(ErrStrange, errMessage)
	}
	return credential(s.invoke(ctx, 0, clusterCredential, cmdRemoveFabric, func(w *tlvWriter) { w.uint(0, index) }))
}
