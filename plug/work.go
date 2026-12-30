package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

// A computer that runs BytesOS can work for its home. Home sends a program and
// what it needs, all of it in files that are known by their sum. The program is
// locked in: it sees its own files and nothing else, no disk, no network, no
// other program. Home speaks to it through one socket in its folder, and the
// door in front of it is the same as for everything else. See docs/work.md.

// Job is what home wants to have done here.
type Job struct {
	Files    map[string]string `json:"files"` // the name in its folder, and the sum of what is in it
	Run      []string          `json:"run"`   // the first one is the program, one of the files
	MemoryMB int               `json:"memory_mb"`
	Percent  int               `json:"percent"`         // of all processors together
	Again    bool              `json:"again,omitempty"` // start it again when it ends
	Keep     bool              `json:"keep,omitempty"`  // and after a restart of the computer, see shelf.go
}

// Worker is what home hears about it.
type Worker struct {
	Name     string    `json:"name"`
	Runs     bool      `json:"runs"`
	Ready    bool      `json:"ready"` // it listens to home
	Since    time.Time `json:"since"`
	Starts   int       `json:"starts"`
	Ended    string    `json:"ended,omitempty"` // how, the last time
	MemoryMB int       `json:"memory_mb"`       // now
	Seconds  float64   `json:"processor_seconds"`
	Says     string    `json:"says,omitempty"`  // the end of what it has written
	Kept     bool      `json:"kept,omitempty"`  // it lies on the disk
	Doubt    string    `json:"doubt,omitempty"` // why that is not certain
}

var (
	goodName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,30}$`)
	goodFile = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,99}$`)
	goodSum  = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

const (
	mostWorkers  = 8
	mostFiles    = 64
	mostPart     = 64 << 30
	mostSays     = 16 << 10
	mostQuestion = 64 << 10
	mostAnswer   = 160 // pieces of words
	spareMB      = 160 // for the system itself
)

// inside is all that the locked in side is told
type inside struct {
	Dir      string            `json:"dir"` // of this worker, from outside
	Files    map[string]string `json:"files"`
	Run      []string          `json:"run"`
	User     int               `json:"user"`
	MemoryMB int               `json:"memory_mb"`
	Screen   bool              `json:"screen"` // with the screen and the mouse, see face_linux.go
}

type workshop struct {
	asks sync.Mutex // one question of somebody in the house at a time
	dir  string     // in the memory: parts/SUM and rooms/NAME/talk
	// begin starts the program and gives back how to wait for it and how to end it
	begin func(name string, j Job, in inside, says io.Writer) (wait func() error, end func(), err error)
	used  func(name string) (memoryMB int, seconds float64)
	free  func() int // MB
	dial  func(ctx context.Context, socket string) (net.Conn, error)
	seen  func() // something has changed
	say   func(format string, a ...any)
	// disk and read open the disk with this computer's own system
	disk func(do func(d disk, size, keep int64) error) error
	read func(do func(d io.ReaderAt, size, keep int64) error) error

	home string // whose jobs these are

	keeping  sync.Mutex // one at a time puts files there. It comes before all others
	starting sync.Mutex // a job from the disk and a new one with its name do not meet

	mu     sync.Mutex
	kept   map[string]string // the jobs on the disk, and the reason when one does not run
	unread string            // why nobody knows which these are
	all    map[string]*work
	closed bool  // this computer has got another home
	coming int64 // bytes of parts that are on their way
}

type work struct {
	w    Worker
	job  Job
	in   inside
	says tail
	stop chan bool
	done chan bool
	end  func()
}

func (s *workshop) checked(j Job) error {
	switch {
	case len(j.Run) == 0 || len(j.Run) > 200 || len(j.Files) == 0 || len(j.Files) > mostFiles:
		return errors.New("which program, and which files?")
	case j.Files[j.Run[0]] == "":
		return errors.New("the program is not one of the files")
	case j.MemoryMB < 8:
		return errors.New("how much memory may it take? At least 8 MB")
	case j.Percent < 1 || j.Percent > 100:
		return errors.New("how much of the processors may it take? 1 to 100 percent")
	}
	for _, a := range j.Run {
		if strings.ContainsRune(a, 0) || len(a) > 4096 {
			return errors.New("a word that cannot be passed on")
		}
	}
	for name, sum := range j.Files {
		if !goodFile.MatchString(name) || !goodSum.MatchString(sum) {
			return fmt.Errorf("a file that cannot be: %q", plainWord(name))
		}
		if _, err := os.Stat(filepath.Join(s.dir, "parts", sum)); err != nil {
			return fmt.Errorf("the content of %s is not here yet", name)
		}
	}
	return nil
}

