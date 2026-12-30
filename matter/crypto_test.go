// SPDX-License-Identifier: GPL-2.0-only

package matter

import (
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"
)

func unhex(t testing.TB, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(strings.NewReplacer(" ", "", "\n", "", "\t", "").Replace(s))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func same(t testing.TB, what string, got []byte, want string) {
	t.Helper()
	if hex.EncodeToString(got) != strings.ToLower(want) {
		t.Fatalf("%s:\n got %x\nwant %s", what, got, want)
	}
}

func number(t testing.TB, s string) *big.Int { return new(big.Int).SetBytes(unhex(t, s)) }

func TestCCM(t *testing.T) {
	// RFC 3610, packet vectors 1 and 2: 8 open bytes, a tag of 8.
	for i, sealed := range []string{
		"588C979A61C663D2F066D0C2C0F989806D5F6B61DAC38417E8D12CFDF926E0",
		"72C91A36E135F8CF291CA894085C87E3CC15C439C9E43A3BA091D56E10400916",
	} {
		text := make([]byte, 31+i)
		for n := range text {
			text[n] = byte(n)
		}
		c, err := newCCM(unhex(t, "C0C1C2C3C4C5C6C7C8C9CACBCCCDCECF"), 13, 8)
		if err != nil {
			t.Fatal(err)
		}
		nonce := unhex(t, []string{"00000003020100A0A1A2A3A4A5", "00000004030201A0A1A2A3A4A5"}[i])
		same(t, "RFC 3610", c.Seal(nil, nonce, text[8:], text[:8]), sealed)
	}
	for i, v := range ccmMatter {
		c, err := newCCM(unhex(t, v.key), nonceSize, tagSize)
		if err != nil {
			t.Fatal(err)
		}
		nonce, aad := unhex(t, v.nonce), unhex(t, v.aad)
		sealed := c.Seal(nil, nonce, unhex(t, v.plain), aad)
		same(t, fmt.Sprint("vector ", i), sealed, v.sealed+v.tag)
		text, err := c.Open(nil, nonce, sealed, aad)
		if err != nil {
			t.Fatal(err)
		}
		same(t, "opened", text, v.plain)
		for at := range sealed {
			sealed[at] ^= 1
			if _, err := c.Open(nil, nonce, sealed, aad); err == nil {
				t.Fatal("changed message was accepted")
			}
			sealed[at] ^= 1
		}
	}
	if _, err := newCCM(make([]byte, 5), 13, 16); err == nil {
		t.Fatal("short key accepted")
	}
}

// RFC 9383, appendix C, SPAKE2+-P256-SHA256-HKDF-SHA256-HMAC-SHA256.
func TestSpakeRFC(t *testing.T) {
	w0 := number(t, "bb8e1bbcf3c48f62c08db243652ae55d3e5586053fca77102994f23ad95491b3")
	w1 := number(t, "7e945f34d78785b8a3ef44d0df5a1a97d6b3b460409a345ca7830387a74b1dba")
	x := number(t, "d1232c8e8693d02368976c174e2088851b8365d0d79a9eee709c6a05a2fad539")
	shareP := "04ef3bd051bf78a2234ec0df197f7828060fe9856503579bb1733009042c15c0c1de127727f418b5966afadfdd95a6e4591d171056b333dab97a79c7193e341727"
	shareV := "04c0f65da0d11927bdf5d560c69e1d7d939a05b0e88291887d679fcadea75810fb5cc1ca7494db39e82ff2f50665255d76173e09986ab46742c798a9a68437b048"
	same(t, "L", baseTimes(w1).bytes(), "04eb7c9db3d9a9eb1f8adab81b5794c1f13ae3e225efbe91ea487425854c7fc00f00bfedcbd09b2400142d40a14f2064ef31dfaa903b91d1faea7093d835966efd")
	same(t, "shareP", spakeShare(x, w0).bytes(), shareP)
	answer, err := readPoint(unhex(t, shareV))
	if err != nil {
		t.Fatal(err)
	}
	z, v, err := spakeProver(x, w0, w1, answer)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "Z", z.bytes(), "04bbfce7dd7f277819c8da21544afb7964705569bdf12fb92aa388059408d50091a0c5f1d3127f56813b5337f9e4e67e2ca633117a4fbd559946ab474356c41839")
	same(t, "V", v.bytes(), "0458bf27c6bca011c9ce1930e8984a797a3419797b936629a5a937cf2f11c8b9514b82b993da8a46e664f23db7c01edc87faa530db01c2ee405230b18997f16b68")
	hash := spakeHash([]byte("SPAKE2+-P256-SHA256-HKDF-SHA256-HMAC-SHA256 Test Vectors"), "client", "server", spakeShare(x, w0), answer, z, v, w0)
	same(t, "K_main", hash, "4c59e1ccf2cfb961aa31bd9434478a1089b56cd11542f53d3576fb6c2a438a29")
	keys, err := derive(hash, nil, "ConfirmationKeys", 64)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "HMAC(K_confirmP, shareV)", proof(keys[:32], unhex(t, shareV)), "926cc713504b9b4d76c9162ded04b5493e89109f6d89462cd33adc46fda27527")
	same(t, "HMAC(K_confirmV, shareP)", proof(keys[32:], unhex(t, shareP)), "9747bcc4f8fe9f63defee53ac9b07876d907d55047e6ff2def2e7529089d3e68")
	bad := unhex(t, shareV)
	bad[64] ^= 1
	if _, err := readPoint(bad); err == nil {
		t.Fatal("point beside the curve accepted")
	}
	own := spakeN.times(w0)
	if _, _, err := spakeProver(x, w0, w1, own); err == nil {
		t.Fatal("empty answer accepted")
	}
}

