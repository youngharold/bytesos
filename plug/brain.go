package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	if s := sha256.Sum256(b); hex.EncodeToString(s[:]) != sum {
		return nil, errNotOurs
	}
	n := binary.LittleEndian.Uint32(b)
	if n > loadRoom-4 {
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
	if model.Size == 0 || program.Size == 0 {
		return j, nil, errors.New("the drive has no AI for this kind of processor")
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
	return j, need, nil
}

// brain says how far the AI of the stick is on its way into the memory
// bring gets the files of a job. When that fails, it leaves out the one that the job can do
// without, and tries once more.
func (j *Job) bring(spare string, need []piece, get func(need []piece) error, log func(string, ...any)) ([]piece, error) {
	err := get(need)
	sum, has := j.Files[spare]
	if err == nil || !has {
		return need, err
	}
	log("%s stays away: %v", spare, err)
	delete(j.Files, spare)
	need = slices.DeleteFunc(slices.Clone(need), func(p piece) bool { return p.Sum == sum })
	return need, get(need)
}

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
// size of the model on the drive.
func (b *brain) says(mb int, cpuinfo string, memoryMB int, works []string) (line string, wakes bool) {
	if mb == 0 || slices.Contains(works, aiName) {
		return "", false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.busy {
		return fmt.Sprintf("It comes from the drive, %d %%", b.part), false
	}
	if _, err := ai.Version(cpuinfo); err != nil {
		return "This processor is too old for the AI on the drive", false
	}
	if _, err := ai.Memory(mb, memoryMB); err != nil {
		return "Too little memory for the AI on the drive", false
	}
	if b.why != "" {
		return capital(b.why), true
	}
	return "It is on the drive. This brings it here", true
}
