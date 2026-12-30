// SPDX-License-Identifier: GPL-2.0-only
package tv

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// A Samsung with Tizen takes keys over an encrypted web socket. It asks on its own screen whether this
// device is allowed, and then gives a token. Opening that socket can switch some of them on, so how it is
// now comes from the page that it has for everybody.

type samsung struct {
	s     *Set
	c     *sock
	frame bool // one that hangs like a picture, and shows some when it is "off"
}

var samsungKeys = map[string]string{"up": "KEY_UP", "down": "KEY_DOWN", "left": "KEY_LEFT", "right": "KEY_RIGHT", "ok": "KEY_ENTER", "back": "KEY_RETURN", "home": "KEY_HOME",
	"louder": "KEY_VOLUP", "quieter": "KEY_VOLDOWN", "mute": "KEY_MUTE", "play": "KEY_PLAY", "pause": "KEY_PAUSE", "source": "KEY_SOURCE"}

const ourName = "BytesOS" // it stands in the question on the TV

func (s Set) samsungIs(ctx context.Context, saw *string) (map[string]json.RawMessage, error) {
	code, b, err := web(ctx, "GET", s.at(8002), "/api/v2/", guard(s.Print, nil, saw))
	if err != nil {
		return nil, err
	}
	var is struct {
		Device map[string]json.RawMessage `json:"device"`
	}
	if code >= 500 {
		return nil, ErrBusy
	}
	if code != 200 || json.Unmarshal(b, &is) != nil || readable(text(is.Device, "id")) == "" {
		return nil, ErrUnknown
	}
	if s.ID != "" && samsungID(is.Device) != s.ID {
		return nil, ErrOther
	}
	return is.Device, nil
}

func samsungID(is map[string]json.RawMessage) string {
	return "samsung " + strings.TrimPrefix(readable(text(is, "id")), "uuid:")
}

func whoSamsung(ctx context.Context, address string) (Set, error) {
	s := Set{Kind: "samsung", Address: address}
	is, err := s.samsungIs(ctx, nil)
	if err != nil {
		return s, err
	}
	s.ID, s.Cards = samsungID(is), cardsOf(text(is, "wifiMac"))
	if s.Name = readable(strings.TrimPrefix(text(is, "name"), "[TV] ")); s.Name == "" {
		s.Name = "Samsung TV"
	}
	return s, nil
}

type samsungSays struct {
	Event string                     `json:"event"`
	Data  map[string]json.RawMessage `json:"data"`
}

