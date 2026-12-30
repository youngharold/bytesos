// SPDX-License-Identifier: GPL-2.0-only
package lights

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
)

// Services are the names under which lamps and bridges tell the network that they are there
var Services = []string{"_hue._tcp", "_shelly._tcp", "_wled._tcp", "_http._tcp"}

// Seen is an answer to that question: the service, its name, and where it is
type Seen struct{ Service, Name, Address string }

const mostFound = 60

// Which asks each of them who it is, and returns those that this package can switch. With
// _http._tcp come printers and much more, so of these only the ones that call themselves
// like a lamp are asked at all.
func Which(ctx context.Context, all []Seen) (out []Place) {
	var mu sync.Mutex
	var wait sync.WaitGroup
	some := make(chan bool, 8)
	asked := map[string]bool{}
	for _, s := range all {
		n := strings.ToLower(s.Name)
		if s.Service == "_http._tcp" && !strings.HasPrefix(n, "shelly") && !strings.HasPrefix(n, "tasmota") {
			continue
		}
		if asked[s.Address] || len(asked) >= mostFound || !Good(s.Address) {
			continue
		}
		asked[s.Address] = true
		wait.Add(1)
		go func() {
			defer wait.Done()
			some <- true
			defer func() { <-some }()
			var p Place
			var err error
			if s.Service == "_hue._tcp" {
				p, err = whoHue(ctx, s.Address)
			} else {
				p, err = Who(ctx, s.Address, "")
			}
			if err != nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			if !slices.ContainsFunc(out, func(o Place) bool { return o.ID == p.ID }) {
				out = append(out, p)
			}
		}()
	}
	wait.Wait()
	slices.SortFunc(out, func(a, b Place) int {
		return strings.Compare(strings.ToLower(a.Name)+a.ID, strings.ToLower(b.Name)+b.ID)
	})
	return
}

// Who finds out what is at this address. One with a password mostly says that much without it, so
// all are asked without it, and only a Tasmota gets it then: it says nothing about itself before.
func Who(ctx context.Context, address, password string) (Place, error) {
	if !Good(address) {
		return Place{}, errors.New("this address is not inside the house")
	}
	type found struct {
		p   Place
		err error
	}
	asks := []func(context.Context, string) (Place, error){whoShelly, whoWled, whoTasmota, whoHue}
	comes := make(chan found, len(asks))
	whole := ctx
	ctx, end := context.WithCancel(ctx)
	defer end()
	for _, a := range asks {
		go func() {
			p, err := a(ctx, address)
			comes <- found{p, err}
		}()
	}
	why := ErrAway
	for range asks {
		f := <-comes
		if f.err == nil {
			if f.p.Password = password; f.p.Kind == "tasmota" && password != "" {
				var err error
				if f.p, err = tasmotaWith(whole, f.p); err != nil {
					return Place{}, err
				}
			}
			if f.p.Name == "" {
				f.p.Name = map[string]string{"hue": "Hue bridge", "shelly": "Shelly", "shelly1": "Shelly", "wled": "WLED", "tasmota": "Tasmota"}[f.p.Kind]
			}
			return f.p, nil
		}
		if !errors.Is(f.err, ErrAway) {
			why = ErrUnknown
		}
	}
	return Place{}, why
}

func whoShelly(ctx context.Context, address string) (Place, error) {
	var is struct {
		ID, Name, Mac, Type, Model string
		Gen                        int
	}
	if err := get(ctx, base(nil), ask{address: address, path: "/shelly"}, &is); err != nil {
		return Place{}, err
	}
	p := Place{Name: readable(is.Name), ID: "shelly " + strings.ToLower(readable(is.Mac)), Address: address}
	switch {
	case is.Mac == "":
		return p, ErrUnknown
	case is.Gen >= 2:
		p.Kind = "shelly"
	case is.Type != "":
		p.Kind = "shelly1"
	default:
		return p, ErrUnknown
	}
	if p.Name == "" {
		p.Name = readable(is.ID) // like shellyplus1-a8032abe54dc
	}
	return p, nil
}

func whoWled(ctx context.Context, address string) (Place, error) {
	var is wledIs
	if err := get(ctx, base(nil), ask{address: address, path: "/json/si"}, &is); err != nil {
		return Place{}, err
	}
	if is.Info.Mac == "" || is.Info.Ver == "" {
		return Place{}, ErrUnknown
	}
	return Place{Kind: "wled", ID: wledID(is), Name: readable(is.Info.Name), Address: address}, nil
}

func whoTasmota(ctx context.Context, address string) (Place, error) {
	return tasmotaWith(ctx, Place{Kind: "tasmota", ID: "tasmota " + address, Address: address})
}

func tasmotaWith(ctx context.Context, p Place) (Place, error) {
	var is tasmotaIs
	err := tasmotaAsk(ctx, p, "Status 0", &is)
	if errors.Is(err, ErrPassword) { // it is one, and says no more than that
		return p, nil
	}
	if err != nil {
		return Place{}, err
	}
	if is.Now == nil && is.Status.Names == nil {
		return Place{}, ErrUnknown
	}
	if id := is.id(); id != "" {
		p.ID = id
	}
	if p.Name = readable(is.Status.Device); p.Name == "" {
		if n := is.names(); len(n) > 0 {
			p.Name = readable(n[0])
		}
	}
	return p, nil
}