func plainWord(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return '?'
	}, s[:min(len(s), 120)])
}

// start locks a program in and keeps it running for as long as home wants
func (s *workshop) start(name string, j Job) error {
	if !goodName.MatchString(name) {
		return errors.New("a name has small letters, digits and -")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checked(j); err != nil {
		return err
	}
	if s.closed {
		return errMoved
	}
	if s.all[name] != nil {
		return errors.New("there is one with this name already, end it first")
	}
	slot, taken := 0, map[int]bool{}
	for _, w := range s.all {
		taken[w.in.User] = true
	}
	for slot = 60001; taken[slot]; slot++ {
	}
	if len(s.all) >= mostWorkers {
		return errors.New("there are enough of them")
	}
	if free := s.left(); j.MemoryMB > free-spareMB {
		return fmt.Errorf("it wants %d MB, and there are %d to give", j.MemoryMB, max(0, free-spareMB))
	}
	dir := filepath.Join(s.dir, "rooms", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	in := inside{Dir: dir, Files: map[string]string{}, Run: j.Run, User: slot, MemoryMB: j.MemoryMB}
	for n, sum := range j.Files {
		in.Files[n] = filepath.Join(s.dir, "parts", sum)
	}
	w := &work{w: Worker{Name: name}, job: j, in: in, stop: make(chan bool), done: make(chan bool)}
	first := make(chan error, 1)
	s.all[name] = w
	go s.keep(w, first)
	s.mu.Unlock()
	err := <-first
	s.mu.Lock()
	if err != nil && s.all[name] == w {
		delete(s.all, name)
		os.RemoveAll(dir)
	}
	return err
}

func (s *workshop) keep(w *work, first chan<- error) {
	defer close(w.done)
	pause := time.Second
	for {
		began := time.Now()
		wait, end, err := s.begin(w.w.Name, w.job, w.in, &w.says)
		s.mu.Lock()
		if err == nil {
			w.w.Runs, w.w.Since, w.w.Starts, w.end = true, began.UTC().Truncate(time.Second), w.w.Starts+1, end
		} else {
			w.w.Ended = err.Error()
		}
		s.mu.Unlock()
		if first != nil {
			first <- err
			if first = nil; err != nil {
				return
			}
		}
		s.news()
		if err == nil {
			over := make(chan error, 1)
			go func() { over <- wait() }()
			select {
			case err = <-over:
			case <-w.stop:
				end()
				err = <-over
			}
			end() // whatever it has left behind
			s.mu.Lock()
			w.w.Runs, w.w.Ended = false, "by itself"
			if err != nil {
				w.w.Ended = err.Error()
			}
			s.mu.Unlock()
			s.news()
		}
		if time.Since(began) > time.Minute {
			pause = time.Second
		}
		if !w.job.Again {
			<-w.stop // what it has said stays until home has read it
			return
		}
		select {
		case <-w.stop:
			return
		case <-time.After(pause):
		}
		pause = min(2*pause, time.Minute)
	}
}

// close ends everything, and nothing begins any more
func (s *workshop) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.endAll(nil)
}

// endAll ends them, except one. s.mu is locked.
func (s *workshop) endAll(but *work) {
	for _, w := range s.all {
		if w == but {
			continue
		}
		select {
		case <-w.stop:
		default:
			close(w.stop)
		}
	}
}

func (s *workshop) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// belongsTo makes this the workshop of an installation, and says whether it was not
// before. What ran for another one ends, except what came with the stick.
func (s *workshop) belongsTo(home string, stays *work) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.home == home {
		return false
	}
	before := s.home
	s.home, s.kept, s.unread = home, nil, ""
	if before != "" {
		s.endAll(stays)
		s.clear(stays)
	}
	return true
}

