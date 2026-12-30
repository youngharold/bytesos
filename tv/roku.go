// SPDX-License-Identifier: GPL-2.0-only
package tv

import (
	"context"
	"encoding/xml"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// A Roku asks nobody: whoever is in its network can press its keys, unless a setting on the TV says no.
// There is no key and no certificate, so before a press this looks whether it is still the same one.

type roku struct {
	s    *Set
	sure time.Time // it has said who it is
}

var rokuKeys = map[string]string{"up": "Up", "down": "Down", "left": "Left", "right": "Right", "ok": "Select", "back": "Back", "home": "Home",
	"louder": "VolumeUp", "quieter": "VolumeDown", "mute": "VolumeMute", "play": "Play"}

type rokuIs struct {
	Serial   string `xml:"serial-number"`
	Called   string `xml:"user-device-name"`
	Friendly string `xml:"friendly-device-name"`
	Model    string `xml:"model-name"`
	Power    string `xml:"power-mode"`
	WiFi     string `xml:"wifi-mac"`
	Cable    string `xml:"ethernet-mac"`
	Apps     string `xml:"ecp-setting-mode"` // what a newer one lets apps do
}

func (s Set) rokuAsk(ctx context.Context, method, path string, v any) error {
	code, b, err := web(ctx, method, s.at(8060), path, nil)
	switch {
	case err != nil:
		return err
	case code == http.StatusForbidden || code == http.StatusUnauthorized:
		return ErrSetting
	case code == http.StatusNotFound:
		return ErrCannot
	case code >= 500:
		return ErrBusy
	case code < 200 || code > 299:
		return ErrOdd
	case v != nil && xml.Unmarshal(b, v) != nil:
		return ErrOdd
	}
	return nil
}

func (s Set) rokuIs(ctx context.Context) (is rokuIs, err error) {
	if err = s.rokuAsk(ctx, http.MethodGet, "/query/device-info", &is); err == nil && readable(is.Serial) == "" {
		err = ErrUnknown
	}
	return
}

func whoRoku(ctx context.Context, address string) (Set, error) {
	s := Set{Kind: "roku", Address: address}
	is, err := s.rokuIs(ctx)
	if err != nil {
		return s, err
	}
	s.ID, s.Cards = "roku "+readable(is.Serial), cardsOf(is.Cable, is.WiFi)
	for _, n := range []string{is.Called, is.Friendly, is.Model, "Roku"} {
		if s.Name == "" {
			s.Name = readable(n)
		}
	}
	return s, nil
}

// pairRoku has nobody to ask, and sees whether the setting lets us
func pairRoku(ctx context.Context, s Set) (Set, error) {
	is, err := s.rokuIs(ctx)
	if err != nil {
		return s, err
	}
	if "roku "+readable(is.Serial) != s.ID {
		return s, ErrOther
	}
	if m := plainWords(is.Apps); m == "limited" || m == "disabled" {
		return s, ErrSetting
	}
	return s, nil
}

func (r *roku) look(ctx context.Context) (State, error) {
	is, err := r.s.rokuIs(ctx)
	if err != nil {
		return State{}, err
	}
	if "roku "+readable(is.Serial) != r.s.ID {
		return State{}, ErrOther
	}
	r.sure = time.Now()
	return State{Known: is.Power != "", On: is.Power == "PowerOn"}, nil
}

func (r *roku) tell(ctx context.Context, path string) error {
	if time.Since(r.sure) > 15*time.Second {
		if _, err := r.look(ctx); err != nil {
			return err
		}
	}
	return r.s.rokuAsk(ctx, http.MethodPost, path, nil)
}

func (r *roku) press(ctx context.Context, key string) error {
	return r.tell(ctx, "/keypress/"+rokuKeys[key])
}

func (r *roku) power(ctx context.Context, on bool) (told bool, err error) {
	err = r.tell(ctx, map[bool]string{true: "/keypress/PowerOn", false: "/keypress/PowerOff"}[on])
	return err == nil || errors.As(err, new(sent)), err
}

func (r *roku) choices(ctx context.Context) (all []Choice, err error) {
	var is struct {
		Apps []struct {
			ID   string `xml:"id,attr"`
			Type string `xml:"type,attr"`
			Name string `xml:",chardata"`
		} `xml:"app"`
	}
	err = r.s.rokuAsk(ctx, http.MethodGet, "/query/apps", &is)
	for _, a := range is.Apps {
		all = append(all, Choice{ID: a.ID, Name: a.Name, Input: a.Type == "tvin" || strings.HasPrefix(a.ID, "tvinput.")})
	}
	return
}

func (r *roku) choose(ctx context.Context, c Choice) error {
	return r.tell(ctx, "/launch/"+url.PathEscape(c.ID))
}

func (r *roku) rest() {}
