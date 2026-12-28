package link

import (
	"fmt"
	"strings"
	"time"
)

// Report is the whole visit in words, for the owner of the computer. The helper
// can leave it there, and the phone shows the same. Lines that are only for the
// phone's screen are not in it.
func Report(at time.Time, found []Found, done []Done) string {
	var b strings.Builder
	fmt.Fprintf(&b, "BytesOS looked at this computer on %s.\n", at.Format("January 2, 2006, 15:04"))
	part := func(title string, all []string) {
		if len(all) > 0 {
			fmt.Fprintf(&b, "\n%s\n", title)
			for _, l := range all {
				fmt.Fprintf(&b, "  %s\n", l)
			}
		}
	}
	var wrong, fine, did, not []string
	for _, f := range found {
		switch f.State {
		case Good:
			fine = append(fine, f.What)
		default:
			for _, l := range f.Lines {
				wrong = append(wrong, f.What+": "+l)
			}
		}
	}
	for _, d := range done {
		to := &did
		if d.State == Bad {
			to = &not
		}
		for i, l := range d.Lines {
			if i == 0 {
				l = fmt.Sprintf("%d. %s: %s", d.Record, d.Name, l)
			} else {
				l = "   " + l
			}
			*to = append(*to, l)
		}
		if d.Script != "" {
			*to = append(*to, map[bool]string{true: "   This script has run:", false: "   It was about this script:"}[d.Ran])
			for _, l := range strings.Split(d.Script, "\n") {
				*to = append(*to, "   | "+l)
			}
		}
		if d.Output != "" {
			*to = append(*to, "   It said:")
			for _, l := range strings.Split(d.Output, "\n") {
				*to = append(*to, "   > "+l)
			}
		}
		if (d.State != Bad || d.Ran) && d.Back != "" { // half a script may need it most
			*to = append(*to, "   Way back: "+d.Back)
		}
		if d.Restart {
			*to = append(*to, "   Please restart the computer.")
		}
	}
	part("What I found", wrong)
	part("What I did", did)
	part("What did not work", not)
	if len(fine) > 0 {
		part("In order", []string{strings.Join(fine, ", ")})
	}
	if len(done) == 0 { // what did not work may still have changed something
		b.WriteString("\nNothing on this computer was changed.\n")
	}
	return b.String()
}