// clear takes all others off the list, with their files and what they have said: it
// belongs to the home before. s.mu is locked, but not while it waits for their end.
func (s *workshop) clear(but *work) {
	most := time.After(5 * time.Second)
	for name, w := range maps.Clone(s.all) {
		if w == but {
			continue
		}
		away := func() { // s.mu is locked
			if s.all[name] == w {
				delete(s.all, name)
				os.RemoveAll(w.in.Dir)
			}
		}
		s.mu.Unlock()
		over := false
		select {
		case <-w.done:
			over = true
		case <-most:
			most = time.After(0)
		}
		s.mu.Lock()
		if over {
			away()
			continue
		}
		go func() {
			<-w.done
			s.mu.Lock()
			defer s.mu.Unlock()
			away()
		}()
	}
}

func (s *workshop) whose() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.home
}

// fits says whether there is room for a job, together with the files that still
// have to come
func (s *workshop) fits(j Job, need []piece) error {
	mb := j.MemoryMB
	for _, p := range need {
		if !s.has(p.Sum) {
			mb += int(p.Size>>20) + 1
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if free := s.left() - spareMB; mb > free {
		return fmt.Errorf("too little memory is free for it now, %d MB of %d", max(0, free), mb)
	}
	return nil
}

// drop removes files that no job uses
func (s *workshop) drop(need []piece) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range need {
		used := false
		for _, w := range s.all {
			for _, sum := range w.job.Files {
				used = used || sum == p.Sum
			}
		}
		if !used {
			os.Remove(filepath.Join(s.dir, "parts", p.Sum))
		}
	}
}

func (s *workshop) news() {
	if s.seen != nil {
		s.seen()
	}
}

// end stops a job first and takes it off the disk then: a disk that fails must
// not keep a program running
func (s *workshop) end(name string) error {
	kept := s.isKept(name)
	s.mu.Lock()
	w, unread := s.all[name], s.unread
	if w != nil {
		select {
		case <-w.stop:
		default:
			close(w.stop)
		}
	} else if kept {
		s.kept[name] = "it is being ended" // and does not begin any more
	}
	s.mu.Unlock()
	if w == nil && !kept {
		if unread != "" {
			return errors.New("there is none with this name, but its disk cannot be read: " + unread)
		}
		return errors.New("there is none with this name")
	}
	var still error
	if w != nil {
		select {
		case <-w.done:
			s.mu.Lock()
			if s.all[name] == w {
				delete(s.all, name)
				os.RemoveAll(w.in.Dir)
			}
			s.mu.Unlock()
		case <-time.After(20 * time.Second):
			still = errors.New("it does not end")
		}
	}
	if err := s.forget(name); err != nil && still == nil {
		return fmt.Errorf("it has ended, but it comes back when the computer starts again: %w", err)
	} else if err != nil {
		return fmt.Errorf("%w, and it stays on the disk: %w", still, err)
	}
	return still
}

// names of those that run now, for the screen
func (s *workshop) names() (all []string) {
	if s == nil {
		return
	}
	for _, w := range s.list(false) {
		if w.Runs {
			all = append(all, w.Name)
		}
	}
	return
}

func (s *workshop) list(says bool) (all []Worker) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for name, w := range s.all {
		x := w.w
		if x.Runs {
			x.MemoryMB, x.Seconds = s.used(name)
			i, err := os.Lstat(filepath.Join(w.in.Dir, "talk", "door.sock"))
			x.Ready = err == nil && i.Mode().Type() == os.ModeSocket
		}
		if says {
			x.Says = w.says.String()
		}
		x.Doubt, x.Kept = s.kept[name]
		all = append(all, x)
	}
	for name, why := range s.kept {
		if s.all[name] == nil {
			all = append(all, Worker{Name: name, Kept: true, Ended: why})
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Name < all[j].Name })
	return
}

// ails says why this one does not run, although it should. With kept that is also
// the reason of one that only lies on the disk.
func (s *workshop) ails(name string, kept bool) string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if w := s.all[name]; w != nil {
		if w.w.Runs {
			return ""
		}
		return w.w.Ended
	}
	if kept {
		return s.kept[name]
	}
	return ""
}

