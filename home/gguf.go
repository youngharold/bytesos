// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
)

// shape is what the beginning of a model file says about its layers
type shape struct {
	size   int64   // of the whole file
	layers []int64 // the bytes of each one
	state  []int64 // what each one keeps for one word piece of a talk
}

const (
	mostHeader = 256 << 20 // of the file, before its weights begin. The largest I know has 20 MB
	mostLayers = 1000
	mostThings = 1 << 20 // tensors, or lines about the model
)

var errHeader = errors.New("the beginning of this file is damaged")

// header reads numbers and words, and keeps the first thing that went wrong
type header struct {
	r    *bufio.Reader
	most io.LimitedReader
	err  error
}

func (h *header) bytes(n uint64) []byte { // only for a few of them
	if h.err != nil || n > 1<<16 {
		h.fail()
		return nil
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(h.r, b); err != nil {
		h.fail()
		return nil
	}
	return b
}

func (h *header) fail() { h.err = errHeader }

func (h *header) number(size uint64) (n uint64) {
	for i, b := range h.bytes(size) {
		n |= uint64(b) << (8 * i)
	}
	return
}

func (h *header) word() string { return string(h.bytes(h.number(8))) }

// skip goes on without looking. A file may claim any length, so nothing is made for it
func (h *header) skip(n uint64) {
	if h.err != nil || n > mostHeader {
		h.fail()
	} else if _, err := h.r.Discard(int(n)); err != nil {
		h.fail()
	}
}

// The kinds of values, and how long those are that always have the same length
const (
	aWord = 8
	aList = 9
)

var valueSize = map[uint64]uint64{0: 1, 1: 1, 2: 2, 3: 2, 4: 4, 5: 4, 6: 4, 7: 1, 10: 8, 11: 8, 12: 8}

// value reads one of them. Only whole numbers and words come back, the numbers of a list too
func (h *header) value(kind uint64) (word string, numbers []uint64) {
	size := valueSize[kind]
	switch {
	case kind == aWord:
		n := h.number(8)
		if n <= 256 {
			return string(h.bytes(n)), nil
		}
		h.skip(n) // a pattern for talks, a licence
	case kind == aList:
		of, n := h.number(4), h.number(8)
		switch size := valueSize[of]; {
		case of == aWord:
			for ; n > 0 && h.err == nil; n-- {
				h.skip(h.number(8))
			}
		case size == 0 || n > mostHeader:
			h.fail()
		case n <= mostLayers && of != 6 && of != 12:
			for ; n > 0 && h.err == nil; n-- {
				numbers = append(numbers, h.number(size))
			}
		default:
			h.skip(n * size)
		}
	case size == 0:
		h.fail()
	case kind == 6 || kind == 12:
		h.skip(size)
	default:
		numbers = []uint64{h.number(size)}
	}
	return
}

// shapeOf reads how large the layers of a model are, see the description of the format in
// ggml/docs/gguf.md of llama.cpp. The file may come from anywhere, so no number in it is believed.
func shapeOf(file string) (s shape, err error) {
	f, err := os.Open(file)
	if err != nil {
		return s, err
	}
	defer f.Close()
	i, err := f.Stat()
	if err != nil {
		return s, err
	}
	if !i.Mode().IsRegular() {
		return s, errors.New(file + " is no file")
	}
	return shapeFrom(f, i.Size())
}

func shapeFrom(r io.Reader, size int64) (s shape, err error) {
	h := &header{most: io.LimitedReader{R: r, N: min(size, mostHeader)}}
	h.r = bufio.NewReaderSize(&h.most, 1<<16)
	if string(h.bytes(4)) != "GGUF" {
		return s, errors.New("this is no model in the format GGUF")
	}
	if v := h.number(4); v != 2 && v != 3 {
		return s, fmt.Errorf("this GGUF has the version %d, and I know 2 and 3", v)
	}
	tensors, lines := h.number(8), h.number(8)
	if tensors > mostThings || lines > mostThings {
		return s, errHeader
	}
	words, numbers := map[string]string{}, map[string][]uint64{}
	for ; lines > 0 && h.err == nil; lines-- {
		k := h.word()
		w, n := h.value(h.number(4))
		if len(words)+len(numbers) < 4096 {
			if words[k] = w; n != nil {
				numbers[k] = n
			}
		}
	}
	one := func(name string, other uint64) uint64 {
		if n := numbers[name]; len(n) == 1 {
			return n[0]
		}
		return other
	}
	if one("split.count", 1) > 1 {
		return s, errors.New("this model is in several files. It has to be one")
	}
	type tensor struct {
		layer int
		at    int64
	}
	var all []tensor
	kind := words["general.architecture"] + "."
	count := one(kind+"block_count", 0)
	for ; tensors > 0 && h.err == nil; tensors-- {
		name, dims := h.word(), h.number(4)
		if dims > 4 {
			return s, errHeader
		}
		h.skip(8*dims + 4) // how long it is one can see from where the next one begins
		t := tensor{-1, int64(h.number(8))}
		if rest, ok := strings.CutPrefix(name, "blk."); ok {
			n, _, _ := strings.Cut(rest, ".")
			if t.layer, err = strconv.Atoi(n); err != nil || t.layer < 0 || uint64(t.layer) >= count {
				return s, errHeader
			}
		}
		all = append(all, t)
	}
	if h.err != nil {
		return s, h.err
	}
	if count == 0 || count > mostLayers || len(all) == 0 {
		return s, errors.New("this file does not say how many layers it has")
	}
	// The weights begin at the next even place after all of that
	read, even := min(size, mostHeader)-h.most.N-int64(h.r.Buffered()), int64(one("general.alignment", 32))
	if even < 1 || even > 1<<20 {
		return s, errHeader
	}
	room := size - (read+even-1)/even*even
	slices.SortFunc(all, func(a, b tensor) int { return int(min(1, max(-1, a.at-b.at))) })
	s = shape{size, make([]int64, count), make([]int64, count)}
	for i, t := range all {
		end := room
		if i+1 < len(all) {
			end = all[i+1].at
		}
		if t.at < 0 || end < t.at || end > room {
			return s, errors.New("this file is not complete")
		}
		if t.layer >= 0 {
			s.layers[t.layer] += end - t.at
		}
	}
	// What a layer keeps for each word piece: a key and a value for each head, as numbers of 2 bytes
	heads, wide := one(kind+"attention.head_count", 0), one(kind+"embedding_length", 0)
	if l := numbers[kind+"attention.head_count"]; len(l) > 1 {
		heads = slices.Max(l)
	}
	if heads == 0 || heads > 1<<16 || wide == 0 || wide > 1<<24 {
		return s, errors.New("this file does not say how much its layers have to remember")
	}
	each := one(kind+"attention.key_length", wide/heads) + one(kind+"attention.value_length", wide/heads)
	keeps := numbers[kind+"attention.head_count_kv"]
	for i := range s.state {
		n := heads
		if len(keeps) == 1 {
			n = keeps[0]
		} else if i < len(keeps) {
			n = keeps[i]
		}
		if n > heads || each > 1<<24 {
			return s, errHeader
		}
		s.state[i] = int64(n * each * 2)
	}
	return s, nil
}
