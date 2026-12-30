// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"slices"
	"strings"

	"bytesos/ai"
)

// Somebody types what they want: "nothing may get lost", "why does it take ten minutes?".
// Some of that this computer can do. The small model does not have to answer then. It only
// says which one of a few things is meant, with a single letter, and that is what it is good
// at. What comes out is an offer, a line to press. Whatever it leads to asks once more before
// it does anything that matters.

// deed is something that this computer can do for the person in front of it
type deed struct{ do, title, small string }

// offer is one of them, as long as it can be done now
func (l Look) offer(do string) (d deed, ok bool) {
	free := l.Doing == ""
	switch do {
	case "check":
		return deed{do, "Check its Windows", "It only reads, and says what is wrong"}, l.Windows && free
	case "files":
		return deed{do, "Save its files", "Onto a USB drive. Nothing on its disk is changed"}, l.Windows && free
	case "install":
		return deed{do, "Install BytesOS", "It asks before anything is erased"}, l.Room && free
	case "next":
		return deed{do, "Start another computer", "Over its network cable, without a stick"}, l.Gives && free
	case "wifi":
		return deed{do, "Join a Wi-Fi", "Choose it from a list and type its password"}, l.Air && free
	case "home":
		return deed{do, "Let a home in", "Then your other computer can work on this one"}, l.Open && free
	case "strong":
		return deed{do, "Ask " + l.Strong, "You see all of it before anything leaves this computer"}, l.Strong != ""
	case "key":
		return deed{do, "Use a stronger AI", "OpenRouter, Claude, OpenAI or Grok, with your own key"}, l.Strong == "" && l.Done && l.Code == "" && free
	case "off":
		return deed{do, "Switch it off", ""}, free
	case "restart":
		return deed{do, "Restart it", ""}, free
	}
	return deed{}, false
}

// The letters stand for these, and the last one for nothing of it. The model has never seen
// this list, so it gets examples. They were chosen on sentences that another model wrote, and
// then tried on others, see ../docs/small-models.md
var wishes = []string{"check", "files", "wifi", "install", "home", "key", "off", "restart", ""}

// wishBook is also read by ../tools/make-stick.sh, see recall
//
//go:embed wishes.txt
var wishBook string

// wish asks the model how much each of them is meant, from 0 to 1
func (a *Agent) wish(ctx context.Context, said string) (much []float64, err error) {
	said = strings.Join(strings.Fields(strings.ReplaceAll(said, "=>", " ")), " ")
	body, err := json.Marshal(map[string]any{"prompt": wishBook + said + " =>", "n_predict": 1, "temperature": 0, "n_probs": 60, "cache_prompt": true})
	if err != nil {
		return nil, err
	}
	r, err := http.NewRequestWithContext(ctx, "POST", strings.TrimSuffix(strings.TrimRight(a.URL, "/"), "/v1")+wishPath, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", "application/json")
	got, err := models.Do(r)
	if err != nil {
		return nil, err
	}
	defer got.Body.Close()
	if got.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("it answers with %d", got.StatusCode)
	}
	var out struct {
		All []struct {
			Top []struct {
				Token string   `json:"token"`
				Log   *float64 `json:"logprob"`
			} `json:"top_logprobs"`
		} `json:"completion_probabilities"`
	}
	if err := json.NewDecoder(io.LimitReader(got.Body, 1<<20)).Decode(&out); err != nil {
		return nil, err
	}
	much, sum := make([]float64, len(wishes)), 0.0
	if len(out.All) > 0 {
		for _, t := range out.All[0].Top {
			if k := strings.TrimSpace(t.Token); t.Log != nil && len(k) == 1 && k[0] >= 'A' && int(k[0]-'A') < len(wishes) {
				p := math.Exp(min(*t.Log, 0))
				much[k[0]-'A'] += p
				sum += p
			}
		}
	}
	if !(sum > 0.01) { // it speaks of something else
		return nil, errors.New("it has not chosen")
	}
	for i := range much {
		much[i] /= sum
	}
	return much, nil
}

const (
	wishPath   = "/completion"
	recallPath = "/slots/0"
)

// recall gives the model back what it remembers of the list, from the drive it came on. Then
// an old computer does not have to read it. Without that it reads it now.
func (a *Agent) recall(ctx context.Context) {
	r, err := http.NewRequestWithContext(ctx, "POST", strings.TrimSuffix(strings.TrimRight(a.URL, "/"), "/v1")+recallPath+"?action=restore", strings.NewReader(`{"filename":"`+ai.Wishes+`"}`))
	if err != nil {
		return
	}
	r.Header.Set("Content-Type", "application/json")
	if got, err := models.Do(r); err == nil {
		got.Body.Close()
		if got.StatusCode == http.StatusOK {
			return
		}
	}
	log.Print("the model reads the list of wishes itself")
	a.wish(ctx, "")
}

// offers are the one or two things that somebody seems to want and that can be done now. sure
// means that no answer in words is needed besides.
func (l Look) offers(much []float64) (all []deed, sure bool) {
	order := make([]int, len(much))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { // the most wanted first
		switch {
		case much[a] > much[b]:
			return -1
		case much[a] < much[b]:
			return 1
		}
		return 0
	})
	for place, i := range order {
		if much[i] < 0.2 || len(all) == 2 {
			break
		}
		do := wishes[i]
		if do == "key" && l.Strong != "" {
			do = "strong"
		}
		if d, ok := l.offer(do); ok {
			all = append(all, d)
			sure = sure || place == 0 && much[i] >= 0.8
		}
	}
	return
}

// still are the offers that can be done now. What the computer does may have changed since.
func (p *pc) still() (all []deed) {
	for _, d := range p.offers {
		if now, ok := p.look.offer(d.do); ok {
			all = append(all, now)
		}
	}
	return
}

// again clears the page for the next question
func (s *Screen) again() {
	s.asked, s.answer, s.far, s.badly, s.offers, s.at().shift = "", "", false, false, nil, 0
	if s.pc != nil {
		s.pc.offers, s.pc.sure = nil, false
	}
	s.once.leave()
}

// drop takes the offers away when somebody leaves them. An Enter much later is no yes to them.
func (s *Screen) drop() {
	if p := s.pc; p != nil && (len(p.offers) > 0 || p.sure) {
		if p.offers, p.sure = nil, false; s.answer == "" && s.asking.IsZero() {
			s.asked = ""
		}
	}
}
