package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

// computer is everything the helper asks of Windows. The real one is in
// computer_windows.go. The pretended one, for tests, is in pretend.go. Nothing
// here takes a word from the phone as it came: queries, names of programs and
// places in the registry are all written in this program.
type computer interface {
	// ask is a question to WMI, which answers in every language of Windows with
	// the same names and numbers
	ask(ctx context.Context, space, query string) ([]row, error)
	// tell calls a method of WMI
	tell(ctx context.Context, space, object, method string, in row) (row, error)
	// run starts one of the programs of Windows named in programs, and only those
	run(ctx context.Context, heard func(string), program string, arg ...string) (output, error)
	// script runs begin.ps1 in dir with PowerShell, and ends it with all that it has
	// started when ctx ends. What it has said until then is in output also after an
	// error. home is the folder of the person at the screen, if there is one.
	script(ctx context.Context, dir, home string) (output, error)

	values(key string) map[string]value // of the registry, nil if there is no such key
	keys(key string) []string           // the keys below it
	set(key, name string, v value) error
	unset(key, name string) error

	service(name string) string               // "running", "stopped", "moving" or "" for none
	needing(service string) ([]string, error) // the running services that need this one, in the order to stop them
	stop(ctx context.Context, service string) error
	start(ctx context.Context, service string) error

	private(in string) (string, error) // a new folder that only administrators can open
	awake() (rest func())              // the computer does not fall asleep until rest is called

	folder(which string) string // see the names in computer_windows.go, "" for none
	home() string               // the folder of that person
	person() string             // the number (SID) of whoever sits at the screen

	history(ctx context.Context) ([]update, error) // the last updates, newest first
	offered(ctx context.Context) ([]update, error) // what Windows wants to install
	install(ctx context.Context, id string, heard func(string)) (update, error)

	reach(ctx context.Context) (names bool, web string) // "yes", "other" for a sign-in page, "no"
}

// update is one update of Windows, from the past or offered now
type update struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	When    time.Time `json:"when"`
	Result  int       `json:"result"` // 2 good, 3 with errors, 4 failed, 5 stopped
	Code    uint32    `json:"code"`
	MB      int       `json:"mb"`
	Terms   bool      `json:"terms"` // its owner has to accept terms first
	Asks    bool      `json:"asks"`  // it may ask something on the screen
	Restart bool      `json:"restart"`
}

type output struct {
	Text string `json:"text"`
	Code uint32 `json:"code"`

	Errors bool `json:"errors"` // of a script: it has written something as an error
}

// value is one value of the registry
type value struct {
	Kind uint32 `json:"kind"` // 1 text, 2 text with names in it, 3 bytes, 4 number
	Data []byte `json:"data"`
}

func (v value) text() string {
	if v.Kind != 1 && v.Kind != 2 {
		return ""
	}
	u := make([]uint16, len(v.Data)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(v.Data[2*i:])
	}
	return strings.TrimRight(string(utf16.Decode(u)), "\x00")
}

// known says whether set can write this value back as it was
func (v value) known() bool { return v.Kind == 3 || v.Kind == 4 && len(v.Data) == 4 }

func (v value) number() int {
	if v.Kind != 4 || len(v.Data) != 4 {
		return 0
	}
	return int(binary.LittleEndian.Uint32(v.Data))
}

func number(n uint32) value { return value{4, binary.LittleEndian.AppendUint32(nil, n)} }

// row is one answer of WMI
type row map[string]any

func (r row) text(k string) string {
	switch v := r[k].(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(v)
	default:
		return fmt.Sprint(v)
	}
}

// number: large numbers come as text
func (r row) number(k string) int64 {
	switch v := r[k].(type) {
	case int64:
		return v
	case float64:
		return int64(v)
	case bool:
		if v {
			return 1
		}
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		return n
	}
	return 0
}

func (r row) has(k string) bool { return r[k] != nil }

func (r row) yes(k string) bool { return r.number(k) != 0 }

func (r row) list(k string) (all []string) {
	l, _ := r[k].([]any)
	for _, v := range l {
		all = append(all, row{"": v}.text(""))
	}
	return
}

// time reads the form of WMI: 20261228150100.000000+060, the last part in minutes
func (r row) time(k string) time.Time {
	s := r.text(k)
	if len(s) != 25 {
		return time.Time{}
	}
	t, err := time.Parse("20060102150405", s[:14])
	if err != nil {
		return time.Time{}
	}
	m, err := strconv.Atoi(s[21:])
	if err != nil {
		return time.Time{}
	}
	return t.Add(-time.Duration(m) * time.Minute)
}

func many(n int, one, more string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, more)
}

func size(b int64) string {
	switch g := float64(b) / (1 << 30); {
	case g >= 10:
		return fmt.Sprintf("%.0f GB", g)
	case g >= 1:
		return fmt.Sprintf("%.1f GB", g)
	default:
		return fmt.Sprintf("%d MB", (b+1<<19)>>20)
	}
}

func ago(t, now time.Time) string {
	switch d := now.Sub(t); {
	case t.IsZero():
		return "at an unknown time"
	case d < 2*time.Hour:
		return "just now"
	case d < 48*time.Hour:
		return fmt.Sprintf("%d hours ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%d days ago", int(d.Hours()/24))
	}
}
