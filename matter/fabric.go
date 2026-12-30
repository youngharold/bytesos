// SPDX-License-Identifier: GPL-2.0-only

package matter

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"fmt"
)

// Fabric is the household of this controller: whoever has these keys can switch
// everything that joined it. The caller stores it, for example as JSON, where
// nobody else can read it. It never changes after NewFabric.
type Fabric struct {
	ID       uint64 `json:"id,string"`
	Node     uint64 `json:"node,string"` // the number of this controller
	RootKey  []byte `json:"root_key"`
	RootCert []byte `json:"root_cert"`
	NodeKey  []byte `json:"node_key"`
	NodeCert []byte `json:"node_cert"`
	GroupKey []byte `json:"group_key"` // every member knows it; it hides who asks for whom
}

// Format keeps the keys out of logs, whatever verb somebody uses.
func (Fabric) Format(f fmt.State, _ rune) { fmt.Fprint(f, "matter keys, not shown") }

// certFrom is the start date in all our certificates, 1 January 2021. It is
// fixed because the clock of an old phone may be wrong. No device of this kind
// was built before, so none can think that it lies in the future.
const certFrom = 662774400

// NewFabric makes new keys. This is done once per household.
func NewFabric() (*Fabric, error) {
	root, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	node, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	f := &Fabric{ID: randomID(), Node: randomID(), GroupKey: randomBytes(keySize)}
	if f.RootKey, err = root.Bytes(); err != nil {
		return nil, err
	}
	if f.NodeKey, err = node.Bytes(); err != nil {
		return nil, err
	}
	public, err := root.PublicKey.Bytes()
	if err != nil {
		return nil, err
	}
	name := []nameItem{{tag: nameRoot, num: randomID()}}
	c := &certificate{issuer: name, subject: name, public: public, extensions: []extension{
		{tag: extBasic, ca: true, path: -1},
		{tag: extUsage, usage: usageCertSign | usageCRLSign},
		{tag: extSubjectKey, id: keyID(public)},
		{tag: extIssuerKey, id: keyID(public)},
	}}
	if err := c.issue(root); err != nil {
		return nil, err
	}
	f.RootCert = c.tlv()
	if public, err = node.PublicKey.Bytes(); err != nil {
		return nil, err
	}
	f.NodeCert, err = nodeCert(root, c, f.ID, f.Node, public)
	return f, err
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	rand.Read(b) // never fails: without chance Go stops the program
	return b
}

// randomID makes numbers for fabrics and nodes: not 0 and below the ranges that
// the standard keeps for itself.
func randomID() uint64 {
	for {
		if n := binary.LittleEndian.Uint64(randomBytes(8)) >> 1; n != 0 {
			return n
		}
	}
}

func keyID(public []byte) []byte {
	sum := sha1.Sum(public) // a name for the key, not a protection
	return sum[:]
}

// issue fills in what every new certificate needs and signs it.
func (c *certificate) issue(key *ecdsa.PrivateKey) error {
	c.serial = randomBytes(8)
	c.serial[0] = c.serial[0]&0x7f | 0x40 // positive and without zeros in front
	c.from = certFrom
	signature, err := sign(key, c.signed())
	c.signature = signature
	return err
}

func nodeCert(key *ecdsa.PrivateKey, root *certificate, fabric, node uint64, public []byte) ([]byte, error) {
	c := &certificate{
		issuer:  root.subject,
		subject: []nameItem{{tag: nameNode, num: node}, {tag: nameFabric, num: fabric}},
		public:  public,
		extensions: []extension{
			{tag: extBasic, path: -1},
			{tag: extUsage, usage: usageSign},
			{tag: extPurpose, purposes: []byte{purposeClient, purposeServer}},
			{tag: extSubjectKey, id: keyID(public)},
			{tag: extIssuerKey, id: root.extension(extSubjectKey).id},
		},
	}
	err := c.issue(key)
	return c.tlv(), err
}

// membership is a Fabric that was read and checked, ready for use.
type membership struct {
	Fabric
	root     *certificate
	rootKey  *ecdsa.PrivateKey
	key      *ecdsa.PrivateKey
	compact  []byte // compressed fabric id, part of the names in the network
	groupKey []byte // made from GroupKey and compact
}

func (membership) Format(f fmt.State, _ rune) { fmt.Fprint(f, "matter keys, not shown") }

func (f Fabric) open() (*membership, error) {
	m := &membership{Fabric: f}
	var err error
	if m.root, err = parseCert(f.RootCert); err != nil {
		return nil, because(ErrKeys, err)
	}
	if m.rootKey, err = privateKey(f.RootKey, m.root.public); err != nil {
		return nil, because(ErrKeys, err)
	}
	own, err := checkChain(m.root, nil, f.NodeCert, f.ID, f.Node)
	if err != nil {
		return nil, because(ErrKeys, err)
	}
	if m.key, err = privateKey(f.NodeKey, own.public); err != nil {
		return nil, because(ErrKeys, err)
	}
	if len(f.GroupKey) != keySize {
		return nil, because(ErrKeys, errors.New("group key has the wrong length"))
	}
	if m.compact, err = compactID(m.root.public, f.ID); err != nil {
		return nil, because(ErrKeys, err)
	}
	m.groupKey, err = groupKey(f.GroupKey, m.compact)
	return m, err
}

func privateKey(b, public []byte) (*ecdsa.PrivateKey, error) {
	key, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), b)
	if err != nil {
		return nil, err
	}
	own, err := key.PublicKey.Bytes()
	if err != nil || !bytes.Equal(own, public) {
		return nil, errors.New("key and certificate do not belong together")
	}
	return key, nil
}

// compactID is the compressed fabric id. The leading 4 of the public key, which
// only says how it is written, does not count.
func compactID(rootPublic []byte, fabric uint64) ([]byte, error) {
	return derive(rootPublic[1:], binary.BigEndian.AppendUint64(nil, fabric), "CompressedFabric", 8)
}

func groupKey(epochKey, compact []byte) ([]byte, error) {
	return derive(epochKey, compact, "GroupKey v1.0", keySize)
}

// destination names the wanted node so that only members of the fabric
// understand it.
func destination(groupKey, random, rootPublic []byte, fabric, node uint64) []byte {
	b := bytes.Join([][]byte{random, rootPublic}, nil)
	b = binary.LittleEndian.AppendUint64(b, fabric)
	b = binary.LittleEndian.AppendUint64(b, node)
	return proof(groupKey, b)
}
