// SPDX-License-Identifier: GPL-2.0-only
package tv

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// An LG with webOS takes requests over a web socket. It asks on its own screen whether this device may do
// that, and then gives a key. We show the short list of rights that LG's own open source library shows,
// and not the signed one of its test program, which newer TVs refuse.

type lg struct {
	s     *Set
	main  *sock
	keys  *sock // the arrows have a socket of their own
	count int
}

// lgKeys are requests, or keys on the other socket
var lgKeys = map[string]string{"up": "UP", "down": "DOWN", "left": "LEFT", "right": "RIGHT", "ok": "ENTER", "back": "BACK", "home": "HOME", "mute": "MUTE",
	"louder": "audio/volumeUp", "quieter": "audio/volumeDown", "play": "media.controls/play", "pause": "media.controls/pause"}

var lgRights = []string{"LAUNCH", "CONTROL_AUDIO", "CONTROL_INPUT_JOYSTICK", "CONTROL_INPUT_MEDIA_PLAYBACK", "CONTROL_INPUT_TV", "CONTROL_MOUSE_AND_KEYBOARD",
	"CONTROL_POWER", "READ_APP_STATUS", "READ_INPUT_DEVICE_LIST", "READ_INSTALLED_APPS", "READ_NETWORK_STATE", "READ_POWER_STATE", "READ_RUNNING_APPS"}

type lgSays struct {
	Type    string                     `json:"type"`
	ID      string                     `json:"id"`
	Error   string                     `json:"error"`
	Payload map[string]json.RawMessage `json:"payload"`
}

// lgHear waits for the answer to this one
func lgHear(ctx context.Context, m *sock, id string) (a lgSays, err error) {
	for range 100 {
		b, err := m.hear(ctx)
		if err != nil {
			return a, err
		}
		if a = (lgSays{}); json.Unmarshal(b, &a) == nil && a.ID == id {
			return a, nil
		}
	}
	return a, ErrOdd
}

// lgOpen opens one of its two sockets. Before there is a print it finds out which way this TV has
func lgOpen(ctx context.Context, s *Set, path string, saw *string) (*sock, error) {
	if !s.Plain {
		c, err := secure(ctx, s.at(3001), s.Print, nil, saw)
		if err == nil {
			return upgrade(ctx, c, path)
		}
		if s.Print != "" || saw == nil { // a TV that could encrypt is never asked without it
			return nil, err
		}
	}
	c, err := dial(ctx, s.at(3000))
	if err != nil {
		return nil, err
	}
	m, err := upgrade(ctx, c, path)
	if err == nil {
		s.Plain = true
	}
	return m, err
}

// lgHello is what it says about itself to everybody
func lgHello(ctx context.Context, m *sock) (id string, err error) {
	ctx, end := context.WithTimeout(ctx, patience)
	defer end()
	if err = m.say(map[string]any{"type": "hello", "id": "hello", "payload": map[string]any{}}); err != nil {
		return
	}
	a, err := lgHear(ctx, m, "hello")
	if err != nil {
		return
	}
	if id = readable(text(a.Payload, "deviceUUID")); a.Type != "hello" || id == "" {
		return "", ErrUnknown
	}
	return "lg " + id, nil
}

func whoLG(ctx context.Context, address string) (Set, error) {
	s, print := Set{Kind: "lg", Address: address}, ""
	m, err := lgOpen(ctx, &s, "/", &print)
	if err != nil {
		return s, err
	}
	defer m.close()
	if s.ID, err = lgHello(ctx, m); err != nil {
		return s, err
	}
	s.Name = "LG TV"
	short, end := context.WithTimeout(ctx, patience)
	defer end()
	if m.say(map[string]any{"type": "request", "id": "model", "uri": "ssap://system/getSystemInfo", "payload": map[string]any{}}) == nil {
		if a, err := lgHear(short, m, "model"); err == nil {
			if n := readable(text(a.Payload, "modelName")); n != "" {
				s.Name = readable("LG " + strings.TrimPrefix(n, "LG "))
			}
		}
	}
	return s, nil
}

