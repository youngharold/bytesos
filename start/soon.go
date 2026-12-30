// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
)

// A small model on an old computer needs a minute or more for an answer. So its words come to the
// screen as it finds them, and before that the screen says how much of the question it has read.

// tells gets what has been said so far, or how many percent of the question have been read
type tells func(said string, read int)

// soon is that, for the question that is being answered now
type soon struct {
	since time.Time // when that question was asked
	said  string
	read  int
}

const (
	mostLine  = 256 << 10 // of an answer that comes in pieces
	tellEvery = 400 * time.Millisecond
)

var errBroken = errors.New("the answer broke off")

// wordByWord puts an answer together that comes in pieces. An answer that breaks off after some
// words is still worth reading, and its end says so.
func wordByWord(body io.Reader, tell tells) (string, error) {
	var all strings.Builder
	lines := bufio.NewScanner(body)
	lines.Buffer(make([]byte, 0, 4<<10), mostLine)
	ended := false
	for !ended && lines.Scan() {
		b, ok := strings.CutPrefix(lines.Text(), "data:")
		if !ok {
			continue
		}
		if b = strings.TrimSpace(b); b == "[DONE]" {
			break
		}
		var piece struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
				End string `json:"finish_reason"`
			} `json:"choices"`
			Reads *struct {
				Total int `json:"total"`
				Known int `json:"cache"`
				Done  int `json:"processed"`
			} `json:"prompt_progress"`
			Error json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal([]byte(b), &piece); err != nil && all.Len() > 0 {
			break // it was cut in the middle of a word
		} else if err != nil {
			return "", err
		}
		if len(piece.Error) > 0 && string(piece.Error) != "null" {
			return "", errors.New("the model could not go on")
		}
		if r := piece.Reads; r != nil && all.Len() == 0 && r.Total > r.Known {
			tell("", min(max((r.Done-r.Known)*100/(r.Total-r.Known), 0), 100))
		}
		if len(piece.Choices) > 0 {
			ended = piece.Choices[0].End != ""
			if t := piece.Choices[0].Delta.Content; t != "" {
				all.WriteString(t)
				tell(all.String(), 100)
			}
		}
	}
	said := strings.TrimSpace(all.String())
	if said == "" {
		if err := lines.Err(); err != nil {
			return "", err
		}
		return "", errors.New("the answer is empty")
	}
	if !ended {
		said += "… (" + errBroken.Error() + ")"
	}
	return said, nil
}

// nowAndThen: drawing costs power, and an old computer needs its processor for the next word
func nowAndThen(every time.Duration, tell tells) tells {
	var last time.Time
	return func(said string, read int) {
		if time.Since(last) >= every {
			last = time.Now()
			tell(said, read)
		}
	}
}

// listens brings it to the screen, as long as that question waits for its answer
func (s *Screen) listens(every time.Duration) tells {
	later, began := s.later(), s.asking
	return nowAndThen(every, func(said string, read int) {
		select {
		case later <- func(s *Screen) {
			if !began.IsZero() && s.asking.Equal(began) { // the same words can be asked twice, and of two computers
				s.soon = soon{s.asking, said, read}
			}
		}:
		default: // the next piece has all that was in this one
		}
	})
}

// soFar is what the screen shows while somebody waits
func (s *Screen) soFar() (said string, read int) {
	if s.asking.IsZero() || !s.soon.since.Equal(s.asking) {
		return "", 0
	}
	if t := strings.TrimSpace(onlyWords(s.soon.said)); t != "" {
		return t + " …", 100
	}
	return "", s.soon.read
}
