// SPDX-License-Identifier: GPL-2.0-only

// Package programs runs small programs that an AI has written for somebody. Such a program is
// a text in Starlark, a small Python without files, network or any other way out. It never
// draws. It only says what stands on its page, and hears what somebody pressed.
//
// A program does not run while nobody touches it. Each step is one call: the text and what the
// program remembers go in, what it remembers now and its page come out. So one that is open
// all day costs nothing, and one that hangs or eats memory loses only this step.
package programs

import (
	"encoding/json"
	"time"
)

// MostText is how many bytes a program can have
const MostText = 32 << 10

// MostState is how many bytes it may remember
const MostState = 64 << 10

// Step is one call
type Step struct {
	Text  string          `json:"text"`
	State json.RawMessage `json:"state,omitempty"` // nothing: the program begins
	Do    string          `json:"do,omitempty"`    // tap or time, or nothing: only show the page. Or change: the text is a new one
	ID    string          `json:"id,omitempty"`    // what was pressed
	Said  string          `json:"said,omitempty"`  // and what was typed there
	Now   time.Time       `json:"now"`
	Seed  uint64          `json:"seed"`
}

// Shown is what comes out
type Shown struct {
	State json.RawMessage `json:"state,omitempty"`
	Page  []Line          `json:"page,omitempty"`
	Every float64         `json:"every,omitempty"` // seconds until it wants to know the time again
	Error string          `json:"error,omitempty"`
	Ours  bool            `json:"ours,omitempty"` // the mistake is not the program's
}

// Line is one line of the page
type Line struct {
	Kind  string  `json:"kind"` // title, big, text, row, field, bar, grid
	Text  string  `json:"text,omitempty"`
	Side  string  `json:"side,omitempty"` // on the right
	ID    string  `json:"id,omitempty"`   // it can be pressed
	Part  float64 `json:"part,omitempty"`
	Wide  int     `json:"wide,omitempty"` // cells beside each other
	Cells []Cell  `json:"cells,omitempty"`
}

type Cell struct {
	Text string `json:"text"`
	ID   string `json:"id,omitempty"`
}
