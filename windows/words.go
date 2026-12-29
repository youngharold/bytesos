package windows

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Words says a report in sentences, what is wrong first. The clock of an old computer is
// often wrong, so now comes from whoever knows better.
func (r Report) Words(now time.Time) (all []string) {
	say := func(f string, a ...any) { all = append(all, fmt.Sprintf(f, a...)) }
	troubles := slices.Clone(r.Troubles)
	if len(troubles) > 0 && troubles[0].Rank == dying {
		say("A disk has said itself that it will fail soon, the last time on %s. Save what is important on it before you do anything else.", day(troubles[0].Last))
		troubles = troubles[1:]
	}
	if r.Headless {
		say("The very first sector of this Windows cannot be read or makes no sense, and without it Windows does not start. I have read all of this with the spare one that Windows keeps at the end. A disk that loses sectors may be dying, so save what is important on it first.")
	}
	if n := len(r.Crashes); n > 0 {
		c := r.Crashes[0]
		what := fmt.Sprintf("It has stopped with a blue screen, the last time on %s: %s.", day(c.When), c.What)
		if r.Stops > 1 {
			what = fmt.Sprintf("It has stopped with a blue screen %d times that I can see. The last one was on %s: %s.", r.Stops, day(c.When), c.What)
		}
		if c.Look != "" {
			what += " Look first at " + c.Look + "."
		}
		var before []string
		for _, c := range r.Crashes[1:min(n, 5)] {
			before = append(before, c.What+" ("+day(c.When)+")")
		}
		if len(before) > 0 {
			what += " Before that: " + strings.Join(before, "; ") + "."
		}
		say("%s", what)
	}
	if len(troubles) > 0 {
		var list []string
		for _, t := range troubles {
			times := "once"
			if t.Times > 1 {
				times = fmt.Sprint(t.Times, " times")
			}
			list = append(list, t.What+" ("+times+")")
		}
		what := fmt.Sprintf("In its last 30 days, until %s: %s.", day(r.Newest), strings.Join(list, ", "))
		if troubles[0].Rank <= ofDisks {
			what += " A disk can also be a USB stick that was plugged in then."
		}
		say("%s", what)
	}
	if r.Check {
		say("It wants to check its disk when it starts the next time.")
	}
	if r.Free >= 0 && r.Size > 0 && r.Free < r.Size/10 && r.Free < 20e9 {
		say("Its disk is nearly full: only %s of %s are free. Windows gets slow then, and updates can fail.", size(r.Free), size(r.Size))
	} else if r.Free >= 0 && r.Size > 0 {
		say("%s of %s are free.", size(r.Free), size(r.Size))
	}
	switch newer := strings.HasPrefix(r.Name, "Windows 11"); {
	case r.Supported.IsZero():
	case now.Before(r.Supported.AddDate(0, 0, 1)):
		say("It gets updates until %s.", day(r.Supported))
	case r.Longer:
		say("Its last update for everybody was on %s. After that day it gets them only if somebody has signed up for longer support.", day(r.Supported))
	case newer:
		say("This version got its last update on %s, and new holes in it stay open. A newer version of Windows 11 gets updates again.", day(r.Supported))
	default:
		say("Its last ordinary update was on %s. New holes in it stay open since then.", day(r.Supported))
	}
	if r.Asleep {
		say("It was not switched off completely but put to sleep, as Windows often does. Start it once and choose Restart there before anything on its disk is changed.")
	}
	if len(r.Starts) > 0 {
		say("These programs start by themselves for everybody who uses it: \"%s\". Those that only one person has chosen are not in this list.", strings.Join(r.Starts, "\", \""))
	}
	if !r.Installed.IsZero() {
		say("This version of it was installed on %s.", day(r.Installed))
	}
	if r.Behind {
		say("The newest changes to its settings are missing here, because Windows had not put them in their place yet.")
	}
	for _, u := range r.Unread {
		say("I could not read %s.", plain(u, 200))
	}
	return
}

// Title is its name with the number of its version
func (r Report) Title() string {
	if r.Build == "" {
		return r.Name
	}
	return r.Name + ", build " + r.Build
}

func day(t time.Time) string { return t.Format("January 2, 2006") }

// Amount says so many bytes in words
func Amount(n int64) string { return size(n) }

func size(n int64) string {
	if 0 < n && n < 1000 {
		return "less than 1 KB"
	} else if 0 < n && n < 1e6 {
		return fmt.Sprintf("%d KB", n/1000)
	} else if n < 1e9 {
		return fmt.Sprintf("%d MB", n/1e6)
	} else if n < 10e9 {
		return fmt.Sprintf("%.1f GB", float64(n)/1e9)
	}
	return fmt.Sprintf("%.0f GB", float64(n)/1e9)
}
