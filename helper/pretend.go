package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// pretend is a computer made of recorded answers, for tests, and for trying the
// phone's side where there is no Windows. See testdata.
type pretend struct {
	Now      time.Time                   `json:"now"`
	WMI      map[string][]row            `json:"wmi"`   // by class
	Tell     map[string]row              `json:"tell"`  // by method
	Run      map[string]output           `json:"run"`   // by program and first word
	Files    map[string]string           `json:"files"` // what a program writes into the file it is told, by the same
	Registry map[string]map[string]value `json:"registry"`
	Services map[string]string           `json:"services"`
	Folders  map[string]string           `json:"-"`
	Person   string                      `json:"person"`
	History  []update                    `json:"history"`
	Offered  []update                    `json:"offered"`
	Names    bool                        `json:"names"`
	Web      string                      `json:"web"`

	did   []string // everything that was not only looking
	slow  func()   // called in every run
	stub  bool     // the service does not stop
	dead  string   // this service does not start
	hangs bool     // no service starts, and it takes for ever
	need  []string // services that need the print service

	fails bool // updates cannot be installed

	Script map[string]output `json:"scripts"` // what a script says that has this word in it

	then func(did string) // called after everything that was done, for what happens in between
}

// Text makes registry values readable in the recorded files: "text", 5 or "hex:0300"
func (v *value) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) != nil {
		var n uint32
		if err := json.Unmarshal(b, &n); err != nil {
			return err
		}
		*v = number(n)
		return nil
	}
	if h, ok := strings.CutPrefix(s, "hex:"); ok {
		v.Kind = 3
		_, err := fmt.Sscanf(h, "%x", &v.Data)
		return err
	}
	*v = text(s)
	return nil
}

func text(s string) value {
	v := value{Kind: 1}
	for _, r := range s + "\x00" { // enough for the recorded ones
		v.Data = append(v.Data, byte(r), byte(r>>8))
	}
	return v
}

// newPretend reads a recorded computer. Its folders are made in dir.
func newPretend(file, dir string) (*pretend, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	p := &pretend{Folders: map[string]string{}}
	if err := json.Unmarshal(b, p); err != nil {
		return nil, err
	}
	for _, f := range []string{"temp", "windows temp", "desktop", "startup", "startup for all", "spool", "windows"} {
		p.Folders[f] = filepath.Join(dir, f)
		if err := os.MkdirAll(p.Folders[f], 0o755); err != nil {
			return nil, err
		}
	}
	p.Folders["print jobs"] = filepath.Join(dir, "spool", "PRINTERS")
	return p, os.MkdirAll(p.Folders["print jobs"], 0o755)
}

func (p *pretend) note(did string) {
	if p.did = append(p.did, did); p.then != nil {
		p.then(did)
	}
}

