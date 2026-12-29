// SPDX-License-Identifier: GPL-2.0-only

// Package outside asks a large language model of a company over the internet, with
// a key that belongs to the owner of this device. It is for the questions that the
// small model at home cannot answer.
//
// Nothing here decides that something may leave the house. Whoever calls Ask has
// shown the whole text to a person before and has got a yes.
package outside

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Model says which one it is, where it is, and where its key lies.
type Model struct {
	Company string `json:"company"` // one of Companies, or empty when url is given
	URL     string `json:"url"`     // up to and with /v1
	Model   string `json:"model"`
	Name    string `json:"name"` // as the owner calls it
	Key     string `json:"key"`  // the file with the key, never the key itself

	// For a program that keeps its key elsewhere, or that has to find the way out itself
	Secret string           `json:"-"` // the key
	Dialer *net.Dialer      `json:"-"`
	Now    func() time.Time `json:"-"`
}

// Company is one that this program knows. A model in it is one that does not go
// out of date: it is the newest there, or picks one itself.
type Company struct{ ID, Name, URL, Model string }

var Companies = []Company{
	{"openrouter", "OpenRouter", "https://openrouter.ai/api/v1", "openrouter/auto"},
	{"anthropic", "Claude", "https://api.anthropic.com/v1", "claude-opus-5-6"},
	{"openai", "OpenAI", "https://api.openai.com/v1", ""},
	{"xai", "Grok", "https://api.x.ai/v1", ""},
}

// Ready fills in what the company says and checks the rest. It does not look at the key.
func (m *Model) Ready() error {
	if m.Company != "" {
		i := 0
		for ; i < len(Companies) && Companies[i].ID != m.Company; i++ {
		}
		if i == len(Companies) {
			return fmt.Errorf("the company %q is not known, give a url instead", m.Company)
		}
		c := Companies[i]
		if m.URL == "" {
			m.URL = c.URL
		}
		if m.Name == "" {
			m.Name = c.Name
		}
		if m.Model == "" {
			m.Model = c.Model
		}
	}
	u, err := url.Parse(m.URL)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("the stronger model needs a url like https://example.org/v1")
	}
	// Without a lock on the line everybody on the way could read the key
	if u.Scheme != "https" && !(u.Scheme == "http" && athome(u.Hostname())) {
		return errors.New("the url of the stronger model must begin with https")
	}
	if m.Model == "" {
		return errors.New("the stronger model needs the name of a model")
	}
	if m.Name == "" {
		m.Name = u.Hostname()
	}
	return nil
}

func athome(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

// Host is where a question goes.
func (m *Model) Host() string {
	if u, err := url.Parse(m.URL); err == nil {
		return u.Hostname()
	}
	return m.URL
}

// Trouble is a reason in words for the person who has asked.
type Trouble string

func (t Trouble) Error() string { return string(t) }

const (
	NoKey    Trouble = "There is no key for it on this device."
	BadKey   Trouble = "It does not accept the key."
	NoCredit Trouble = "The account of this key has no credit left."
	NoModel  Trouble = "It does not know that model."
	TooMany  Trouble = "It wants a pause, or the limit of this key is reached. Try again later."
	Busy     Trouble = "It has a problem of its own right now. Try again later."
	Refused  Trouble = "It does not want to answer that."
	Nothing  Trouble = "It has answered with nothing."
	NoNet    Trouble = "It cannot be reached. Is the internet there?"
	NoTrust  Trouble = "Somebody else has answered in its place, so nothing was sent."
	NoTime   Trouble = "The clock of this device is wrong, so it cannot check who answers. Nothing was sent."
	Slow     Trouble = "It did not answer in time."
)

// key reads the file each time, so that a new one counts at once.
func (m *Model) key() (string, error) {
	if m.Secret != "" {
		if !Plausible(m.Secret) {
			return "", NoKey
		}
		return m.Secret, nil
	}
	if m.Key == "" && m.Company == "" { // one of somebody's own, which may need none
		return "", nil
	}
	f, err := os.Open(m.Key)
	if err != nil {
		return "", NoKey
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 1025))
	k := strings.TrimSpace(string(b))
	if err != nil || !Plausible(k) {
		return "", NoKey
	}
	return k, nil
}

// Plausible says whether k can be a key at all. It goes into a line of the request,
// so it must not have an end of a line or a blank in it.
func Plausible(k string) bool {
	return len(k) >= 8 && len(k) <= 1000 && strings.IndexFunc(k, func(r rune) bool { return r <= ' ' || r > '~' }) < 0
}