var lgKey = regexp.MustCompile(`^[A-Za-z0-9._-]{8,200}$`)

// lgRegister says who we are. asks is for the first time, when the TV asks a person
func lgRegister(ctx context.Context, m *sock, key string, asks bool) (string, error) {
	p := map[string]any{"forcePairing": false, "pairingType": "PROMPT", "manifest": map[string]any{"manifestVersion": 1, "permissions": lgRights}}
	if key != "" {
		p["client-key"] = key
	}
	const id = "register_0"
	if err := m.say(map[string]any{"type": "register", "id": id, "payload": p}); err != nil {
		return "", err
	}
	for range 10 {
		a, err := lgHear(ctx, m, id)
		if err != nil {
			return "", err
		}
		switch a.Type {
		case "registered":
			if k := text(a.Payload, "client-key"); lgKey.MatchString(k) {
				return k, nil
			}
			if key == "" {
				return "", ErrOdd
			}
			return key, nil
		case "response":
			if !asks && strings.EqualFold(text(a.Payload, "pairingType"), "PROMPT") {
				return "", ErrKey
			}
		case "error":
			if asks {
				return "", ErrNo
			}
			return "", ErrBusy // while it starts it also refuses those that it knows
		}
	}
	return "", ErrOdd
}

func pairLG(ctx context.Context, s Set) (Set, error) {
	var print string
	s.Key, s.Print, s.Plain = "", "", false
	m, err := lgOpen(ctx, &s, "/", &print)
	if err != nil {
		return s, err
	}
	l := &lg{s: &s, main: m}
	defer l.rest()
	if id, err := lgHello(ctx, m); err != nil {
		return s, err
	} else if id != s.ID {
		return s, ErrOther
	}
	key, err := lgRegister(ctx, m, "", true)
	if ctx.Err() != nil {
		return s, ErrNo
	}
	if err != nil {
		return s, err
	}
	if s.Key = key; !s.Plain {
		s.Print = print
	}
	l.cards(ctx)
	return s, nil
}

func (l *lg) open(ctx context.Context) error {
	if l.main.alive() {
		return nil
	}
	l.rest()
	ctx, end := context.WithTimeout(ctx, 2*patience)
	defer end()
	m, err := lgOpen(ctx, l.s, "/", nil)
	if err != nil {
		return err
	}
	id, err := lgHello(ctx, m)
	if err == nil && id != l.s.ID { // before it gets the key
		err = ErrOther
	}
	if err == nil {
		l.s.Key, err = keyOr(l.s.Key)(lgRegister(ctx, m, l.s.Key, false))
	}
	if err != nil {
		m.close()
		return err
	}
	l.main = m
	return nil
}

// keyOr keeps the old key when there is no new one
func keyOr(old string) func(string, error) (string, error) {
	return func(key string, err error) (string, error) {
		if err != nil {
			return old, err
		}
		return key, nil
	}
}

func (l *lg) ask(ctx context.Context, uri string, payload map[string]any) (map[string]json.RawMessage, error) {
	if err := l.open(ctx); err != nil {
		return nil, err
	}
	ctx, end := context.WithTimeout(ctx, patience)
	defer end()
	l.count++
	id := "b" + strconv.Itoa(l.count)
	if payload == nil {
		payload = map[string]any{}
	}
	l.main.forget()
	if err := l.main.say(map[string]any{"type": "request", "id": id, "uri": "ssap://" + uri, "payload": payload}); err != nil {
		return nil, err
	}
	a, err := lgHear(ctx, l.main, id)
	if err != nil {
		l.rest() // it may have gone to sleep without a word
		return nil, err
	}
	var good bool
	json.Unmarshal(a.Payload["returnValue"], &good)
	if a.Type != "response" || !good {
		return nil, ErrCannot
	}
	return a.Payload, nil
}

