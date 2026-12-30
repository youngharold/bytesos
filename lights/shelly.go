// SPDX-License-Identifier: GPL-2.0-only
package lights

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Shelly devices from the second generation on have parts like "switch:0" and "light:1", and each
// kind of part has its own Set. What a roller shutter hangs on is a "cover", and we leave it alone.
var shellyParts = map[string]string{"switch": "Switch", "light": "Light", "rgb": "RGB", "rgbw": "RGBW", "cct": "CCT"}

func shellyLamps(ctx context.Context, p Place) ([]Lamp, error) {
	if err := p.Same(ctx); err != nil {
		return nil, err
	}
	var now, set map[string]json.RawMessage
	if err := shellyAsk(ctx, p, "/rpc/Shelly.GetStatus", nil, &now); err != nil {
		return nil, err
	}
	if err := shellyAsk(ctx, p, "/rpc/Shelly.GetConfig", nil, &set); err != nil {
		return nil, err
	}
	var names []string
	for name := range now {
		names = append(names, name)
	}
	slices.Sort(names)
	var all []Lamp
	for _, name := range names {
		kind, n, ok := strings.Cut(name, ":")
		if _, known := shellyParts[kind]; !known || !ok || !number(n) {
			continue
		}
		var is struct {
			Output     *bool    `json:"output"`
			Brightness *float64 `json:"brightness"`
		}
		var called struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(now[name], &is) != nil || is.Output == nil {
			continue
		}
		json.Unmarshal(set[name], &called) // without a name it has the one of its place
		l := Lamp{ID: name, Name: called.Name, On: *is.Output, Plug: kind == "switch"}
		if is.Brightness != nil {
			l.Dims, l.Level = true, percent(*is.Brightness, 100)
		}
		all = append(all, l)
	}
	return all, nil
}

func shellySet(ctx context.Context, p Place, id string, on bool, level int) error {
	kind, n, _ := strings.Cut(id, ":")
	call, known := shellyParts[kind]
	if !known || !number(n) || kind == "switch" && level > 0 {
		return ErrUnknown
	}
	q := url.Values{"id": {n}, "on": {strconv.FormatBool(on)}}
	if level > 0 {
		q.Set("brightness", strconv.Itoa(level))
	}
	return shellyAsk(ctx, p, "/rpc/"+call+".Set", q, nil)
}

func number(s string) bool {
	n, err := strconv.Atoi(s)
	return err == nil && n >= 0 && n < 100 && strconv.Itoa(n) == s
}

// shellyAsk answers the question for the password, when there is one (RFC 7616 with SHA-256)
func shellyAsk(ctx context.Context, p Place, path string, q url.Values, v any) error {
	c := base(nil)
	r, err := ask{address: p.Address, path: path, query: q}.request(ctx)
	if err != nil {
		return err
	}
	res, b, err := send(c, r)
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusUnauthorized {
		return into(res.StatusCode, b, v)
	}
	if p.Password == "" {
		return ErrPassword
	}
	said, err := digest(res.Header.Get("WWW-Authenticate"), "admin", p.Password, r.Method, r.URL.RequestURI())
	if err != nil {
		return err
	}
	if r, err = (ask{address: p.Address, path: path, query: q, header: map[string]string{"Authorization": said}}).request(ctx); err != nil {
		return err
	}
	if res, b, err = send(c, r); err != nil {
		return err
	}
	if res.StatusCode == http.StatusUnauthorized {
		return ErrWrong
	}
	return into(res.StatusCode, b, v)
}

func digest(asks, user, password, method, uri string) (string, error) {
	var b [12]byte
	rand.Read(b[:])
	return digestWith(asks, user, password, method, uri, hex.EncodeToString(b[:]))
}

func digestWith(asks, user, password, method, uri, ours string) (string, error) {
	kind, rest, _ := strings.Cut(strings.TrimSpace(asks), " ")
	got := pairs(rest)
	if !strings.EqualFold(kind, "digest") || !strings.EqualFold(got["algorithm"], "SHA-256") || got["nonce"] == "" ||
		!slices.ContainsFunc(strings.Split(got["qop"], ","), func(s string) bool { return strings.TrimSpace(s) == "auth" }) {
		return "", fmt.Errorf("it asks for its password in a way that I do not know")
	}
	h := func(s ...string) string {
		sum := sha256.Sum256([]byte(strings.Join(s, ":")))
		return hex.EncodeToString(sum[:])
	}
	const count = "00000001"
	is := h(h(user, got["realm"], password), got["nonce"], count, ours, "auth", h(method, uri))
	out := fmt.Sprintf(`Digest username=%s, realm=%s, nonce=%s, uri=%s, algorithm=SHA-256, qop=auth, nc=%s, cnonce=%s, response=%s`,
		quoted(user), quoted(got["realm"]), quoted(got["nonce"]), quoted(uri), count, quoted(ours), quoted(is))
	if o := got["opaque"]; o != "" {
		out += ", opaque=" + quoted(o)
	}
	return out, nil
}

