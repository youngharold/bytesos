// SPDX-License-Identifier: GPL-2.0-only
package lights

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

// A Hue bridge knows its lamps. It gives a key to whoever asks while somebody has just pressed the
// button on it. Its certificate is signed by its maker and not by anybody that a computer knows, so
// we keep the print of the one that it has at that moment, and talk to no other one later.

func hueClient(print string, saw *string) *http.Client {
	return base(&tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12, VerifyConnection: func(s tls.ConnectionState) error {
		if len(s.PeerCertificates) == 0 {
			return ErrOther
		}
		is := printOf(s.PeerCertificates[0])
		if saw != nil {
			*saw = is
		}
		if print != "" && is != print {
			return ErrOther
		}
		return nil
	}})
}

func printOf(c *x509.Certificate) string {
	s := sha256.Sum256(c.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(s[:])
}

// Pair asks the bridge for a key. Until somebody has pressed its button the answer is ErrButton.
func Pair(ctx context.Context, p Place) (Place, error) {
	if p.Kind != "hue" {
		return p, ErrUnknown
	}
	var is []struct {
		Good struct {
			Key string `json:"username"`
		} `json:"success"`
		Bad struct {
			Type int `json:"type"`
		} `json:"error"`
	}
	var print string
	if err := get(ctx, hueClient(p.Print, &print), ask{method: http.MethodPost, scheme: "https", address: p.Address, path: "/api", body: map[string]any{"devicetype": "bytesos#device", "generateclientkey": true}}, &is); err != nil {
		return p, err
	}
	switch {
	case len(is) == 1 && is[0].Bad.Type == 101:
		return p, ErrButton
	case len(is) != 1 || !goodKey.MatchString(is[0].Good.Key):
		return p, errors.New("the bridge gives no key")
	}
	p.Key, p.Print = is[0].Good.Key, print
	return p, nil
}

var (
	goodKey = regexp.MustCompile(`^[A-Za-z0-9-]{10,100}$`)
	goodID  = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
)

type hueRef struct {
	ID   string `json:"rid"`
	Type string `json:"rtype"`
}

type hueThing struct {
	ID       string `json:"id"`
	Owner    hueRef `json:"owner"`
	Metadata struct {
		Name string `json:"name"`
		Kind string `json:"archetype"` // plug, or what the lamp looks like
	} `json:"metadata"`
	On *struct {
		On bool `json:"on"`
	} `json:"on"`
	Dimming *struct {
		Brightness float64 `json:"brightness"`
	} `json:"dimming"`
	Children []hueRef `json:"children"`
	Status   string   `json:"status"`
}

func hueAsk(ctx context.Context, p Place, method, what string, body any) ([]hueThing, error) {
	if p.Key == "" || p.Print == "" {
		return nil, ErrButton
	}
	r, err := ask{method: method, scheme: "https", address: p.Address, path: "/clip/v2/resource/" + what, body: body, header: map[string]string{"hue-application-key": p.Key}}.request(ctx)
	if err != nil {
		return nil, err
	}
	res, b, err := send(hueClient(p.Print, nil), r)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusUnauthorized {
		return nil, ErrKey
	}
	var is struct {
		Data   []hueThing `json:"data"`
		Errors []struct {
			Description string `json:"description"`
		} `json:"errors"`
	}
	err = into(res.StatusCode, b, &is)
	if err == nil && method != http.MethodGet && len(is.Errors) > 0 {
		err = errors.New("the bridge says: " + readable(is.Errors[0].Description))
	}
	return is.Data, err
}

func hueLamps(ctx context.Context, p Place) ([]Lamp, error) {
	lights, err := hueAsk(ctx, p, http.MethodGet, "light", nil)
	if err != nil {
		return nil, err
	}
	names, rooms, gone, many, plug := map[string]string{}, map[string]string{}, map[string]bool{}, map[string]int{}, map[string]bool{}
	devices, err := hueAsk(ctx, p, http.MethodGet, "device", nil)
	if err != nil {
		return nil, err
	}
	for _, d := range devices {
		names[d.ID], plug[d.ID] = d.Metadata.Name, d.Metadata.Kind == "plug"
	}
	all, err := hueAsk(ctx, p, http.MethodGet, "room", nil)
	if err != nil {
		return nil, err
	}
	for _, r := range all {
		for _, c := range r.Children {
			rooms[c.ID] = r.Metadata.Name
		}
	}
	reach, err := hueAsk(ctx, p, http.MethodGet, "zigbee_connectivity", nil)
	if err != nil {
		return nil, err
	}
	for _, z := range reach {
		gone[z.Owner.ID] = z.Status == "connectivity_issue" || z.Status == "disconnected"
	}
	twice := map[string]bool{}
	lights = slices.DeleteFunc(lights, func(l hueThing) bool {
		bad := l.On == nil || !goodID.MatchString(l.ID) || twice[l.ID]
		twice[l.ID] = true
		return bad
	})
	for _, l := range lights {
		many[l.Owner.ID]++
	}
	var out []Lamp
	// A bridge calls some plugs a lamp. Nearly every real lamp can be dimmed and no plug can, so
	// what cannot counts as a plug: a lamp that stays on is better than a freezer that goes off.
	for _, l := range lights {
		x := Lamp{ID: l.ID, Name: names[l.Owner.ID], Room: rooms[l.Owner.ID], On: l.On.On, Gone: gone[l.Owner.ID], Plug: l.Metadata.Kind == "plug" || plug[l.Owner.ID] || l.Dimming == nil}
		if x.Name == "" || many[l.Owner.ID] > 1 && l.Metadata.Name != "" { // a device with two of them
			x.Name = l.Metadata.Name
		}
		if l.Dimming != nil {
			x.Dims, x.Level = true, percent(l.Dimming.Brightness, 100)
		}
		out = append(out, x)
	}
	return sorted(out), nil
}

func hueSet(ctx context.Context, p Place, id string, on bool, level int) error {
	if !goodID.MatchString(id) {
		return ErrUnknown
	}
	is := map[string]any{"on": map[string]bool{"on": on}}
	if level > 0 {
		is["dimming"] = map[string]int{"brightness": level}
	}
	_, err := hueAsk(ctx, p, http.MethodPut, "light/"+id, is)
	return err
}

// whoHue asks a bridge who it is. That needs no key
func whoHue(ctx context.Context, address string) (Place, error) {
	var is struct {
		Name string `json:"name"`
		ID   string `json:"bridgeid"`
	}
	if err := get(ctx, hueClient("", nil), ask{scheme: "https", address: address, path: "/api/0/config"}, &is); err != nil {
		return Place{}, err
	}
	if is.ID == "" {
		return Place{}, ErrUnknown
	}
	return Place{Kind: "hue", ID: "hue " + strings.ToLower(readable(is.ID)), Name: readable(is.Name), Address: address}, nil
}