// cards are the numbers of its network cards, for the call that wakes it
func (l *lg) cards(ctx context.Context) {
	a, err := l.ask(ctx, "com.webos.service.connectionmanager/getinfo", nil)
	if err != nil {
		return
	}
	card := func(name string) string {
		var is map[string]json.RawMessage
		json.Unmarshal(a[name], &is)
		return text(is, "macAddress")
	}
	if all := cardsOf(card("wiredInfo"), card("wifiInfo")); len(all) > 0 {
		l.s.Cards = all
	}
}

func (l *lg) look(ctx context.Context) (State, error) {
	a, err := l.ask(ctx, "com.webos.service.tvpower/power/getPowerState", nil)
	if err == nil {
		is, goes := plainWords(text(a, "state")), plainWords(text(a, "processing"))
		off := slices.Contains([]string{"power off", "suspend", "active standby"}, is)
		for _, w := range []string{"power off", "suspend", "active standby"} { // it is on its way, and still calls itself active
			off = off || strings.Contains(goes, w)
		}
		return State{Known: is != "", On: is != "" && !off}, nil
	}
	if !errors.Is(err, ErrCannot) {
		return State{}, err
	}
	// An old one does not know that question. It has no app in front while it is off
	if a, err = l.ask(ctx, "com.webos.applicationManager/getForegroundAppInfo", nil); err == nil {
		return State{Known: true, On: text(a, "appId") != ""}, nil
	} else if errors.Is(err, ErrCannot) {
		return State{}, nil
	}
	return State{}, err
}

func (l *lg) press(ctx context.Context, key string) error {
	name := lgKeys[key]
	if strings.Contains(name, "/") {
		_, err := l.ask(ctx, name, nil)
		return err
	}
	if err := l.open(ctx); err != nil {
		return err
	}
	if !l.keys.alive() {
		a, err := l.ask(ctx, "com.webos.service.networkinput/getPointerInputSocket", nil)
		if err != nil {
			return err
		}
		// Whatever address the TV names, only the path counts: the socket is at the TV itself
		u, err := url.Parse(text(a, "socketPath"))
		if err != nil || !strings.HasPrefix(u.EscapedPath(), "/") || len(u.EscapedPath()) > 500 {
			return ErrOdd
		}
		if l.keys, err = lgOpen(ctx, l.s, u.EscapedPath(), nil); err != nil {
			return err
		}
	}
	return l.keys.send(1, []byte("type:button\nname:"+name+"\n\n"))
}

func (l *lg) power(ctx context.Context, on bool) (told bool, err error) {
	if on { // only the call to its network card does that
		return false, nil
	}
	if err := l.open(ctx); err != nil {
		return false, err
	}
	err = l.main.say(map[string]any{"type": "request", "id": "off", "uri": "ssap://system/turnOff", "payload": map[string]any{}}) // some hang up instead of an answer
	return err == nil, err
}

func (l *lg) choices(ctx context.Context) (all []Choice, err error) {
	var inputs []struct{ ID, Label string }
	var apps []struct{ ID, Title string }
	a, err := l.ask(ctx, "tv/getExternalInputList", nil)
	if err == nil {
		json.Unmarshal(a["devices"], &inputs)
	} else if !errors.Is(err, ErrCannot) {
		return nil, err
	}
	if a, err = l.ask(ctx, "com.webos.applicationManager/listLaunchPoints", nil); err == nil {
		json.Unmarshal(a["launchPoints"], &apps)
	} else if !errors.Is(err, ErrCannot) {
		return nil, err
	}
	for _, i := range inputs {
		all = append(all, Choice{ID: i.ID, Name: i.Label, Input: true})
	}
	for _, i := range apps {
		all = append(all, Choice{ID: i.ID, Name: i.Title})
	}
	return all, nil
}

func (l *lg) choose(ctx context.Context, c Choice) error {
	uri, name := "system.launcher/launch", "id"
	if c.Input {
		uri, name = "tv/switchInput", "inputId"
	}
	_, err := l.ask(ctx, uri, map[string]any{name: c.ID})
	return err
}

func (l *lg) rest() {
	for _, k := range []*sock{l.keys, l.main} {
		if k != nil {
			k.close()
		}
	}
	l.main, l.keys = nil, nil
}