var samsungToken = regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}$`)

// samsungOpen opens the socket for the keys, and returns the token that the TV gives now
func samsungOpen(ctx context.Context, s Set, asks bool) (c *sock, token string, err error) {
	t, err := secure(ctx, s.at(8002), s.Print, nil, nil)
	if err != nil {
		return nil, "", err
	}
	q := url.Values{"name": {base64.StdEncoding.EncodeToString([]byte(ourName))}}
	if s.Key != "" {
		q.Set("token", s.Key)
	}
	if c, err = upgrade(ctx, t, "/api/v2/channels/samsung.remote.control?"+q.Encode()); err != nil {
		return nil, "", err
	}
	for range 100 {
		b, err := c.hear(ctx)
		if err != nil {
			if c.close(); ctx.Err() != nil && !asks { // it waits for somebody at its own screen
				err = ErrAsks
			} else if asks {
				err = ErrNo
			}
			return nil, "", err
		}
		var a samsungSays
		if json.Unmarshal(b, &a) != nil {
			continue
		}
		switch a.Event {
		case "ms.channel.connect":
			if token = text(a.Data, "token"); !samsungToken.MatchString(token) {
				token = s.Key
			}
			return c, token, nil
		case "ms.channel.unauthorized":
			c.close()
			return nil, "", pickErr(asks, ErrNo, ErrKey)
		case "ms.channel.timeOut":
			c.close()
			return nil, "", pickErr(asks, ErrNo, ErrBusy)
		case "ms.error":
			c.close()
			return nil, "", ErrOdd
		}
	}
	c.close()
	return nil, "", ErrOdd
}

func pairSamsung(ctx context.Context, s Set) (Set, error) {
	s.Key, s.Print = "", ""
	var print string
	is, err := s.samsungIs(ctx, &print)
	if err != nil {
		return s, err
	}
	s.Print = print // so the one that asks the person is the one that has just answered
	c, token, err := samsungOpen(ctx, s, true)
	if err != nil {
		s.Print = ""
		return s, err
	}
	c.close()
	if s.Key = token; len(s.Cards) == 0 {
		s.Cards = cardsOf(text(is, "wifiMac"))
	}
	return s, nil
}

// open is for one that is on. Some that are off wake up because of the socket alone
func (m *samsung) open(ctx context.Context) error {
	if m.c.alive() {
		return nil
	}
	is, err := m.look(ctx)
	if err == nil && is.Known && !is.On {
		return ErrOff
	}
	if err != nil {
		return err
	}
	return m.join(ctx)
}

// join opens the socket. Whoever calls it has just looked, and knows that it is still the same TV
func (m *samsung) join(ctx context.Context) error {
	if m.c.alive() {
		return nil
	}
	m.rest()
	ctx, end := context.WithTimeout(ctx, 2*patience)
	defer end()
	c, token, err := samsungOpen(ctx, *m.s, false)
	if err != nil {
		return err
	}
	m.c, m.s.Key = c, token
	return nil
}

func (m *samsung) look(ctx context.Context) (State, error) {
	is, err := m.s.samsungIs(ctx, nil)
	if err != nil {
		return State{}, err
	}
	m.frame = text(is, "FrameTVSupport") == "true"
	p := plainWords(text(is, "PowerState"))
	return State{Known: p != "", On: p == "on"}, nil
}

func (m *samsung) key(cmd, key string) error {
	return m.c.say(map[string]any{"method": "ms.remote.control", "params": map[string]string{"Cmd": cmd, "DataOfCmd": key, "Option": "false", "TypeOfRemote": "SendRemoteKey"}})
}

func (m *samsung) press(ctx context.Context, key string) error {
	if err := m.open(ctx); err != nil {
		return err
	}
	return m.key("Click", samsungKeys[key])
}

// Times of the power key, shorter in the tests
var (
	wakes  = 15 * time.Second // so long it can say "standby" while it wakes up
	holds  = 100 * time.Millisecond
	pushes = 40
)

// power has only one key for both. So it looks right before it presses that, and a TV that does not say how
// it is gets none
func (m *samsung) power(ctx context.Context, on bool) (told bool, err error) {
	// stays says whether it is still not as it should be, all that time
	stays := func(d time.Duration) (bool, error) {
		for end := time.Now().Add(d); ; {
			is, err := m.look(ctx)
			if err == nil && !is.Known {
				err = ErrMute
			}
			if err != nil || is.On == on {
				return false, err
			}
			if !time.Now().Before(end) {
				return true, nil
			}
			if !wait(ctx, each) {
				return false, ctx.Err()
			}
		}
	}
	first, then := time.Duration(0), time.Duration(0)
	if on { // somebody has just called its network card, and the socket can wake it as well. The key would send it back to sleep
		first, then = wakes, wakes/3
	}
	if ok, err := stays(first); !ok {
		return false, err
	}
	if err := m.join(ctx); err != nil {
		return false, err
	}
	if ok, err := stays(then); !ok {
		return false, err
	}
	return m.pushes(ctx, !on && m.frame)
}

// toggle is the same key for somebody who sees the TV
func (m *samsung) toggle(ctx context.Context) error {
	if _, err := m.look(ctx); err != nil {
		return err
	}
	if err := m.join(ctx); err != nil {
		return err
	}
	_, err := m.pushes(ctx, m.frame)
	return err
}

// pushes is the key itself. told says whether the TV can have heard of it
func (m *samsung) pushes(ctx context.Context, long bool) (told bool, err error) {
	if !long {
		err = m.key("Click", "KEY_POWER")
		return err == nil, err
	}
	for range pushes { // a short press only changes to its pictures
		if err := m.key("Press", "KEY_POWER"); err != nil {
			return told, err
		}
		if told = true; !wait(ctx, holds) {
			break
		}
	}
	return true, m.key("Release", "KEY_POWER")
}

func (m *samsung) emit(event string, data map[string]string) error {
	p := map[string]any{"event": event, "to": "host"}
	if data != nil {
		p["data"] = data
	}
	return m.c.say(map[string]any{"method": "ms.channel.emit", "params": p})
}

// choices are its apps. Newer ones do not list them any more, and that is no mistake
func (m *samsung) choices(ctx context.Context) (all []Choice, err error) {
	if err = m.open(ctx); err != nil {
		return
	}
	m.c.forget()
	if err = m.emit("ed.installedApp.get", nil); err != nil {
		return
	}
	ctx, end := context.WithTimeout(ctx, patience)
	defer end()
	for range 100 {
		b, err := m.c.hear(ctx)
		if err != nil {
			return nil, nil
		}
		var a samsungSays
		var apps []map[string]json.RawMessage
		if json.Unmarshal(b, &a) != nil || a.Event != "ed.installedApp.get" || json.Unmarshal(a.Data["data"], &apps) != nil {
			continue
		}
		for _, p := range apps {
			all = append(all, Choice{ID: text(p, "appId"), Name: text(p, "name"), Native: text(p, "app_type") != "2"})
		}
		return all, nil
	}
	return nil, nil
}

func (m *samsung) choose(ctx context.Context, c Choice) error {
	if err := m.open(ctx); err != nil {
		return err
	}
	how := "DEEP_LINK"
	if c.Native {
		how = "NATIVE_LAUNCH"
	}
	return m.emit("ed.apps.launch", map[string]string{"action_type": how, "appId": c.ID, "metaTag": ""})
}

func (m *samsung) rest() {
	if m.c != nil {
		m.c.close()
	}
	m.c = nil
}