// The early draft that Matter uses: draft-bar-cfrg-spake2plus-01, as quoted in
// Spake2pTest.ts of matter.js.
func TestSpakeDraft(t *testing.T) {
	w0 := number(t, "e6887cf9bdfb7579c69bf47928a84514b5e355ac034863f7ffaf4390e67d798c")
	w1 := number(t, "24b5ae4abda868ec9336ffc3b78ee31c5755bef1759227ef5372ca139b94e512")
	x := number(t, "5b478619804f4938d361fbba3a20648725222f0a54cc4c876139efe7d9a21786")
	share := spakeShare(x, w0)
	same(t, "X", share.bytes(), "04a6db23d001723fb01fcfc9d08746c3c2a0a3feff8635d29cad2853e7358623425cf39712e928054561ba71e2dc11f300f1760e71eb177021a8f85e78689071cd")
	answer, err := readPoint(unhex(t, "04390d29bf185c3abf99f150ae7c13388c82b6be0c07b1b8d90d26853e84374bbdc82becdb978ca3792f472424106a2578012752c11938fcf60a41df75ff7cf947"))
	if err != nil {
		t.Fatal(err)
	}
	z, v, err := spakeProver(x, w0, w1, answer)
	if err != nil {
		t.Fatal(err)
	}
	hash := spakeHash([]byte("SPAKE2+-P256-SHA256-HKDF draft-01"), "", "", share, answer, z, v, w0)
	shared, prover, verifier, err := spakeKeys(hash, share, answer)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "Ke", shared, "ea3276d68334576097e04b19ee5a3a8b")
	same(t, "proof of the prover", prover, "71d9412779b6c45a2c615c9df3f1fd93dc0aaf63104da8ece4aa1b5a3a415fea")
	same(t, "proof of the verifier", verifier, "095dc0400355cc233fde7437811815b3c1524aae80fd4e6810cf531cf11d20e3")
}