func (p *pretend) ask(ctx context.Context, space, query string) ([]row, error) {
	_, class, _ := strings.Cut(query, " FROM ")
	class, _, _ = strings.Cut(class, " ")
	r, ok := p.WMI[class]
	if !ok {
		return nil, errors.New("no such class: " + class)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return slices.Clone(r), nil
}

func (p *pretend) tell(_ context.Context, _, object, method string, in row) (row, error) {
	defer p.note("tell " + object + " " + method)
	r, ok := p.Tell[method]
	if !ok {
		return nil, errors.New("no such method")
	}
	if method == "CreateRestorePoint" && r.number("ReturnValue") == 0 {
		if v, ok := p.Registry[`HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion\SystemRestore`]["SystemRestorePointCreationFrequency"]; ok && v.number() == 0 {
			p.WMI["SystemRestore"] = append(p.WMI["SystemRestore"], row{"SequenceNumber": float64(len(p.WMI["SystemRestore"]) + 100)})
		}
	}
	return r, nil
}

func (p *pretend) run(ctx context.Context, heard func(string), program string, arg ...string) (output, error) {
	key := program + " " + strings.Join(arg, " ")
	if program != "wevtutil" && !strings.Contains(key, "CheckHealth") && program != "powercfg" {
		p.note("run " + key)
	}
	if p.slow != nil {
		p.slow()
	}
	if ctx.Err() != nil {
		return output{}, ctx.Err()
	}
	for k, o := range p.Run {
		if strings.HasPrefix(key, k) || strings.HasPrefix(k, "*") && strings.HasSuffix(key, k[1:]) {
			if heard != nil {
				heard(o.Text)
			}
			return o, nil
		}
	}
	for k, s := range p.Files {
		if strings.HasPrefix(key, k) {
			return output{}, os.WriteFile(arg[len(arg)-1], []byte(s), 0o600)
		}
	}
	return output{}, errors.New("no such program: " + key)
}

func (p *pretend) values(key string) map[string]value { return p.Registry[key] }

func (p *pretend) keys(key string) (all []string) {
	for k := range p.Registry {
		if rest, ok := strings.CutPrefix(k, key+`\`); ok {
			if n, _, _ := strings.Cut(rest, `\`); !slices.Contains(all, n) {
				all = append(all, n)
			}
		}
	}
	slices.Sort(all)
	return
}

func (p *pretend) home() string { return "" }

func (p *pretend) script(ctx context.Context, dir, _ string) (output, error) {
	b, err := os.ReadFile(filepath.Join(dir, "script.ps1"))
	if err != nil {
		return output{}, err
	}
	p.note("script " + string(b))
	if p.slow != nil {
		p.slow()
	}
	for k, o := range p.Script {
		if strings.Contains(string(b), k) {
			if k == "Start-Sleep" {
				<-ctx.Done()
			}
			return o, ctx.Err()
		}
	}
	return output{}, ctx.Err()
}

func (p *pretend) set(key, name string, v value) error {
	p.note("set " + key + " " + name)
	if p.Registry[key] == nil {
		p.Registry[key] = map[string]value{}
	}
	p.Registry[key][name] = v
	return nil
}

func (p *pretend) unset(key, name string) error {
	p.note("unset " + key + " " + name)
	delete(p.Registry[key], name)
	return nil
}

func (p *pretend) service(name string) string { return p.Services[name] }

func (p *pretend) needing(string) (all []string, err error) {
	for _, n := range p.need {
		if p.Services[n] == "running" {
			all = append(all, n)
		}
	}
	return
}

func (p *pretend) stop(_ context.Context, name string) error {
	defer p.note("stop " + name)
	if p.stub {
		return errors.New("it does not answer")
	}
	p.Services[name] = "stopped"
	return nil
}

func (p *pretend) start(ctx context.Context, name string) error {
	defer p.note("start " + name)
	if p.hangs {
		<-ctx.Done()
		return ctx.Err()
	}
	if p.dead == name {
		return errors.New("it does not answer")
	}
	p.Services[name] = "running"
	return nil
}

func (p *pretend) private(in string) (string, error) { return os.MkdirTemp(in, keptName) }
func (p *pretend) awake() func()                     { return func() {} }

func (p *pretend) folder(which string) string { return p.Folders[which] }
func (p *pretend) person() string             { return p.Person }

func (p *pretend) history(context.Context) ([]update, error) { return p.History, nil }
func (p *pretend) offered(context.Context) ([]update, error) { return p.Offered, nil }

func (p *pretend) install(_ context.Context, id string, heard func(string)) (update, error) {
	p.note("install " + id)
	heard("installing")
	for _, u := range p.Offered {
		if u.ID == id {
			if u.Result, u.When, u.Restart = 2, p.Now, true; p.fails {
				u.Result, u.Code, u.Restart = 4, 0x80070070, false
				return u, nil
			}
			p.History = append([]update{u}, p.History...)
			return u, nil
		}
	}
	return update{}, errors.New("not offered")
}

func (p *pretend) reach(context.Context) (bool, string) { return p.Names, p.Web }
