// SPDX-License-Identifier: GPL-2.0-only
package lights

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// None of these is a real lamp. The answers are made after the examples that the makers publish.

type pretended struct {
	*httptest.Server
	mu    sync.Mutex
	asked []string
}

func pretend(t *testing.T, secure bool, h func(w http.ResponseWriter, r *http.Request, body string)) *pretended {
	p := &pretended{}
	f := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		p.mu.Lock()
		defer p.mu.Unlock()
		p.asked = append(p.asked, strings.TrimSpace(r.Method+" "+r.URL.RequestURI()+" "+string(b)))
		h(w, r, string(b))
	})
	if p.Server = httptest.NewUnstartedServer(f); secure {
		p.StartTLS()
	} else {
		p.Start()
	}
	p.Config.ErrorLog = nil
	t.Cleanup(p.Close)
	return p
}

func (p *pretended) at() string { return p.Listener.Addr().String() }

// now changes what it answers. A question that nobody waits for any more can still be on its way
func (p *pretended) now(f func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	f()
}

func (p *pretended) last() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.asked[len(p.asked)-1]
}

func same(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

const (
	newShelly = `{"name":null,"id":"shellypro2-0a1b2c3d4e5f","mac":"0A1B2C3D4E5F","model":"SPSW-002PE16EU","gen":2,"fw_id":"x","ver":"1.4.4","app":"Pro2","auth_en":true,"auth_domain":"shellypro2-0a1b2c3d4e5f"}`
	newStatus = `{"ble":{},"cloud":{"connected":false},"input:0":{"id":0,"state":false},"switch:0":{"id":0,"source":"init","output":true,"apower":0.0},"switch:1":{"id":1,"output":false},"light:0":{"id":0,"output":false,"brightness":50},"cover:0":{"id":0,"state":"open"},"switch:x":{"output":true},"sys":{"mac":"0A1B2C3D4E5F"}}`
	newConfig = `{"switch:0":{"id":0,"name":"Coffee machine"},"switch:1":{"id":1,"name":null},"light:0":{"id":0,"name":"Desk\u0007 lamp"},"sys":{"device":{"name":"Hall"}}}`
)

func TestShelly(t *testing.T) {
	password := ""
	d := pretend(t, false, func(w http.ResponseWriter, r *http.Request, _ string) {
		if r.URL.Path == "/shelly" {
			io.WriteString(w, newShelly)
			return
		}
		if password != "" {
			got := pairs(strings.TrimPrefix(r.Header.Get("Authorization"), "Digest "))
			want, _ := digestWith(`Digest qop="auth", realm="shellypro2-0a1b2c3d4e5f", nonce="AAAB+/=", algorithm=SHA-256`, "admin", password, r.Method, r.URL.RequestURI(), got["cnonce"])
			if r.Header.Get("Authorization") != want {
				w.Header().Set("WWW-Authenticate", `Digest qop="auth", realm="shellypro2-0a1b2c3d4e5f", nonce="AAAB+/=", algorithm=SHA-256`)
				w.WriteHeader(401)
				return
			}
		}
		switch r.URL.Path {
		case "/rpc/Shelly.GetStatus":
			io.WriteString(w, newStatus)
		case "/rpc/Shelly.GetConfig":
			io.WriteString(w, newConfig)
		case "/rpc/Switch.Set":
			io.WriteString(w, `{"was_on":false}`)
		case "/rpc/Light.Set":
			io.WriteString(w, `null`)
		default:
			w.WriteHeader(404)
		}
	})
	d.now(func() { password = "x" })
	for range 20 { // it wants a password for everything else, and is no Tasmota because of that
		for _, typed := range []string{"", "y"} {
			if p, err := Who(t.Context(), d.at(), typed); err != nil || p.Kind != "shelly" || p.Password != typed {
				t.Fatal(p, err)
			}
		}
	}
	d.now(func() { password = "" })
	p, err := Who(t.Context(), d.at(), "")
	must(t, err)
	same(t, p, Place{Kind: "shelly", ID: "shelly 0a1b2c3d4e5f", Name: "shellypro2-0a1b2c3d4e5f", Address: d.at()})
	p.Name = "Hall"
	all, err := p.Lamps(t.Context())
	must(t, err)
	same(t, all, []Lamp{{ID: "light:0", Name: "Desk lamp", Dims: true, Level: 50}, {ID: "switch:0", Name: "Coffee machine", On: true, Plug: true}, {ID: "switch:1", Name: "Hall 3", Plug: true}})
	must(t, p.Switch(t.Context(), "switch:1", true))
	same(t, d.last(), "GET /rpc/Switch.Set?id=1&on=true")
	must(t, p.Dim(t.Context(), "light:0", 30))
	same(t, d.last(), "GET /rpc/Light.Set?brightness=30&id=0&on=true")
	must(t, p.Switch(t.Context(), "light:0", false))
	same(t, d.last(), "GET /rpc/Light.Set?id=0&on=false")
	n := len(d.asked)
	for _, id := range []string{"cover:0", "switch:", "switch:-1", "switch:1&on=false", "switch:01", "", "sys"} {
		if err := p.Switch(t.Context(), id, true); !errors.Is(err, ErrUnknown) {
			t.Error(id, err)
		}
	}
	if err := p.Dim(t.Context(), "switch:0", 5); !errors.Is(err, ErrUnknown) || len(d.asked) != n {
		t.Error(err, d.asked[n:])
	}
	password = "blue door, 12 \"steps\""
	if _, err := p.Lamps(t.Context()); !errors.Is(err, ErrPassword) {
		t.Error(err)
	}
	p.Password = "red door"
	if _, err := p.Lamps(t.Context()); !errors.Is(err, ErrWrong) {
		t.Error(err)
	}
	p.Password = password
	if all, err = p.Lamps(t.Context()); err != nil || len(all) != 3 {
		t.Error(all, err)
	}
	must(t, p.Switch(t.Context(), "switch:0", false))
}

// The example of RFC 7616, 3.9.1
func TestDigest(t *testing.T) {
	got, err := digestWith(`Digest realm="http-auth@example.org", qop="auth, auth-int", algorithm=SHA-256, nonce="7ypf/xlj9XXwfDPEoM4URrv/xwf94BcCAzFZH4GiTo0v", opaque="FQhe/qaU925kfnzjCev0ciny7QMkPqMAFRtzCUYo5tdS"`,
		"Mufasa", "Circle of Life", "GET", "/dir/index.html", "f2/wE4q74E6zIJEtWaHKaf5wv/H5QzzpXusqGemxURZJ")
	must(t, err)
	if !strings.Contains(got, `response="753927fa0e85d155564e2e272a28d1802ca10daf4496794697cf8db5856cb6c1"`) || !strings.Contains(got, `opaque="FQhe/qaU925kfnzjCev0ciny7QMkPqMAFRtzCUYo5tdS"`) {
		t.Error(got)
	}
	for _, bad := range []string{"", "Basic realm=\"x\"", "Digest", `Digest realm="x", nonce="1", qop="auth", algorithm=MD5`, `Digest realm="x`, `Digest realm="x", nonce="1", algorithm=SHA-256`, `Digest realm="x\`, "Digest ====,,,\"\"\""} {
		if s, err := digest(bad, "a", "b", "GET", "/"); err == nil {
			t.Error(bad, s)
		}
	}
}

func TestShelly1(t *testing.T) {
	answer, status, wants := "", "{}", ""
	d := pretend(t, false, func(w http.ResponseWriter, r *http.Request, _ string) {
		if r.URL.Path == "/shelly" {
			io.WriteString(w, `{"type":"SHSW-25","mac":"5ECF7F1632E8","auth":true,"fw":"20161223-111304/master@2bc16496","num_outputs":2}`)
			return
		}
		if n, p, _ := r.BasicAuth(); wants != "" && n+":"+p != wants {
			w.WriteHeader(401)
			return
		}
		if r.URL.Path == "/settings" {
			io.WriteString(w, answer)
			return
		}
		if r.URL.Path == "/status" {
			io.WriteString(w, status)
			return
		}
		io.WriteString(w, `{"ison":true,"has_timer":false}`)
	})
	p, err := Who(t.Context(), d.at(), "")
	must(t, err)
	same(t, p, Place{Kind: "shelly1", ID: "shelly 5ecf7f1632e8", Name: "Shelly", Address: d.at()})
	for _, one := range []struct {
		is, dim string
		all     []Lamp
	}{
		{`{"mode":"relay","name":"Hall","relays":[{"name":"Lamp","ison":true},{"name":null,"ison":false}]}`, "", []Lamp{{ID: "relay:0", Name: "Lamp", On: true, Plug: true}, {ID: "relay:1", Name: "Shelly 2", Plug: true}}},
		{`{"mode":"roller","relays":[{"ison":true},{"ison":false}],"rollers":[{}]}`, "", nil},
		{`{"device":{"type":"SHDM-2"},"mode":"white","lights":[{"name":"","ison":true,"brightness":48}]}`, "GET /light/0?brightness=20&turn=on", []Lamp{{ID: "light:0", Name: "Shelly", On: true, Dims: true, Level: 48}}},
		{`{"device":{"type":"SHRGBW2"},"mode":"color","lights":[{"mode":"color","ison":false,"gain":70,"brightness":3}]}`, "GET /color/0?gain=20&turn=on", []Lamp{{ID: "color:0", Name: "Shelly", Dims: true, Level: 70}}},
		{`{"device":{"type":"SHRGBW2"},"mode":"white","lights":[{"mode":"white","ison":false,"brightness":30}]}`, "GET /white/0?brightness=20&turn=on", []Lamp{{ID: "white:0", Name: "Shelly", Dims: true, Level: 30}}},
	} {
		d.now(func() { answer = one.is })
		all, err := p.Lamps(t.Context())
		must(t, err)
		same(t, all, one.all)
		if len(all) > 0 {
			must(t, p.Switch(t.Context(), all[0].ID, false))
			same(t, d.last(), "GET /"+strings.Replace(all[0].ID, ":", "/", 1)+"?turn=off")
		}
		if one.dim != "" {
			must(t, p.Dim(t.Context(), all[0].ID, 20))
			same(t, d.last(), one.dim)
		}
	}
	// Some dimmers say their brightness only in the status
	d.now(func() {
		answer, status = `{"device":{"type":"SHDM-1"},"mode":"white","lights":[{"name":"Desk","ison":true}]}`, `{"lights":[{"ison":false,"mode":"white","brightness":55}]}`
	})
	all, err := p.Lamps(t.Context())
	must(t, err)
	same(t, all, []Lamp{{ID: "light:0", Name: "Desk", Dims: true, Level: 55}})
	if err := p.Dim(t.Context(), "relay:0", 20); !errors.Is(err, ErrUnknown) {
		t.Error(err)
	}
	for w := range map[string]bool{"admin:secret": true, "me:secret": true} {
		d.now(func() { wants = w })
		p.Password = ""
		if _, err := p.Lamps(t.Context()); !errors.Is(err, ErrPassword) {
			t.Error(err)
		}
		p.Password = "x"
		if _, err := p.Lamps(t.Context()); !errors.Is(err, ErrWrong) {
			t.Error(err)
		}
		p.Password = strings.TrimPrefix(wants, "admin:")
		if _, err := p.Lamps(t.Context()); err != nil {
			t.Error(err)
		}
	}
}

func TestWled(t *testing.T) {
	d := pretend(t, false, func(w http.ResponseWriter, r *http.Request, _ string) {
		switch r.URL.Path {
		case "/json/si":
			io.WriteString(w, `{"state":{"on":true,"bri":127,"transition":7,"seg":[]},"info":{"ver":"0.15.0","name":"Shelf","brand":"WLED","mac":"60019423b441"}}`)
		case "/json/state":
			io.WriteString(w, `{"success":true}`)
		default:
			w.WriteHeader(404)
		}
	})
	p, err := Who(t.Context(), d.at(), "")
	must(t, err)
	same(t, p, Place{Kind: "wled", ID: "wled 60019423b441", Name: "Shelf", Address: d.at()})
	all, err := p.Lamps(t.Context())
	must(t, err)
	same(t, all, []Lamp{{ID: "all", Name: "Shelf", On: true, Dims: true, Level: 50}})
	must(t, p.Switch(t.Context(), "all", false))
	same(t, d.last(), `POST /json/state {"on":false}`)
	must(t, p.Dim(t.Context(), "all", 1000))
	same(t, d.last(), `POST /json/state {"bri":255,"on":true}`)
	must(t, p.Dim(t.Context(), "all", -3))
	same(t, d.last(), `POST /json/state {"bri":2,"on":true}`)
}

func TestTasmota(t *testing.T) {
	is, wants := `{"Status":{"Module":1,"DeviceName":"Fan plug","FriendlyName":["Fan"],"Power":1},"StatusNET":{"Hostname":"x","Mac":"5C:CF:7F:00:11:22"},"StatusSTS":{"Time":"2019","POWER":"ON"}}`, ""
	after := "ON"
	d := pretend(t, false, func(w http.ResponseWriter, r *http.Request, _ string) {
		if r.URL.Path != "/cm" {
			w.WriteHeader(404)
			return
		}
		if q := r.URL.Query(); q.Get("password") != wants {
			io.WriteString(w, `{"WARNING":"Need user=<username>&password=<password>"}`)
			return
		} else if q.Get("cmnd") != "Status 0" {
			io.WriteString(w, `{"POWER":"`+after+`"}`)
			return
		}
		io.WriteString(w, is)
	})
	p, err := Who(t.Context(), d.at(), "")
	must(t, err)
	same(t, p, Place{Kind: "tasmota", ID: "tasmota 5ccf7f001122", Name: "Fan plug", Address: d.at()})
	all, err := p.Lamps(t.Context())
	must(t, err)
	same(t, all, []Lamp{{ID: "POWER", Name: "Fan", On: true, Plug: true}})
	must(t, p.Switch(t.Context(), "POWER", false))
	same(t, d.last(), "GET /cm?cmnd=Power%20Off")
	d.now(func() {
		is = `{"Status":{"FriendlyName":["Left","Right"]},"StatusNET":{"Mac":"5C:CF:7F:00:11:22"},"StatusSTS":{"POWER1":"ON","POWER2":"OFF","Dimmer":40}}`
	})
	all, err = p.Lamps(t.Context())
	must(t, err)
	same(t, all, []Lamp{{ID: "POWER1", Name: "Left", On: true, Plug: true}, {ID: "POWER2", Name: "Right", Plug: true}})
	must(t, p.Switch(t.Context(), "POWER2", true))
	same(t, d.last(), "GET /cm?cmnd=Power2%20On")
	d.now(func() {
		is = `{"Status":{"FriendlyName":"Old one"},"StatusNET":{"Mac":"5C:CF:7F:00:11:22"},"StatusSTS":{"POWER":"OFF","Dimmer":40}}`
	})
	all, err = p.Lamps(t.Context())
	must(t, err)
	same(t, all, []Lamp{{ID: "POWER", Name: "Old one", Dims: true, Level: 40}})
	must(t, p.Dim(t.Context(), "POWER", 60))
	same(t, d.last(), "GET /cm?cmnd=Dimmer%2060")
	d.now(func() { after = "OFF" }) // with SetOption20 the level alone does not turn it on
	must(t, p.Dim(t.Context(), "POWER", 60))
	same(t, d.last(), "GET /cm?cmnd=Power%20On")
	d.now(func() { after = "ON" })
	d.now(func() {
		is = `{"Status":{"FriendlyName":["Blind","","Lamp"]},"StatusNET":{"Mac":"5C:CF:7F:00:11:22"},"StatusSTS":{"POWER1":"OFF","POWER2":"OFF","POWER3":"ON"},"StatusSHT":{"SHT0":{"Relay1":1,"Relay2":2,"Open":100}}}`
	})
	all, err = p.Lamps(t.Context())
	must(t, err)
	same(t, all, []Lamp{{ID: "POWER3", Name: "Lamp", On: true, Plug: true}})
	d.now(func() {
		is = `{"StatusNET":{"Mac":"5C:CF:7F:00:11:22"},"StatusSTS":{"POWER1":"OFF","POWER2":"OFF"},"StatusSHT":{"SHT0":{}}}`
	})
	if all, err := p.Lamps(t.Context()); err != nil || len(all) > 0 {
		t.Error("the relays of a shutter are offered: ", all, err)
	}
	d.now(func() { wants = "joker & co" })
	if q, err := Who(t.Context(), d.at(), ""); err != nil || q.Kind != "tasmota" || q.ID != "tasmota "+d.at() {
		t.Error(q, err)
	}
	if _, err := Who(t.Context(), d.at(), "x"); !errors.Is(err, ErrWrong) {
		t.Error(err)
	}
	if q, err := Who(t.Context(), d.at(), wants); err != nil || q.Password != wants {
		t.Error(q, err)
	}
	if _, err := p.Lamps(t.Context()); !errors.Is(err, ErrPassword) {
		t.Error(err)
	}
	if err := p.Switch(t.Context(), "POWER; Reset 1", true); !errors.Is(err, ErrUnknown) {
		t.Error(err)
	}
}

func TestHue(t *testing.T) {
	const (
		one  = "11111111-2222-3333-4444-555555555555"
		two  = "11111111-2222-3333-4444-666666666666"
		tria = "11111111-2222-3333-4444-777777777777"
		four = "11111111-2222-3333-4444-888888888888"
	)
	pressed, key := false, "abcdefghij-KLMNOP0123456789"
	d := pretend(t, true, func(w http.ResponseWriter, r *http.Request, body string) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/0/config":
			io.WriteString(w, `{"name":"Hue Bridge","bridgeid":"001788FFFE100491","modelid":"BSB002","apiversion":"1.70.0"}`)
		case r.URL.Path == "/api" && !pressed:
			io.WriteString(w, `[{"error":{"type":101,"address":"","description":"link button not pressed"}}]`)
		case r.URL.Path == "/api":
			fmt.Fprintf(w, `[{"success":{"username":%q,"clientkey":"8C7F"}}]`, key)
		case r.Header.Get("hue-application-key") != key:
			w.WriteHeader(403)
			io.WriteString(w, `{"errors":[{"description":"unauthorized"}],"data":[]}`)
		case r.Method == "PUT" && strings.HasSuffix(r.URL.Path, tria):
			io.WriteString(w, `{"errors":[{"description":"device (light) is \"soft off\", command (.on) may not have effect"}],"data":[]}`)
		case r.Method == "PUT":
			io.WriteString(w, `{"data":[{"rid":"x","rtype":"light"}],"errors":[]}`)
		default:
			io.WriteString(w, map[string]string{
				"/clip/v2/resource/light": `{"errors":[],"data":[
					{"id":"` + one + `","owner":{"rid":"d1","rtype":"device"},"metadata":{"name":"old name"},"on":{"on":true},"dimming":{"brightness":42.3}},
					{"id":"` + two + `","owner":{"rid":"d2","rtype":"device"},"metadata":{"name":"Up","archetype":"plug"},"on":{"on":false}},
					{"id":"` + tria + `","owner":{"rid":"d2","rtype":"device"},"metadata":{"name":"Down"},"on":{"on":false},"dimming":{"brightness":0}},
					{"id":"` + tria + `","owner":{"rid":"d1"},"on":{"on":true}},{"id":"` + four + `","owner":{"rid":"d3"},"metadata":{"archetype":"classic_bulb"},"on":{"on":true},"dimming":{"brightness":100}},{"id":"../../x","owner":{"rid":"d1"},"on":{"on":true}},{"id":"` + one + `"}]}`,
				"/clip/v2/resource/device":              `{"errors":[],"data":[{"id":"d1","metadata":{"name":"Reading lamp"}},{"id":"d2","metadata":{"name":"Hall lamp"}},{"id":"d3","metadata":{"name":"Freezer","archetype":"plug"}}]}`,
				"/clip/v2/resource/room":                `{"errors":[],"data":[{"id":"r1","metadata":{"name":"Living room"},"children":[{"rid":"d1","rtype":"device"}]}]}`,
				"/clip/v2/resource/zigbee_connectivity": `{"errors":[],"data":[{"id":"z","owner":{"rid":"d1","rtype":"device"},"status":"connected"},{"id":"y","owner":{"rid":"d2","rtype":"device"},"status":"connectivity_issue"}]}`,
			}[r.URL.Path])
		}
	})
	p, err := Who(t.Context(), d.at(), "")
	must(t, err)
	same(t, p, Place{Kind: "hue", ID: "hue 001788fffe100491", Name: "Hue Bridge", Address: d.at()})
	if _, err := p.Lamps(t.Context()); !errors.Is(err, ErrButton) {
		t.Error(err)
	}
	if _, err := Pair(t.Context(), p); !errors.Is(err, ErrButton) {
		t.Error(err)
	}
	same(t, d.last(), `POST /api {"devicetype":"bytesos#device","generateclientkey":true}`)
	d.now(func() { pressed = true })
	p, err = Pair(t.Context(), p)
	must(t, err)
	if p.Key != key || len(p.Print) != 64 {
		t.Error(p)
	}
	all, err := p.Lamps(t.Context())
	must(t, err)
	same(t, all, []Lamp{{ID: tria, Name: "Down", Dims: true, Level: 1, Gone: true}, {ID: four, Name: "Freezer", On: true, Dims: true, Level: 100, Plug: true}, {ID: two, Name: "Up", Gone: true, Plug: true}, {ID: one, Name: "Reading lamp", Room: "Living room", On: true, Dims: true, Level: 42}})
	must(t, p.Switch(t.Context(), one, false))
	same(t, d.last(), `PUT /clip/v2/resource/light/`+one+` {"on":{"on":false}}`)
	must(t, p.Dim(t.Context(), one, 30))
	same(t, d.last(), `PUT /clip/v2/resource/light/`+one+` {"dimming":{"brightness":30},"on":{"on":true}}`)
	if err := p.Switch(t.Context(), tria, true); err == nil || !strings.Contains(err.Error(), "soft off") {
		t.Error(err)
	}
	if err := p.Switch(t.Context(), "../../../api", true); !errors.Is(err, ErrUnknown) {
		t.Error(err)
	}
	other := p
	other.Key = "zzzzzzzzzzzzzzzzzz"
	if _, err := other.Lamps(t.Context()); !errors.Is(err, ErrKey) {
		t.Error(err)
	}
	other = p
	other.Print = strings.Repeat("0", 64)
	n := len(d.asked)
	if err := other.Switch(t.Context(), one, true); !errors.Is(err, ErrOther) || len(d.asked) != n {
		t.Error("another bridge hears our key: ", err, d.asked[n:])
	}
}

// Whatever answers there, nothing breaks, nothing leaves the house and nothing takes forever
func TestStrange(t *testing.T) {
	for _, body := range []string{"", "null", "[]", "{}", `"x"`, "5", "<html>", `{"switch:0":5}`, `{"switch:0":{"output":"yes"}}`, `{"relays":[null],"lights":[null]}`, `{"StatusSTS":{"POWER":5},"Status":null}`, `{"data":[null],"errors":[null]}`, `[{"success":null}]`, "{\"name\":\"\xff\",\"mac\":\"\xff\"}", strings.Repeat("[", 100000)} {
		for _, secure := range []bool{false, true} {
			d := pretend(t, secure, func(w http.ResponseWriter, r *http.Request, _ string) { io.WriteString(w, body) })
			for _, kind := range []string{"hue", "shelly", "shelly1", "tasmota", "wled", "", "x"} {
				p := Place{Kind: kind, Address: d.at(), Key: "0123456789", Print: strings.Repeat("0", 64)}
				p.Lamps(t.Context())
				Pair(t.Context(), Place{Kind: kind, Address: d.at()})
			}
			Who(t.Context(), d.at(), "")
		}
	}
	other := pretend(t, false, func(w http.ResponseWriter, r *http.Request, _ string) {})
	d := pretend(t, false, func(w http.ResponseWriter, r *http.Request, _ string) {
		http.Redirect(w, r, "http://"+other.at()+"/", 302)
	})
	if _, err := (Place{Kind: "wled", Address: d.at()}).Lamps(t.Context()); err == nil || len(other.asked) > 0 {
		t.Error("it follows to another place: ", err)
	}
	big := pretend(t, false, func(w http.ResponseWriter, r *http.Request, _ string) {
		for range 64 {
			if _, err := w.Write(make([]byte, 1<<20)); err != nil {
				return
			}
		}
	})
	if _, err := (Place{Kind: "wled", Address: big.at()}).Lamps(t.Context()); err == nil {
		t.Error("too much")
	}
	slow := pretend(t, false, func(w http.ResponseWriter, r *http.Request, _ string) { <-r.Context().Done() })
	ctx, end := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer end()
	began := time.Now()
	if err := (Place{Kind: "tasmota", Address: slow.at(), Password: "secret"}).Switch(ctx, "POWER", true); !errors.Is(err, ErrAway) || strings.Contains(fmt.Sprint(err), "secret") || time.Since(began) > time.Second {
		t.Error(err, time.Since(began))
	}
	for a, good := range map[string]bool{"10.0.0.7": true, "192.168.1.4:8080": true, "169.254.1.1": true, "fd00::1": true, "[fd00::1]:80": true, "8.8.8.8": false, "example.org": false, "": false, "10.0.0.7:": false, "10.0.0.7/x": false, "1.1.1.1:80": false, "[2606:4700::1]:80": false, "10.0.0.7@evil.org": false, "0.0.0.0": false} {
		if Good(a) != good {
			t.Error(a, !good)
		}
		if !good {
			if _, err := Who(t.Context(), a, ""); err == nil {
				t.Error(a)
			}
			if err := (Place{Kind: "wled", Address: a}).Switch(t.Context(), "all", true); err == nil {
				t.Error(a)
			}
		}
	}
}

func TestWhich(t *testing.T) {
	shelly := pretend(t, false, func(w http.ResponseWriter, r *http.Request, _ string) {
		if r.URL.Path == "/shelly" {
			io.WriteString(w, newShelly)
			return
		}
		w.WriteHeader(404)
	})
	printer := pretend(t, false, func(w http.ResponseWriter, r *http.Request, _ string) {})
	bridge := pretend(t, true, func(w http.ResponseWriter, r *http.Request, _ string) {
		json.NewEncoder(w).Encode(map[string]string{"name": "Hue Bridge", "bridgeid": "001788FFFE100491"})
	})
	got := Which(t.Context(), []Seen{{"_http._tcp", "Office printer", printer.at()}, {"_http._tcp", "shellypro2-0a1b2c3d4e5f", shelly.at()}, {"_shelly._tcp", "shellypro2-0a1b2c3d4e5f", shelly.at()}, {"_hue._tcp", "Hue Bridge - 100491", bridge.at()}, {"_wled._tcp", "far", "8.8.8.8:80"}})
	if len(got) != 2 || got[0].Kind != "hue" || got[1].Kind != "shelly" || len(printer.asked) != 0 {
		t.Errorf("%+v %q", got, printer.asked)
	}
}

// The router has given the address of a lamp to somebody else. That one is not switched, and never hears a password
func TestSame(t *testing.T) {
	const freezer = `{"Status":{"FriendlyName":["Freezer"]},"StatusNET":{"Mac":"00:00:00:00:00:99"},"StatusSTS":{"POWER":"ON"}}`
	answers := map[string]map[string]string{
		"shelly":  {"/shelly": `{"mac":"000000000099","gen":2,"id":"x"}`, "/rpc/Shelly.GetStatus": newStatus, "/rpc/Shelly.GetConfig": newConfig},
		"shelly1": {"/shelly": `{"mac":"000000000099","type":"SHSW-1"}`, "/settings": `{"relays":[{"ison":true}]}`},
		"wled":    {"/json/si": `{"state":{"on":true},"info":{"ver":"1","mac":"000000000099"}}`},
		"tasmota": {"/cm": freezer},
	}
	for is, answer := range answers {
		d := pretend(t, false, func(w http.ResponseWriter, r *http.Request, _ string) {
			if a, ok := answer[r.URL.Path]; ok {
				io.WriteString(w, a)
				return
			}
			w.WriteHeader(404)
		})
		for was := range answers {
			p := Place{Kind: was, ID: strings.TrimSuffix(was, "1") + " 0a1b2c3d4e5f", Name: "Lamp", Address: d.at(), Password: "topsecret"}
			if all, err := p.Lamps(t.Context()); !errors.Is(err, ErrOther) || all != nil {
				t.Errorf("%s where a %s was: %v %v", is, was, all, err)
			}
			if err := p.Same(t.Context()); !errors.Is(err, ErrOther) {
				t.Errorf("%s where a %s was: %v", is, was, err)
			}
			p.ID = strings.TrimSuffix(was, "1") + " 000000000099"
			if err := p.Same(t.Context()); (err == nil) != (is == was) {
				t.Errorf("%s as %s: %v", was, is, err)
			}
		}
		d.now(func() {
			for _, a := range d.asked {
				if strings.Contains(a, "secret") || strings.Contains(a, "Power") {
					t.Error(is, " heard ", a)
				}
			}
		})
	}
	gone := Place{Kind: "wled", ID: "wled 1", Address: "127.0.0.1:1"}
	if err := gone.Same(t.Context()); !errors.Is(err, ErrAway) {
		t.Error(err)
	}
}

// Somebody types the password of a device before it is clear what that is: only a Tasmota may hear it as it is
func TestPasswordForOne(t *testing.T) {
	d := pretend(t, false, func(w http.ResponseWriter, r *http.Request, _ string) {
		if r.URL.Path == "/shelly" {
			io.WriteString(w, newShelly)
			return
		}
		w.WriteHeader(401)
	})
	for range 10 {
		p, err := Who(t.Context(), d.at(), "topsecret")
		if err != nil || p.Password != "topsecret" || p.Kind != "shelly" {
			t.Fatal(p, err)
		}
	}
	d.now(func() {
		for _, a := range d.asked {
			if strings.Contains(a, "secret") {
				t.Error(a)
			}
		}
	})
}