// Values of PasePairingTest.ts of matter.js: passcode 20202021, 1000 rounds.
func TestPasscodeNumbers(t *testing.T) {
	for _, v := range [][3]string{
		{"03959ebc20b8fcbda262d97f9a7a9e76e32d7a1b9c5166b6a3721e88acad8808",
			"00177867f1e564cc4d9f347edfc28263ee5a50f1e21177cfb9a7dc2504437ccb",
			"04cf26d253cae2dd44c6954d443c7badc1e8811b8484eaae2d7bf43ec2f7e3173527877ea4a554513063036f55d2871e87e294dfdc18cd39edd6519fb4dfcde976"},
		{"2bb41e9d75f30c2e6b2f059410c56965717cc2bf14ed6c73a169435326a89652",
			"501f85a83d1da77983ff6f0c1f742d6d98f6d0ab0ba740a38032200099c8981f",
			"0463e7f225296bcd9b100e605d636a3d2c84524665cbd9b8b75e737d04bca1241486b37bdba74284de76f2db9df271d2c5bda21b8e26bc0943dcbf0542665c3aa8"},
	} {
		w0, w1, err := passcodeNumbers(20202021, unhex(t, v[0]), 1000)
		if err != nil {
			t.Fatal(err)
		}
		same(t, "w0", w0.FillBytes(make([]byte, 32)), v[1])
		same(t, "L", baseTimes(w1).bytes(), v[2])
	}
}

// Context hash of a real pairing, from Spake2pTest.ts of matter.js.
func TestPaseContext(t *testing.T) {
	got := hashOf([]byte(paseContext),
		unhex(t, "15300120b2901e92036f7bca007a3a1bf24bd71f18772105e83479c92b7a8af35e8182742502498d240300280435052501881325022c011818"),
		unhex(t, "15300120b2901e92036f7bca007a3a1bf24bd71f18772105e83479c92b7a8af35e81827430022008070f685f2077779b824adf91e4bab6253b9d1a3c0f6615c6d447780f0feef325039c8d35042501e803300220163f8501fbbc0e6a8f69a9b999d038ca388ecffccc18fe259c4253f26e494dda1835052501881325022c011818"))
	same(t, "context", got, "c49718b0275b6f81fd6a081f6c34c5833382b75b3bd997895d13a51c71a02855")
}

func TestDerivedKeys(t *testing.T) {
	// TestSessionKeystore.cpp of connectedhomeip.
	k, err := derive([]byte("secret"), []byte("salt123"), "info123", 48)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "session keys", k, "a134e284e8628486f4d620a711f3cb50"+"8a84a74c1550cf1dc57e5f8a099dcf37"+"739184dd1465856473706661f5116be5")

	// The example of the standard for discovery and CASE, as quoted in
	// TestChipCryptoPAL.cpp and TestCASESession.cpp of connectedhomeip.
	root := unhex(t, "044a9f42b1ca4840d37292bbc7f6a7e11e22200c976fc900dbc98a7a383a641cb8254a2e56d4e295a847943b4e3897c4a773e930277b4d9fbede8a052686bfacfa")
	const fabric, node = 0x2906C908D115D362, 0xCD5544AA7B13EF14
	compact, err := compactID(root, fabric)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "compressed fabric id", compact, "87e1b004e235a130")
	key, err := groupKey(unhex(t, "235bf7e62823d358dca4ba50b1535f4b"), compact)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "group key", key, "a6f5306baf6d050af23ba4bd6b9dd960")
	got := destination(unhex(t, "9bc61cd9c62a2df6d64dfcaa9dc472d4"),
		unhex(t, "7e171231568dfa17206b3accf8faec2f4d21b580113196f47c7c4deb810a73dc"), root, fabric, node)
	same(t, "destination id", got, "dc35dd5fc9134cc5544538c9c3fc4297c1ec3370c839136a80e10796451d4c53")
}

func findCert(list []publishedCertificate, name string) publishedCertificate {
	for _, c := range list {
		if c.name == name {
			return c
		}
	}
	return publishedCertificate{}
}