// left is the memory that nobody has been promised. s.mu is locked.
func (s *workshop) left() int {
	free := s.free() - int(s.coming>>20)
	for name, w := range s.all {
		if w.w.Runs || w.w.Starts == 0 || w.job.Again { // also one that is just about to start
			now, _ := s.used(name)
			free -= max(0, w.job.MemoryMB-now)
		}
	}
	return free
}

// counter tells how many bytes have come
type counter func(int64)

func (c counter) Write(b []byte) (int, error) { c(int64(len(b))); return len(b), nil }

// has says whether a part is here. Whoever asks wants to use it, so it stays
// for another hour.
func (s *workshop) has(sum string) bool {
	now := time.Now()
	return goodSum.MatchString(sum) && os.Chtimes(filepath.Join(s.dir, "parts", sum), now, now) == nil
}

// part keeps one file, when every byte is the one that was announced
func (s *workshop) part(r *http.Request) error {
	sum := r.URL.Query().Get("sum")
	if !goodSum.MatchString(sum) || r.ContentLength < 1 || r.ContentLength > mostPart {
		return errors.New("which part, and how long is it?")
	}
	return s.take(sum, r.ContentLength, r.Body)
}

func (s *workshop) take(sum string, size int64, from io.Reader) error {
	to := filepath.Join(s.dir, "parts", sum)
	if s.has(sum) {
		return nil
	}
	come := func(n int64) { s.mu.Lock(); s.coming += n; s.mu.Unlock() }
	s.mu.Lock()
	free := s.left()
	fits := int(size>>20) <= free-spareMB
	if fits {
		s.coming += size
	}
	s.mu.Unlock()
	if !fits {
		return fmt.Errorf("it has %d MB, and there is room for %d", size>>20, max(0, free-spareMB))
	}
	here := int64(0)
	defer func() { come(here - size) }()
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(to), "new-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	h := sha256.New()
	_, err = io.CopyN(io.MultiWriter(f, h, counter(func(n int64) { here += n; come(-n) })), from, size)
	if err = errors.Join(err, f.Chmod(0o555), f.Close()); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != sum {
		return errors.New("it arrived damaged")
	}
	return os.Rename(f.Name(), to)
}

// tidy forgets the parts that no worker uses
func (s *workshop) tidy() {
	s.mu.Lock()
	defer s.mu.Unlock()
	used := map[string]bool{}
	for _, w := range s.all {
		for _, sum := range w.job.Files {
			used[sum] = true
		}
	}
	all, _ := os.ReadDir(filepath.Join(s.dir, "parts"))
	for _, e := range all {
		if i, err := e.Info(); err == nil && !used[e.Name()] && time.Since(i.ModTime()) > time.Hour {
			os.Remove(filepath.Join(s.dir, "parts", e.Name()))
		}
	}
}

