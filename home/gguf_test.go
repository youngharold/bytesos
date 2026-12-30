// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// aModel writes the beginning of a model file, and zeros instead of weights
type aModel struct{ bytes.Buffer }

func (m *aModel) put(all ...any) *aModel {
	for _, a := range all {
		switch a := a.(type) {
		case string:
			binary.Write(m, binary.LittleEndian, uint64(len(a)))
			m.WriteString(a)
		default:
			binary.Write(m, binary.LittleEndian, a)
		}
	}
	return m
}

type tensorAt struct {
	name string
	at   uint64
}

// smallModel has three layers of 1000, 2000 and 3000 times 32 bytes, and 64000 bytes of other weights.
// Its layers keep 2 (heads) * (16 + 16) * 2 bytes for each word piece.
func smallModel(change func(lines *[][]any, tensors *[]tensorAt)) []byte {
	lines := [][]any{
		{"general.architecture", uint32(8), "tiny"},
		{"general.name", uint32(8), string(make([]byte, 100_000))},
		{"tiny.block_count", uint32(4), uint32(3)},
		{"tiny.embedding_length", uint32(4), uint32(64)},
		{"tiny.attention.head_count", uint32(4), uint32(4)},
		{"tiny.attention.head_count_kv", uint32(4), uint32(2)},
		{"tiny.rope.freq_base", uint32(6), float32(1)},
		{"tokenizer.ggml.tokens", uint32(9), uint32(8), uint64(3), "a", "bc", ""},
		{"tokenizer.ggml.scores", uint32(9), uint32(6), uint64(2), float32(1), float32(2)},
		{"tokenizer.ggml.many", uint32(9), uint32(4), uint64(2000), make([]uint32, 2000)},
	}
	// not in the order in which they lie there
	tensors := []tensorAt{{"output.weight", 32 * 7000}, {"blk.1.b", 32 * 2500}, {"token_embd.weight", 0}, {"blk.0.a", 32 * 1000}, {"blk.1.a", 32 * 2000}, {"blk.2.a", 32 * 4000}}
	if change != nil {
		change(&lines, &tensors)
	}
	m := new(aModel)
	m.WriteString("GGUF")
	m.put(uint32(3), uint64(len(tensors)), uint64(len(lines)))
	for _, l := range lines {
		m.put(l...)
	}
	for _, t := range tensors {
		m.put(t.name, uint32(2), uint64(5), uint64(7), uint32(0), t.at)
	}
	for m.Len()%32 != 0 {
		m.WriteByte(0)
	}
	m.Write(make([]byte, 32*8000))
	return m.Bytes()
}

func TestShape(t *testing.T) {
	read := func(b []byte) (shape, error) { return shapeFrom(bytes.NewReader(b), int64(len(b))) }
	b := smallModel(nil)
	s, err := read(b)
	if err != nil || s.size != int64(len(b)) || len(s.layers) != 3 || s.layers[0] != 32000 || s.layers[1] != 64000 || s.layers[2] != 96000 || s.state[0] != 128 || s.state[2] != 128 {
		t.Fatalf("%+v %v", s, err)
	}
	s, err = read(smallModel(func(lines *[][]any, _ *[]tensorAt) {
		*lines = append((*lines)[:5], []any{"tiny.attention.head_count_kv", uint32(9), uint32(5), uint64(3), []int32{4, 0, 1}},
			[]any{"tiny.attention.key_length", uint32(4), uint32(100)}, []any{"tiny.attention.value_length", uint32(10), uint64(28)})
	}))
	if err != nil || s.state[0] != 4*128*2 || s.state[1] != 0 || s.state[2] != 128*2 {
		t.Fatalf("each layer has its own number: %+v %v", s, err)
	}
	// Wherever it ends, and whatever one byte of it says, nothing breaks
	end := len(b) - 32*8000
	for _, n := range []int{0, 3, 4, 10, 23, 24, 40, 100_000, 101_000, end - 40, end, end + 32*7000, len(b) - 1} {
		if s, err := read(b[:n]); err == nil && n < end+32*7000 {
			t.Error("cut at", n, s)
		}
	}
	for at := range end {
		if at > 200 && at < 100_000 { // inside of the long name
			continue
		}
		for _, v := range []byte{0, 0x7f, 0xff} {
			was := b[at]
			b[at] = v
			if s, err := read(b); err == nil {
				for i := range s.layers {
					if s.layers[i] < 0 || s.layers[i] > int64(len(b)) || s.state[i] < 0 {
						t.Fatal(at, v, s)
					}
				}
			}
			b[at] = was
		}
	}
	for what, change := range map[string]func(lines *[][]any, tensors *[]tensorAt){
		"no layers":             func(l *[][]any, _ *[]tensorAt) { (*l)[2] = []any{"x", uint32(4), uint32(3)} },
		"too many":              func(l *[][]any, _ *[]tensorAt) { (*l)[2][2] = uint32(1 << 31) },
		"no heads":              func(l *[][]any, _ *[]tensorAt) { (*l)[4][2] = uint32(0) },
		"a layer too many":      func(_ *[][]any, t *[]tensorAt) { (*t)[0].name = "blk.3.a" },
		"a layer below nothing": func(_ *[][]any, t *[]tensorAt) { (*t)[0].name = "blk.-1.a" },
		"behind the end":        func(_ *[][]any, t *[]tensorAt) { (*t)[0].at = 1 << 40 },
		"before the beginning":  func(_ *[][]any, t *[]tensorAt) { (*t)[0].at = 1 << 63 },
		"a list of lists": func(l *[][]any, _ *[]tensorAt) {
			(*l)[7] = []any{"x", uint32(9), uint32(9), uint64(1), uint32(9), uint64(1)}
		},
		"an endless list": func(l *[][]any, _ *[]tensorAt) { (*l)[7] = []any{"x", uint32(9), uint32(8), uint64(1 << 62)} },
		"a long word":     func(l *[][]any, _ *[]tensorAt) { (*l)[7] = []any{"x", uint32(8), uint64(1 << 63)} },
		"several files":   func(l *[][]any, _ *[]tensorAt) { (*l)[7] = []any{"split.count", uint32(2), uint16(4)} },
		"no kind":         func(l *[][]any, _ *[]tensorAt) { (*l)[7] = []any{"x", uint32(13), uint32(0)} },
	} {
		if s, err := read(smallModel(change)); err == nil {
			t.Error(what, s)
		}
	}
}

// The small model of the phone, if it is there: BYTESOS_MODEL=….gguf
func TestShapeOfARealOne(t *testing.T) {
	file := os.Getenv("BYTESOS_MODEL")
	if file == "" {
		t.Skip("no model")
	}
	s, err := shapeOf(file)
	if err != nil {
		t.Fatal(err)
	}
	sum := int64(0)
	for i, n := range s.layers {
		if n <= 0 || s.state[i] < 0 {
			t.Error("the layer", i, "has", n, s.state[i])
		}
		sum += n
	}
	if sum >= s.size || sum < s.size/3 {
		t.Error("all layers:", sum, "of", s.size)
	}
	t.Log(filepath.Base(file), len(s.layers), "layers,", sum>>20, "of", s.size>>20, "MB, the first", s.layers[0]>>20, "MB, for each word piece", s.state)
}
