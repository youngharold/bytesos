// SPDX-License-Identifier: GPL-2.0-only
package programs

import (
	_ "embed"
	"errors"
	"fmt"
	"math/rand/v2"
	"regexp"
	"strings"
	"time"
)

// Rules is what a language model has to know before it can write such a program
//
//go:embed rules.md
var Rules string

var fence = regexp.MustCompile("(?s)```[a-zA-Z]*\\s*\\n(.*?)```")

// Code takes the program out of an answer
func Code(answer string) (string, error) {
	if i := strings.LastIndex(answer, "</think>"); i >= 0 {
		answer = answer[i+8:]
	}
	best := ""
	for _, m := range fence.FindAllStringSubmatch(answer, -1) {
		if len(m[1]) > len(best) {
			best = m[1]
		}
	}
	if best == "" && strings.Contains(answer, "def show") {
		best = strings.ReplaceAll(answer, "```", "")
	}
	if best = strings.TrimSpace(best); best == "" {
		return "", errors.New("there is no program in the answer")
	}
	return best + "\n", nil
}

// Letter is all that a model has to read. program is the one that it has written before, with
// the first mistake in it, or without one when somebody wants to have it different.
func Letter(wish, program, mistake string) string {
	b := strings.Builder{}
	b.WriteString("What the person needs: " + wish + "\n")
	if program != "" {
		b.WriteString("\nThis program is there already:\n\n```python\n" + strings.TrimSpace(program) + "\n```\n")
		if mistake != "" {
			b.WriteString("\nIt does not work yet: " + mistake + "\nAnswer with the whole program again, repaired.\n")
		} else {
			b.WriteString("\nChange it as the person needs it now, and answer with the whole program again. What it remembers stays as it is. Only names that are missing there come from start(), and the things in its lists can lack what is new. So keep the names.\n")
		}
	}
	b.WriteString("\nThe rules:\n\n" + Rules)
	return b.String()
}

// Name is what the program calls itself in its first line, or else the first words of the wish
func Name(program, wish string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(program), "\n")
	name, ok := strings.CutPrefix(first, "#")
	if !ok {
		name = wish
	}
	name = strings.Map(func(r rune) rune {
		if r < ' ' || r > '~' || r == '"' {
			return -1
		}
		return r
	}, name)
	words := strings.Fields(name)
	name = strings.TrimRight(strings.Join(words[:min(len(words), 4)], " "), " .,:;!?")
	if len(name) > 28 {
		name = strings.TrimSpace(name[:28])
	}
	if name == "" || strings.EqualFold(name, "more") || strings.EqualFold(name, "make a new one") { // these are rows of the list itself
		return "Program"
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

// Check uses a program as somebody would who presses everything, and returns the first thing
// that goes wrong. run does one step, in a room where nothing can happen.
func Check(text string, run func(Step) Shown) error {
	at := time.Date(2026, 3, 14, 9, 41, 7, 0, time.UTC)
	luck := rand.New(rand.NewPCG(1, 2))
	first := run(Step{Text: text, Now: at})
	if first.Error != "" {
		return errors.New(first.Error)
	}
	if len(first.Page) == 0 {
		return errors.New("def show(...) returns an empty page")
	}
	typed := []string{"3", "milk", "12.50", ""}
	tried := map[string]bool{}
	for round := range 4 { // each time from the beginning, and each time another way
		now, how := first, ""
		for i := range 24 {
			s := Step{Text: text, State: now.State, Now: at.Add(time.Duration(i) * time.Second), Seed: luck.Uint64()}
			var can []Line
			for _, l := range now.Page {
				if l.ID != "" {
					can = append(can, l)
				}
				for _, c := range l.Cells {
					if c.ID != "" {
						can = append(can, Line{Kind: "grid", ID: c.ID, Text: c.Text})
					}
				}
			}
			var new []Line
			for _, l := range can {
				if !tried[l.ID] {
					new = append(new, l)
				}
			}
			if len(new) > 0 {
				can = new
			}
			switch {
			case now.Every > 0 && (len(can) == 0 || i%5 == 4):
				s.Do, how = "time", "when a moment has passed"
			case len(can) == 0:
				i = 99
			default:
				l := can[luck.IntN(len(can))]
				s.Do, s.ID, how = "tap", l.ID, fmt.Sprintf("when somebody presses %q", l.Text)
				if tried[l.ID] = true; l.Kind == "field" {
					s.Said = typed[(round+i)%len(typed)]
					how = fmt.Sprintf("when somebody types %q into %q", s.Said, l.Text)
				}
			}
			if s.Do == "" {
				break
			}
			if now = run(s); now.Error != "" {
				return fmt.Errorf("%s: %s", how, now.Error)
			}
		}
	}
	return nil
}