func (s *workshop) handle(mux *http.ServeMux, busy *sync.Mutex) {
	fail := func(w http.ResponseWriter, err error) bool {
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
		}
		return err != nil
	}
	mux.HandleFunc("GET /part", func(w http.ResponseWriter, r *http.Request) {
		if !s.has(r.URL.Query().Get("sum")) {
			http.Error(w, "not here", http.StatusNotFound)
			return
		}
		io.WriteString(w, "here\n")
	})
	mux.HandleFunc("PUT /part", func(w http.ResponseWriter, r *http.Request) {
		if !busy.TryLock() {
			http.Error(w, "another one is on its way", http.StatusConflict)
			return
		}
		defer busy.Unlock()
		s.tidy()
		if !fail(w, s.part(r)) {
			io.WriteString(w, "here\n")
		}
	})
	mux.HandleFunc("GET /work", func(w http.ResponseWriter, r *http.Request) {
		all := s.list(r.URL.Query().Get("name") != "")
		if n := r.URL.Query().Get("name"); n != "" {
			for _, x := range all {
				if x.Name == n {
					json.NewEncoder(w).Encode(x)
					return
				}
			}
			http.Error(w, "there is none with this name", http.StatusNotFound)
			return
		}
		s.mu.Lock()
		if s.unread != "" {
			all = append(all, Worker{Name: "(its disk)", Ended: "the jobs there cannot be read: " + s.unread})
		}
		s.mu.Unlock()
		if all == nil {
			all = []Worker{}
		}
		json.NewEncoder(w).Encode(all)
	})
	mux.HandleFunc("PUT /work", func(w http.ResponseWriter, r *http.Request) {
		var j Job
		d := json.NewDecoder(io.LimitReader(r.Body, 256<<10))
		d.DisallowUnknownFields()
		name := r.URL.Query().Get("name")
		if fail(w, d.Decode(&j)) {
			return
		}
		it, err := s.startNew(name, j)
		if fail(w, err) {
			return
		}
		if !j.Keep {
			if err := s.forget(name); err != nil { // the one with this name that lies there
				fmt.Fprintf(w, "it works, but the one before comes back when the computer starts again: %v\n", err)
				return
			}
			io.WriteString(w, "it works\n")
		} else if err := s.store(name, it); err != nil {
			fmt.Fprintf(w, "it works, but only until the computer starts again: %v\n", err)
		} else {
			io.WriteString(w, "it works, also after the computer starts again\n")
		}
	})
	mux.HandleFunc("DELETE /work", func(w http.ResponseWriter, r *http.Request) {
		if !fail(w, s.end(r.URL.Query().Get("name"))) {
			io.WriteString(w, "it has ended\n")
		}
	})
	mux.HandleFunc("POST /ask", func(w http.ResponseWriter, r *http.Request) {
		until := http.NewResponseController(w)
		until.SetReadDeadline(time.Now().Add(mostArriving))
		q, err := io.ReadAll(http.MaxBytesReader(w, r.Body, mostQuestion))
		if err != nil {
			http.Error(w, "this question is too long, or did not arrive", http.StatusRequestEntityTooLarge)
			return
		}
		until.SetReadDeadline(time.Time{}) // the answer can take longer, and ends when nobody waits for it
		if q, err = onlyTexts(q); err != nil {
			http.Error(w, "that is no question", http.StatusBadRequest)
			return
		}
		if !s.asks.TryLock() { // an old computer needs a while for one, on whichever card it came
			http.Error(w, "its AI has another question just now", http.StatusTooManyRequests)
			return
		}
		defer s.asks.Unlock()
		code, answer := s.answers(r.Context(), q)
		defer answer.Close()
		w.Header().Set("Content-Type", http.DetectContentType(nil)) // whatever it is, it is only text
		w.WriteHeader(code)
		defer until.SetWriteDeadline(time.Time{})
		for b := make([]byte, 16<<10); ; { // each word goes on as soon as it is there
			n, err := answer.Read(b)
			until.SetWriteDeadline(time.Now().Add(mostArriving)) // a phone that has gone does not hold it
			if _, bad := w.Write(b[:n]); bad != nil || err != nil {
				return
			}
			until.Flush()
		}
	})
	mux.HandleFunc("/talk/{name}/", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		s.mu.Lock()
		x := s.all[name]
		s.mu.Unlock()
		if x == nil {
			http.Error(w, "there is none with this name", http.StatusNotFound)
			return
		}
		s.talk(filepath.Join(x.in.Dir, "talk", "door.sock"), "/talk/"+name).ServeHTTP(w, r)
	})
}

// onlyTexts makes the question for the AI anew, from nothing but the words in it. Whoever may only ask
// cannot set anything else of that program, or have it write without an end.
func onlyTexts(q []byte) ([]byte, error) {
	type said struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	var got struct {
		Messages []said `json:"messages"`
		Stream   bool   `json:"stream"` // word by word
	}
	if err := json.Unmarshal(q, &got); err != nil {
		return nil, err
	}
	if n := len(got.Messages); n == 0 || n > 8 {
		return nil, errors.New("so many texts")
	}
	for _, m := range got.Messages {
		if m.Role != "system" && m.Role != "user" && m.Role != "assistant" {
			return nil, errors.New("who says that?")
		}
	}
	all := map[string]any{"model": "ai", "temperature": 0.2, "max_tokens": mostAnswer, "messages": got.Messages, "chat_template_kwargs": map[string]bool{"enable_thinking": false}}
	if got.Stream {
		all["stream"], all["return_progress"] = true, true
	}
	return json.Marshal(all)
}

