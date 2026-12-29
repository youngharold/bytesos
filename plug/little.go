package main

import (
	"errors"
	"fmt"
	"io"

	"bytesos/outside"
	"bytesos/programs/keep"
)

// Small programs that an AI has written for somebody here, see ../programs. The first
// program keeps them, and what they remember, see ../programs/keep. Each step of one runs in
// a locked room, see little_linux.go. Only the start screen of this computer shows them, and
// nothing about them leaves it by itself.

const littleRoom = 4 << 20 // on the disk, for each of the two places

// On the disk they lie behind the shelf of the jobs, written in turns into two places

var littleMark = []byte("BytesOS programs")

var (
	errSmall = errors.New("its disk is too small to keep the programs")
	errLies  = errors.New("a job lies where the programs should be. Take a job away from its disk")
)

type keptLittles struct {
	Of  string         `json:"of"`
	All []keep.Program `json:"all"`
}

func littlesAt(size, place int64) (record, error) {
	from, to := shelfOf(size, place)
	if from >= to {
		return record{}, errSmall
	}
	return record{to, littleRoom, littleMark}, nil
}

func putLittles(d disk, size, place int64, own Own, all []keep.Program) error {
	at, err := littlesAt(size, place)
	if err != nil {
		return err
	}
	// An older BytesOS did not know that this room is taken
	if k, err := keptOn(d, size, place); err != nil {
		return err
	} else {
		for _, l := range k.Parts {
			if l.At+l.Size > at.at {
				return errLies
			}
		}
	}
	for range 2 { // into both places, so that nothing is left of one that was taken away
		if err := at.put(d, keptLittles{own.mark(), all}); err != nil {
			return err
		}
	}
	return nil
}

func getLittles(d io.ReaderAt, size, place int64, own Own) ([]keep.Program, error) {
	at, err := littlesAt(size, place)
	if err != nil {
		return nil, nil
	}
	var k keptLittles
	if found, err := at.get(d, &k); err != nil || !found || k.Of != own.mark() {
		return nil, err
	}
	return keep.Good(k.All), nil
}

// mayMake asks whether this may go out. The rules are the same for everybody, so nobody has
// to read them. But everybody can.
func mayMake(ask func(question string) (answer string, gone bool), seen, text, name string, m outside.Model) bool {
	host := shown(m.Host())
	key := ""
	if m.Secret != "" {
		key = " Your key goes there too."
	}
	for {
		a, gone := ask(sheet("Shall "+short(name)+" write it?", seen,
			fmt.Sprintf("This goes to %s, for the model %s, with the rules for such programs. They are the same for everybody and say nothing about you or this computer.%s If the program has a mistake, it goes back there with that mistake, at most %d times.", host, shown(m.Model), key, keep.Tries-1),
			"Type yes and press Enter to send it. Type all to read every word of it first. Esc sends nothing."))
		switch {
		case a == escape || gone:
			return false
		case isYes(a, "yes"):
			return true
		case !isYes(a, "all"):
			continue
		}
		all := leaves(text)
		for i := 0; i < len(all); {
			a, gone := ask(maySend(name, host, m, all[i], i+1, len(all), false))
			switch {
			case a == escape || gone:
				return false
			case i < len(all)-1:
				i++
			case isYes(a, "yes"):
				return true
			default:
				i = 0
			}
		}
	}
}
