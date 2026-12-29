package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"

	"bytesos/ai"
)

// A stick can carry a small AI model, so that an old computer answers questions
// without another computer and without the internet. The model lies behind the
// partition, where other systems see nothing: a list first, then the files as
// plain bytes. The start menu knows the sum of the list, the list knows the sums
// of the files. tools/make-stick.sh writes it.

const (
	loadMark = "plug.ai=" // MB of the model, a colon, and the sum of the list
	loadRoom = 64 << 10   // of the list
)

var errNotOurs = errors.New("not a drive of BytesOS")

type piece struct {
	At   int64  `json:"at"`
	Size int64  `json:"size"`
	Sum  string `json:"sum"`
}

// load is the list: "model", and the program for each kind of processor
type load map[string]piece

// carriesAI reads the line of the start menu
func carriesAI(line string) (mb int, sum string) {
	for _, w := range strings.Fields(line) {
		if w, ok := strings.CutPrefix(w, loadMark); ok {
			size, s, _ := strings.Cut(w, ":")
			if n, err := strconv.Atoi(size); err == nil && n > 0 && n < mostPart>>20 && goodSum.MatchString(s) {
				return n, s
			}
		}
	}
	return 0, ""
}

// loadOn reads the list on a drive, and takes only the one that the start menu knows
func loadOn(f io.ReaderAt, sum string) (load, error) {
	first := make([]byte, sector)
	if _, err := f.ReadAt(first, 0); err != nil {
		return nil, errNotOurs
	}
	parts, err := partitions(first)
	if err != nil || len(parts) != 1 || parts[0].from != firstPart || parts[0].sectors < 1 {
		return nil, errNotOurs
	}
	b := make([]byte, loadRoom)
	if _, err := f.ReadAt(b, ((parts[0].from+parts[0].sectors)*sector+1<<20-1)>>20<<20); err != nil {
		return nil, errNotOurs
	}
	return listOf(b, sum)
}

// listOf reads such a list
func listOf(b []byte, sum string) (load, error) {
	if s := sha256.Sum256(b); len(b) < 4 || hex.EncodeToString(s[:]) != sum {
		return nil, errNotOurs
	}
	n := binary.LittleEndian.Uint32(b)
	if int64(n) > int64(len(b))-4 {
		return nil, errors.New("the list of the AI on the drive is damaged")
	}
	var l load
	if err := json.Unmarshal(b[4:4+n], &l); err != nil {
		return nil, fmt.Errorf("the list of the AI on the drive: %w", err)
	}
	for name, p := range l {
		if p.At < 1<<20 || p.Size < 1 || p.Size > mostPart || !goodSum.MatchString(p.Sum) {
			return nil, fmt.Errorf("the list of the AI on the drive: %s", plainWord(name))
		}
	}
	return l, nil
}

// job is what this computer can do with it, and the files that it needs
func (l load) job(cpuinfo string, cores, memoryMB int) (j Job, need []piece, err error) {
	v, err := ai.Version(cpuinfo)
	if err != nil {
		return j, nil, err
	}
	model, program := l["model"], l[v]
	older := v == ai.New && program.Size == 0 // a newer processor can do with the older program
	if older {
		v, program = ai.Old, l[ai.Old]
	}
	if model.Size == 0 || program.Size == 0 {
		return j, nil, errors.New("there is no AI program for this kind of processor")
	}
	own, err := ai.Memory(int(model.Size>>20), memoryMB)
	if err != nil {
		return j, nil, err
	}
	j = Job{Files: map[string]string{ai.Program: program.Sum, ai.Model: model.Sum}, Run: ai.Run(cores), MemoryMB: own, Percent: 100, Again: true}
	need = []piece{program, model}
	if w := l["wishes"]; w.Size > 0 {
		j.Files[ai.Wishes], need = w.Sum, append(need, w)
	}
	if older {
		j.Files[ai.Other(v)] = program.Sum // so that the next computer hears which one it is
	}
	for _, other := range []string{ai.Old, ai.New} { // for the next computer, see give.go
		if p := l[other]; other != v && p.Size > 0 {
			j.Files[ai.Other(other)], need = p.Sum, append(need, p)
		}
	}
	return j, need, nil
}

// passOn is the list for the next computer, when this one starts it over the cable: of
// the AI that works here. version is the kind of processor that its program is for
func passOn(j Job, version string, size func(sum string) int64) (text []byte, modelMB int64, need []piece) {
	l := load{}
	add := func(as, file string) {
		if sum := j.Files[file]; goodSum.MatchString(sum) {
			if n := size(sum); n > 0 && n <= mostPart {
				l[as] = piece{At: 1 << 20, Size: n, Sum: sum} // there everything goes by its sum
			}
		}
	}
	for _, v := range []string{ai.Old, ai.New} {
		add(v, ai.Other(v))
	}
	add(version, ai.Program)
	add("model", ai.Model)
	add("wishes", ai.Wishes)
	if l["model"].Size == 0 || l[version].Size == 0 {
		return nil, 0, nil
	}
	for _, name := range slices.Sorted(maps.Keys(l)) {
		need = append(need, l[name])
	}
	text, _ = json.Marshal(l)
	return text, l["model"].Size >> 20, need
}

// spare are the files that the AI can do without here, the least needed first
var spare = []string{ai.Other(ai.Old), ai.Other(ai.New), ai.Wishes}

// bring gets the files of a job. Each time that fails, it leaves out one that the job can do
// without, and tries again.
func (j *Job) bring(spare []string, need []piece, get func(need []piece) error, log func(string, ...any)) error {
	err := get(need)
	for _, name := range spare {
		sum, has := j.Files[name]
		if err == nil {
			break
		}
		if !has || sum == j.Files[ai.Program] {
			continue
		}
		log("%s stays away: %v", name, err)
		delete(j.Files, name)
		need = slices.DeleteFunc(slices.Clone(need), func(p piece) bool { return p.Sum == sum })
		err = get(need)
	}
	return err
}

// brain says how far the AI of the stick is on its way into the memory

type brain struct {
	mu   sync.Mutex
	busy bool
	part int // in percent
	why  string
}

func (b *brain) begin() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.busy {
		return false
	}
	b.busy, b.part, b.why = true, 0, ""
	return true
}

func (b *brain) works() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.busy
}

func (b *brain) end(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.busy = false; err != nil {
		b.why = err.Error()
	}
}

// at notes the percentage and says whether it has changed
func (b *brain) at(part int) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	changed := b.part != part
	b.part = part
	return changed
}

// says is the line for the screen, and whether somebody can wake it now. mb is the
// size of the model on the drive. far: it is on the computer that has started this one.
func (b *brain) says(mb int, far bool, cpuinfo string, memoryMB int, works []string) (line string, wakes bool) {
	if mb == 0 || slices.Contains(works, aiName) {
		return "", false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.busy {
		if far {
			return fmt.Sprintf("It comes over the cable, %d %%", b.part), false
		}
		return fmt.Sprintf("It comes from the drive, %d %%", b.part), false
	}
	if _, err := ai.Version(cpuinfo); err != nil {
		return "This processor is too old for the AI", false
	}
	if _, err := ai.Memory(mb, memoryMB); err != nil {
		return "Too little memory for the AI", false
	}
	if b.why != "" {
		return capital(b.why), true
	}
	if far {
		return "The other computer has it. This brings it here", true
	}
	return "It is on the drive. This brings it here", true
}