// talk passes one question of home on to the program. The socket lies in a
// folder where the program may write, so it must be a socket and no link to one
// of ours.
func (s *workshop) talk(socket, under string) http.Handler {
	t := &http.Transport{Proxy: nil, DisableCompression: true, DisableKeepAlives: true, MaxResponseHeaderBytes: 16 << 10,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return s.dial(ctx, socket)
		}}
	return http.StripPrefix(under, &httputil.ReverseProxy{Transport: t, FlushInterval: -1, ErrorLog: quiet, ModifyResponse: sane,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.Out.URL.Scheme, r.Out.URL.Host, r.Out.Host = "http", "worker", "worker"
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			http.Error(w, "the program: "+err.Error(), http.StatusBadGateway)
		}})
}

// aiName is the job that the start screen asks, see home/ai.go
const aiName = "ai"

const notReady = "it is not ready yet"

const (
	mostLoading  = 3 * time.Minute  // from an old disk into the memory
	mostThinking = 10 * time.Minute // about one question, on the slowest computer
)

var askAgain = time.Second

// answers is ask for a question of a person. Its program answers with 503 as long as it still loads the
// model, and before that it does not listen yet. Nobody should have to ask twice because of that.
func (s *workshop) answers(ctx context.Context, question []byte) (status int, answer io.ReadCloser) {
	for end := time.Now().Add(mostLoading); ; {
		status, answer = s.ask(ctx, "/v1/chat/completions", question)
		if status != http.StatusServiceUnavailable || !s.runs(aiName) || time.Now().After(end) {
			return
		}
		answer.Close()
		select {
		case <-ctx.Done():
			return
		case <-time.After(askAgain):
		}
	}
}

func (s *workshop) runs(name string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.all[name]
	return w != nil && w.w.Runs
}

// ask brings a question from the screen of this computer to the model that runs here. The answer can
// come word by word, and closing it ends the work on it.
func (s *workshop) ask(ctx context.Context, path string, question []byte) (status int, answer io.ReadCloser) {
	if s == nil {
		return http.StatusServiceUnavailable, only(notReady)
	}
	s.mu.Lock()
	w := s.all[aiName]
	s.mu.Unlock()
	if w == nil {
		return http.StatusServiceUnavailable, only(notReady)
	}
	ctx, stop := context.WithTimeout(ctx, mostThinking)
	r, err := http.NewRequestWithContext(ctx, "POST", "http://worker"+path, bytes.NewReader(question))
	if err != nil {
		stop()
		return http.StatusInternalServerError, only("")
	}
	r.Header.Set("Content-Type", "application/json")
	a, err := (&http.Transport{DisableKeepAlives: true, MaxResponseHeaderBytes: 16 << 10, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return s.dial(ctx, filepath.Join(w.in.Dir, "talk", "door.sock"))
	}}).RoundTrip(r)
	if err != nil {
		stop()
		return http.StatusServiceUnavailable, only(notReady)
	}
	if err := sane(a); err != nil {
		a.Body.Close()
		stop()
		return http.StatusBadGateway, only("")
	}
	return a.StatusCode, &spoken{io.LimitReader(a.Body, 512<<10), func() { a.Body.Close(); stop() }}
}

// spoken is an answer that may still be on its way
type spoken struct {
	io.Reader
	end func()
}

func (a *spoken) Close() error { a.end(); return nil }

func only(text string) io.ReadCloser { return io.NopCloser(strings.NewReader(text)) }

// quiet is for messages that a program could cause. The screen of this computer
// belongs to its owner.
var quiet = log.New(io.Discard, "", 0)

func sane(r *http.Response) error {
	if r.StatusCode < 200 || r.StatusCode > 599 {
		return errors.New("it does not answer like a server")
	}
	return nil
}

// tail keeps the end of what a program writes
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, b[max(0, len(b)-mostSays):]...)
	if n := len(t.b) - mostSays; n > 0 {
		t.b = append(t.b[:0], t.b[n:]...)
	}
	return len(b), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || unicode.IsPrint(r) {
			return r
		}
		return -1
	}, string(bytes.ToValidUTF8(t.b, nil)))
}

var processors = runtime.NumCPU()
