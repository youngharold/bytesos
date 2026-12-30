package main

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
	"unicode"
)

// ahead says how much has to be added to the clock of this computer to get the time on the
// wall there. Windows keeps that clock on the time of the place, others keep it on the time
// of Greenwich, and with an empty battery it is years behind. All of it is one number, and
// the clock itself stays as it is, because Windows may come back.
func ahead(said string, now time.Time) (time.Duration, error) {
	t, err := time.Parse(time.RFC3339, said)
	if err != nil {
		return 0, errors.New("that is no time")
	}
	_, east := t.Zone()
	if t.Before(born()) || t.After(born().AddDate(20, 0, 0)) || east < -15*3600 || east > 15*3600 {
		return 0, errors.New("that cannot be the time")
	}
	return (t.Sub(now) + time.Duration(east)*time.Second).Round(time.Second), nil
}

// tag is what somebody calls this computer, how far its clock is behind the one on the
// wall, and into which direction somebody has turned the picture: one more than the quarters.
// It lies behind the Wi-Fi and the stronger AI, in a place of its own like those: the
// first system on a disk may be older than this and would forget it, see wifi.go.
type tag struct {
	Name  string `json:"name,omitempty"`
	Clock string `json:"clock,omitempty"`
	Turn  int    `json:"turn,omitempty"`
}

// nextTurn is where the picture goes when somebody wants to turn it: to one side, to the
// other, and only then on its head. So every direction comes back.
func nextTurn(quarters int) int { return [...]int{1, 3, 0, 2}[quarters&3] }

var tagMark = []byte("BytesOS tag 1\n\x00\x00")

func tagRecord(keep int64) record { return record{keep + 8*place, place, tagMark} }

type keptTag struct {
	Of string `json:"of"`
	tag
}

func putTag(d disk, keep int64, own Own, t tag) error {
	return tagRecord(keep).put(d, keptTag{own.mark(), t})
}

func getTag(d io.ReaderAt, keep int64, own Own) (tag, error) {
	var k keptTag
	if found, err := tagRecord(keep).get(d, &k); err != nil || !found || k.Of != own.mark() {
		return tag{}, err
	}
	k.Name = aLabel(k.Name)
	return k.tag, nil
}

// ahead is the number on the disk. A clock that shows a time before this system was made
// has lost it, and starts somewhere else after every rest. Then only home knows the time.
func (t tag) ahead(now time.Time) (time.Duration, bool) {
	a, err := time.ParseDuration(t.Clock)
	return a, err == nil && now.After(born())
}

// unnamed takes the names out of a report that may travel further than to its home
func unnamed(report []byte) []byte {
	var all map[string]json.RawMessage
	if json.Unmarshal(report, &all) != nil || all["called"] == nil && all["pool_missing"] == nil {
		return report
	}
	delete(all, "called")
	delete(all, "pool_missing")
	b, _ := json.MarshalIndent(all, "", " ")
	return b
}

// farApart are two of them when somebody would see it on the wall
func farApart(a, b time.Duration) bool { return (a - b).Abs() > 90*time.Second }

// aLabel is what somebody calls this computer, made fit for a screen
func aLabel(s string) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		} else if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))), " ")
	if r := []rune(s); len(r) > 40 {
		s = strings.TrimSpace(string(r[:40]))
	}
	return s
}