func quoted(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// pairs reads what stands behind "Digest": name = value or name = "value", with commas in between
func pairs(s string) map[string]string {
	all := map[string]string{}
	for len(all) < 20 {
		name, rest, ok := strings.Cut(s, "=")
		if !ok {
			break
		}
		name, s = strings.ToLower(strings.Trim(name, " ,\t")), strings.TrimLeft(rest, " \t")
		var v strings.Builder
		if strings.HasPrefix(s, `"`) {
			i := 1
			for ; i < len(s) && s[i] != '"'; i++ {
				if s[i] == '\\' && i+1 < len(s) {
					i++
				}
				v.WriteByte(s[i])
			}
			s = s[min(i+1, len(s)):]
		} else {
			i := strings.IndexByte(s, ',')
			if i < 0 {
				i = len(s)
			}
			v.WriteString(strings.TrimSpace(s[:i]))
			s = s[i:]
		}
		all[name] = v.String()
	}
	return all
}

// The first generation has relays and lights in lists

type shelly1Is struct {
	Name   string `json:"name"`
	Mode   string `json:"mode"`
	Device struct {
		Type string `json:"type"`
	} `json:"device"`
	Relays []struct {
		Name string `json:"name"`
		On   bool   `json:"ison"`
	} `json:"relays"`
	Lights []struct {
		Name       string   `json:"name"`
		Mode       string   `json:"mode"`
		On         bool     `json:"ison"`
		Brightness *float64 `json:"brightness"`
		Gain       *float64 `json:"gain"`
	} `json:"lights"`
}

func shelly1Lamps(ctx context.Context, p Place) ([]Lamp, error) {
	if err := p.Same(ctx); err != nil { // before it gets the password
		return nil, err
	}
	var is, now shelly1Is
	if err := shelly1Ask(ctx, p, "/settings", nil, &is); err != nil {
		return nil, err
	}
	if len(is.Lights) > 0 { // some dimmers say only there how bright they are
		if err := shelly1Ask(ctx, p, "/status", nil, &now); err != nil {
			return nil, err
		}
	}
	var all []Lamp
	if is.Mode != "roller" { // then its two relays move a shutter, and must never be on together
		for i, r := range is.Relays {
			all = append(all, Lamp{ID: fmt.Sprintf("relay:%d", i), Name: r.Name, On: r.On, Plug: true})
		}
	}
	for i, r := range is.Lights {
		if i < len(now.Lights) {
			n := now.Lights[i]
			r.On, r.Mode = n.On, cmp.Or(r.Mode, n.Mode)
			if n.Brightness != nil {
				r.Brightness = n.Brightness
			}
			if n.Gain != nil {
				r.Gain = n.Gain
			}
		}
		mode := r.Mode
		if mode == "" {
			mode = is.Mode
		}
		l, level, word := Lamp{Name: r.Name, On: r.On}, r.Brightness, "light"
		if mode == "color" {
			level = r.Gain
		}
		if mode == "color" || mode == "white" && is.Device.Type == "SHRGBW2" {
			word = mode
		}
		if l.ID = fmt.Sprintf("%s:%d", word, i); level != nil {
			l.Dims, l.Level = true, percent(*level, 100)
		}
		all = append(all, l)
	}
	return all, nil
}

func shelly1Set(ctx context.Context, p Place, id string, on bool, level int) error {
	word, n, _ := strings.Cut(id, ":")
	if !number(n) || !slices.Contains([]string{"relay", "light", "color", "white"}, word) || word == "relay" && level > 0 {
		return ErrUnknown
	}
	q := url.Values{"turn": {map[bool]string{true: "on", false: "off"}[on]}}
	if level > 0 && word == "color" {
		q.Set("gain", strconv.Itoa(level))
	} else if level > 0 {
		q.Set("brightness", strconv.Itoa(level))
	}
	return shelly1Ask(ctx, p, "/"+word+"/"+n, q, nil)
}

func shelly1Ask(ctx context.Context, p Place, path string, q url.Values, v any) error {
	r, err := ask{address: p.Address, path: path, query: q}.request(ctx)
	if err != nil {
		return err
	}
	if p.Password != "" {
		user, password, ok := strings.Cut(p.Password, ":") // here the owner chooses the name, too
		if !ok {
			user, password = "admin", p.Password
		}
		r.SetBasicAuth(user, password)
	}
	res, b, err := send(base(nil), r)
	switch {
	case err != nil:
		return err
	case res.StatusCode == http.StatusUnauthorized && p.Password == "":
		return ErrPassword
	case res.StatusCode == http.StatusUnauthorized:
		return ErrWrong
	}
	return into(res.StatusCode, b, v)
}