// Both forms of every published certificate, byte for byte, and its signature.
func TestCertificates(t *testing.T) {
	for _, list := range [][]publishedCertificate{certificates, publishedChains} {
		for _, v := range list {
			c, err := parseCert(unhex(t, v.tlv))
			if err != nil {
				t.Errorf("%s: %v", v.name, err)
				continue
			}
			same(t, v.name+" TLV", c.tlv(), v.tlv)
			if v.public != "" {
				same(t, v.name+" DER", c.x509(), v.der)
				same(t, v.name+" key", c.public, v.public)
			} else if v.der != "" {
				same(t, v.name+" signed part", c.signed(), v.der)
			}
			issuer, err := parseCert(unhex(t, findCert(list, v.issuer).tlv))
			if err != nil {
				t.Errorf("%s: issuer: %v", v.name, err)
				continue
			}
			if !signedBy(issuer.public, c.signature, c.signed()) {
				t.Errorf("%s: signature does not fit", v.name)
			}
			if !issuer.isIssuerOf(c) {
				t.Errorf("%s: %s is not seen as its issuer", v.name, v.issuer)
			}
		}
	}
}

func TestPublishedChain(t *testing.T) {
	get := func(name string) []byte { return unhex(t, findCert(certificates, name).tlv) }
	root, err := parseCert(get("Root01"))
	if err != nil {
		t.Fatal(err)
	}
	node, err := parseCert(get("Node01_01"))
	if err != nil {
		t.Fatal(err)
	}
	fabric, _ := one(node.subject, nameFabric)
	id, _ := one(node.subject, nameNode)
	if _, err := checkChain(root, get("ICA01"), get("Node01_01"), fabric, id); err != nil {
		t.Fatal(err)
	}
	for what, f := range map[string]func() (*certificate, error){
		"other node":     func() (*certificate, error) { return checkChain(root, get("ICA01"), get("Node01_01"), fabric, id+1) },
		"other fabric":   func() (*certificate, error) { return checkChain(root, get("ICA01"), get("Node01_01"), fabric+1, id) },
		"missing middle": func() (*certificate, error) { return checkChain(root, nil, get("Node01_01"), fabric, id) },
		"other middle":   func() (*certificate, error) { return checkChain(root, get("ICA02"), get("Node01_01"), fabric, id) },
		"root as node":   func() (*certificate, error) { return checkChain(root, nil, get("Root01"), fabric, id) },
	} {
		if _, err := f(); err == nil {
			t.Error(what, "was accepted")
		}
	}
}

func TestFabric(t *testing.T) {
	f, err := NewFabric()
	if err != nil {
		t.Fatal(err)
	}
	stored, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	var again Fabric
	if err := json.Unmarshal(stored, &again); err != nil {
		t.Fatal(err)
	}
	m, err := again.open()
	if err != nil {
		t.Fatal(err)
	}
	// Go's own X.509 reader must agree with what we made.
	root, err := x509.ParseCertificate(m.root.x509())
	if err != nil {
		t.Fatal(err)
	}
	c, err := parseCert(f.NodeCert)
	if err != nil {
		t.Fatal(err)
	}
	node, err := x509.ParseCertificate(c.x509())
	if err != nil {
		t.Fatal(err)
	}
	if err := node.CheckSignatureFrom(root); err != nil {
		t.Fatal(err)
	}
	for _, shown := range []string{fmt.Sprint(f), fmt.Sprintf("%+v %#v %x %s", *f, *f, *f, f), fmt.Sprintf("%+v %x", m, *m)} {
		if strings.Contains(shown, hex.EncodeToString(f.RootKey)) || strings.ContainsAny(shown, "[{") {
			t.Fatal("keys can be printed:", shown)
		}
	}
	if from := node.NotBefore.Format(time.DateOnly); from != "2021-01-01" || node.NotAfter.Year() != 9999 {
		t.Error("dates:", node.NotBefore, node.NotAfter)
	}
	again.NodeKey = f.RootKey
	if _, err := again.open(); err == nil {
		t.Fatal("wrong key accepted")
	}
}