const version = "2026-10-21" // of the interface of Anthropic

// request is what leaves the device. Besides the text there is only the name of
// the model, the key and what every request on the web has.
func (m *Model) request(ctx context.Context, key, text string) (*http.Request, error) {
	body, path := map[string]any{"model": m.Model, "messages": []map[string]string{{"role": "user", "content": text}}}, "/chat/completions"
	if m.Company == "anthropic" {
		// It thinks before it answers, and that counts too
		body["max_tokens"], path = 16000, "/messages"
	}
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	r, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(m.URL, "/")+path, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("User-Agent", "BytesOS")
	if m.Company == "anthropic" {
		r.Header.Set("x-api-key", key)
		r.Header.Set("anthropic-version", version)
	} else if key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	return r, nil
}

// Another address could be somebody else's, and it would get the key. So nobody
// is followed there.
func (m *Model) client() *http.Client {
	d := m.Dialer
	if d == nil {
		d = &net.Dialer{Timeout: 10 * time.Second}
	}
	return &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DisableKeepAlives:   true,
			DialContext:         d.DialContext,
			TLSHandshakeTimeout: 15 * time.Second,
			TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12, Time: m.Now, RootCAs: roots},
		},
	}
}

var roots *x509.CertPool // those of the system. Only a test has others

// Ask sends the text and returns the answer, or a Trouble. It waits for five minutes, or for
// as long as ctx allows.
func (m *Model) Ask(ctx context.Context, text string) (string, error) {
	key, err := m.key()
	if err != nil {
		return "", err
	}
	if _, given := ctx.Deadline(); !given {
		var stop context.CancelFunc
		ctx, stop = context.WithTimeout(ctx, 5*time.Minute)
		defer stop()
	}
	r, err := m.request(ctx, key, text)
	if err != nil {
		return "", err
	}
	got, err := m.client().Do(r)
	if err != nil {
		return "", why(err)
	}
	defer got.Body.Close()
	b, err := io.ReadAll(io.LimitReader(got.Body, 4<<20))
	if err != nil {
		return "", why(err)
	}
	if got.StatusCode != http.StatusOK {
		return "", said(got.StatusCode, b)
	}
	return answer(b)
}

func why(err error) error {
	var date x509.CertificateInvalidError
	var cert *tls.CertificateVerificationError
	var slow net.Error
	switch {
	case errors.As(err, &date) && date.Reason == x509.Expired:
		// An old computer with an empty battery wakes up in another year
		return NoTime
	case errors.As(err, &cert):
		return NoTrust
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &slow) && slow.Timeout():
		return Slow
	}
	return NoNet
}

// said puts a number into words. The companies do not agree on what a used up
// account is, so their own words count there.
func said(status int, body []byte) error {
	b := strings.ToLower(string(body[:min(len(body), 2000)]))
	credit := strings.Contains(b, "credit") || strings.Contains(b, "insufficient_quota") || strings.Contains(b, "billing")
	switch {
	case status == 402, credit && (status == 400 || status == 403 || status == 429):
		return NoCredit
	case status == 401, status == 403:
		return BadKey
	case status == 404, status == 400 && strings.Contains(b, "model"):
		return NoModel
	case status == 429:
		return TooMany
	case status >= 500:
		return Busy
	}
	return Trouble(fmt.Sprintf("It answers with %d.", status))
}

// answer reads the text out of both kinds of answers.
func answer(b []byte) (string, error) {
	var a struct {
		// of Anthropic
		Stop    string `json:"stop_reason"`
		Content []struct{ Type, Text string }
		// of nearly all others
		Choices []struct {
			Finish  string `json:"finish_reason"`
			Message struct{ Content, Refusal string }
		}
	}
	if json.Unmarshal(b, &a) != nil {
		return "", Busy
	}
	var t strings.Builder
	for _, c := range a.Content {
		if c.Type == "text" {
			t.WriteString(c.Text)
		}
	}
	refused := a.Stop == "refusal"
	if len(a.Choices) > 0 {
		c := a.Choices[0]
		t.WriteString(c.Message.Content)
		refused = c.Finish == "content_filter" || c.Message.Refusal != ""
	}
	switch s := strings.TrimSpace(t.String()); {
	case refused:
		return "", Refused
	case s == "":
		return "", Nothing
	default:
		return s, nil
	}
}
