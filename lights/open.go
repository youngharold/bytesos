// SPDX-License-Identifier: GPL-2.0-only
package lights

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// WLED and Tasmota are open source, and run on lamps and plugs of many makers

type wledIs struct {
	State struct {
		On  bool    `json:"on"`
		Bri float64 `json:"bri"`
	} `json:"state"`
	Info struct {
		Name  string `json:"name"`
		Brand string `json:"brand"`
		Ver   string `json:"ver"`
		Mac   string `json:"mac"`
	} `json:"info"`
}

func wledLamps(ctx context.Context, p Place) ([]Lamp, error) {
	var is wledIs
	if err := get(ctx, base(nil), ask{address: p.Address, path: "/json/si"}, &is); silent(err) {
		return nil, err
	} else if err != nil || wledID(is) != p.ID {
		return nil, ErrOther
	}
	return []Lamp{{ID: "all", Name: is.Info.Name, On: is.State.On, Dims: true, Level: percent(is.State.Bri, 255)}}, nil
}

func wledID(is wledIs) string { return "wled " + strings.ToLower(readable(is.Info.Mac)) }

func wledSet(ctx context.Context, p Place, id string, on bool, level int) error {
	if id != "all" {
		return ErrUnknown
	}
	is := map[string]any{"on": on}
	if level > 0 {
		is["bri"] = min(max(level*255/100, 1), 255)
	}
	return get(ctx, base(nil), ask{method: http.MethodPost, address: p.Address, path: "/json/state", body: is}, nil)
}

type tasmotaIs struct {
	Status struct {
		Device string          `json:"DeviceName"`
		Names  json.RawMessage `json:"FriendlyName"` // a list, and with an old one only a name
	} `json:"Status"`
	Net struct {
		Mac string `json:"Mac"`
	} `json:"StatusNET"`
	Now      map[string]json.RawMessage `json:"StatusSTS"`
	Shutters map[string]struct {
		Up   int `json:"Relay1"`
		Down int `json:"Relay2"`
	} `json:"StatusSHT"` // the two relays that move a roller shutter
}

func (is tasmotaIs) id() string {
	if m := readable(is.Net.Mac); m != "" {
		return "tasmota " + strings.ToLower(strings.ReplaceAll(m, ":", ""))
	}
	return ""
}

func (is tasmotaIs) names() (all []string) {
	var one string
	if json.Unmarshal(is.Status.Names, &all) != nil && json.Unmarshal(is.Status.Names, &one) == nil {
		all = []string{one}
	}
	return
}

// tasmotaStatus asks without the password first. When another device without one has this address
// now, it says so, and the password is not sent to it.
func tasmotaStatus(ctx context.Context, p Place) (is tasmotaIs, err error) {
	open := p
	open.Password = ""
	if err = tasmotaAsk(ctx, open, "Status 0", &is); errors.Is(err, ErrPassword) && p.Password != "" {
		is = tasmotaIs{}
		err = tasmotaAsk(ctx, p, "Status 0", &is)
	} else if err != nil && !errors.Is(err, ErrPassword) && !silent(err) {
		err = ErrOther
	}
	if id := is.id(); err == nil && id != p.ID && (id != "" || p.ID != "tasmota "+p.Address) {
		err = ErrOther
	}
	return
}

func tasmotaLamps(ctx context.Context, p Place) ([]Lamp, error) {
	is, err := tasmotaStatus(ctx, p)
	if err != nil {
		return nil, err
	}
	names := is.names()
	shutter := map[int]bool{} // these must never be on together, so they are not offered as plugs
	for _, s := range is.Shutters {
		if s.Up == 0 || s.Down == 0 {
			return nil, nil
		}
		shutter[s.Up], shutter[s.Down] = true, true
	}
	var all []Lamp
	for i := range 33 { // POWER when there is one, or else POWER1 and so on
		word := "POWER"
		if i > 0 {
			word += strconv.Itoa(i)
		}
		var now string
		if json.Unmarshal(is.Now[word], &now) != nil || now != "ON" && now != "OFF" || shutter[max(i, 1)] {
			continue
		}
		l := Lamp{ID: word, On: now == "ON", Plug: true}
		if n := max(i, 1); n <= len(names) {
			l.Name = names[n-1]
		}
		all = append(all, l)
	}
	var level float64
	if len(all) == 1 && json.Unmarshal(is.Now["Dimmer"], &level) == nil { // with more of them it does not say whose level that is
		all[0].Dims, all[0].Level, all[0].Plug = true, percent(level, 100), false
	}
	return all, nil
}

func tasmotaSet(ctx context.Context, p Place, id string, on bool, level int) error {
	if n, ok := strings.CutPrefix(id, "POWER"); !ok || n != "" && !number(n) {
		return ErrUnknown
	}
	if level > 0 { // that turns it on as well, but not with SetOption20
		var is struct {
			Power string `json:"POWER"`
		}
		if err := tasmotaAsk(ctx, p, "Dimmer "+strconv.Itoa(level), &is); err != nil || is.Power != "OFF" {
			return err
		}
	}
	return tasmotaAsk(ctx, p, "Power"+strings.TrimPrefix(id, "POWER")+map[bool]string{true: " On", false: " Off"}[on], nil)
}

func tasmotaAsk(ctx context.Context, p Place, command string, v any) error {
	q := url.Values{"cmnd": {command}}
	if p.Password != "" {
		q.Set("user", "admin")
		q.Set("password", p.Password)
	}
	r, err := ask{address: p.Address, path: "/cm", query: q}.request(ctx)
	if err != nil {
		return err
	}
	res, b, err := send(base(nil), r)
	if err != nil {
		return err
	}
	var no struct {
		Warning string `json:"WARNING"`
		Command string `json:"Command"`
	}
	if json.Unmarshal(b, &no); no.Warning != "" { // others ask for a password too, but not like this
		if p.Password == "" {
			return ErrPassword
		}
		return ErrWrong
	}
	if slices.Contains([]string{"Unknown", "Error"}, no.Command) {
		return errors.New("it does not know this command")
	}
	return into(res.StatusCode, bytes.TrimSpace(b), v)
}
