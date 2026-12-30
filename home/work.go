package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// asker sends one question through the door
type asker func(method, what string, body io.Reader, size int64, w io.Writer) error

// putWork reads the description of a job. Its files are files here, seen from
// the folder dir; the computer gets the ones that it does not have yet.
func putWork(ask asker, name string, b []byte, dir string, say io.Writer) error {
	var j struct {
		Files    map[string]string `json:"files"`
		Run      []string          `json:"run"`
		MemoryMB int               `json:"memory_mb"`
		Percent  int               `json:"percent"`
		Again    bool              `json:"again,omitempty"`
		Keep     bool              `json:"keep,omitempty"`
		Members  []poolMember      `json:"members,omitempty"`
		FilesMB  int               `json:"files_mb,omitempty"`
	}
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.DisallowUnknownFields()
	if err := d.Decode(&j); err != nil {
		return fmt.Errorf("the job %s: %w", name, err)
	}
	for in, from := range j.Files {
		if !filepath.IsAbs(from) {
			from = filepath.Join(dir, from)
		}
		stays := j.FilesMB > 0 && len(j.Run) > 0 && in != j.Run[0]
		sum, _, err := putFile(ask, in, from, stays, say)
		if err != nil {
			return err
		}
		j.Files[in] = sum
	}
	b, err := json.Marshal(j)
	if err != nil {
		return err
	}
	return ask("PUT", "/work?name="+url.QueryEscape(name), strings.NewReader(string(b)), int64(len(b)), say)
}

// putFile sends a file, if the computer does not have it yet. With stays a large one goes onto its
// disk and not into its memory, see ../plug/stays.go. took is how long that was, 0 if it did not travel.
func putFile(ask asker, in, from string, stays bool, say io.Writer) (sum string, took time.Duration, err error) {
	f, err := os.Open(from)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	sum = hex.EncodeToString(h.Sum(nil))
	to := "/part?sum=" + sum
	if stays && n >= 16<<20 {
		to += "&to=disk"
		if err := ask("PUT", to, nil, 0, io.Discard); err == nil { // it lies there, or in the memory
			return sum, 0, nil
		} else if !strings.HasPrefix(err.Error(), "404") {
			return "", 0, fmt.Errorf("%s: %w", in, err)
		}
	} else if ask("GET", to, nil, 0, io.Discard) == nil {
		return sum, 0, nil
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", 0, err
	}
	began := time.Now()
	if err := ask("PUT", to, io.LimitReader(f, n), n, io.Discard); err != nil {
		return "", 0, fmt.Errorf("%s: %w", in, err)
	}
	took = time.Since(began)
	fmt.Fprintf(say, "%s: %.1f MB in %.1f s\n", in, float64(n)/1e6, took.Seconds())
	return sum, took, nil
}

type worker struct {
	Name, Ended, Says string
	Runs, Ready, Kept bool
	Starts            int
	MemoryMB          int     `json:"memory_mb"`
	Seconds           float64 `json:"processor_seconds"`
	Missing, Hub      string  // of a pool, see pool.go
	Linked            bool
}

func (w worker) String() string { return w.Name + "  " + w.how() }

func (w worker) how() string {
	how := "has ended: " + w.Ended
	switch {
	case w.Missing != "":
		how = "waits and asks again and again: " + w.Missing
	case w.Kept && !w.Runs && w.Starts == 0:
		how = "does not run: " + cmp.Or(w.Ended, "it begins in a moment")
	case w.Runs && w.Ready:
		how = fmt.Sprintf("works and listens, %d MB, %.0f s of processor time", w.MemoryMB, w.Seconds)
	case w.Runs:
		how = fmt.Sprintf("works, %d MB, %.0f s of processor time", w.MemoryMB, w.Seconds)
	}
	if w.Starts > 1 {
		how += fmt.Sprintf(", started %d times", w.Starts)
	}
	if w.Hub != "" && w.Linked {
		how += fmt.Sprintf(", and %.10s uses it now", w.Hub)
	} else if w.Hub != "" {
		how += fmt.Sprintf(", for %.10s, which does not use it now", w.Hub)
	}
	if w.Kept {
		how += " (kept on its disk)"
	}
	return how
}

func showWork(ask asker, name string, out io.Writer) error {
	var b strings.Builder
	if name != "" {
		if err := ask("GET", "/work?name="+url.QueryEscape(name), nil, 0, &b); err != nil {
			return err
		}
		var w worker
		if err := json.Unmarshal([]byte(b.String()), &w); err != nil {
			return err
		}
		fmt.Fprintf(out, "%s\n%s", w, w.Says)
		return nil
	}
	if err := ask("GET", "/work", nil, 0, &b); err != nil {
		return err
	}
	var all []worker
	if err := json.Unmarshal([]byte(b.String()), &all); err != nil {
		return err
	}
	for _, w := range all {
		fmt.Fprintln(out, w)
	}
	return nil
}

func port(l net.Listener) string { _, p, _ := net.SplitHostPort(l.Addr().String()); return p }

// openWork is a port on this machine behind which the program on the computer
// answers. Only programs on this machine can use it.
func openWork(through http.RoundTripper, name, at string, say io.Writer) error {
	host, _, err := net.SplitHostPort(at)
	if ip := net.ParseIP(host); err != nil || ip == nil || !ip.IsLoopback() {
		return errors.New("only an address of this machine, for example 127.0.0.1:8091")
	}
	l, err := net.Listen("tcp", at)
	if err != nil {
		return err
	}
	fmt.Fprintf(say, "%s answers at http://%s until you end this with Ctrl+C. In a browser: http://%s\n", name, l.Addr(), net.JoinHostPort(name+".localhost", port(l)))
	p := &httputil.ReverseProxy{Transport: through, FlushInterval: -1, ErrorLog: log.New(io.Discard, "", 0), Rewrite: func(r *httputil.ProxyRequest) {
		r.Out.URL.Scheme, r.Out.URL.Host, r.Out.Host = "https", "plug", "plug"
		r.Out.URL.Path, r.Out.URL.RawPath = "/talk/"+name+r.Out.URL.Path, ""
		// A browser sends the cookies of every other server on this machine too
		r.Out.Header.Del("Cookie")
	}, ModifyResponse: func(r *http.Response) error {
		r.Header.Del("Set-Cookie")
		if r.StatusCode < 200 || r.StatusCode > 599 {
			return errors.New("it does not answer like a server")
		}
		return nil
	}}
	s := http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A page in a browser must not get here under another name, and no page
		// of somebody else at all. The program's own page may, under a name of
		// its own: a page of 127.0.0.1 could read what others keep there
		h, _, _ := net.SplitHostPort(r.Host)
		from, how := r.Header.Get("Origin"), r.Header.Get("Sec-Fetch-Site")
		if h != name+".localhost" && (h != host && h != "localhost" || how != "") || from != "" && from != "http://"+r.Host || how != "" && how != "none" && how != "same-origin" {
			http.Error(w, "not from there", http.StatusForbidden)
			return
		}
		p.ServeHTTP(w, r)
	})}
	return s.Serve(l)
}
