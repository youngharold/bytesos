// SPDX-License-Identifier: GPL-2.0-only
package outside

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const key = "sk-test-0123456789"

func keyFile(t *testing.T, k string) string {
	f := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(f, []byte(k), 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

// What leaves is the text and the name of the model, and nothing else.
func TestWhatLeaves(t *testing.T) {
	var path, body string
	var head http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		path, body, head = r.URL.String(), string(b), r.Header
		if strings.HasSuffix(path, "/messages") {
			fmt.Fprint(w, `{"type":"message","stop_reason":"end_turn","content":[{"type":"thinking","thinking":"","signature":"x"},{"type":"text","text":" One"},{"type":"text","text":" two. "}]}`)
			return
		}
		fmt.Fprint(w, `{"choices":[{"finish_reason":"stop","message":{"content":" Three. ","refusal":null}}]}`)
	}))
	defer srv.Close()
	for company, want := range map[string]struct{ path, body, head, answer string }{
		"":          {"/v1/chat/completions", `{"messages":[{"content":"Why?","role":"user"}],"model":"m"}`, "Bearer " + key, "Three."},
		"anthropic": {"/v1/messages", `{"max_tokens":16000,"messages":[{"content":"Why?","role":"user"}],"model":"m"}`, "", "One two."},
	} {
		m := &Model{Company: company, URL: srv.URL + "/v1/", Model: "m", Key: keyFile(t, key+"\n")}
		if err := m.Ready(); err != nil {
			t.Fatal(err)
		}
		a, err := m.Ask(t.Context(), "Why?")
		if a != want.answer || err != nil || path != want.path || body != want.body || head.Get("Authorization") != want.head {
			t.Errorf("%s: %q %v, %s %s %v", company, a, err, path, body, head)
		}
		if company != "" && (head.Get("X-Api-Key") != key || head.Get("Anthropic-Version") != version) {
			t.Error(head)
		}
		var names []string
		for n := range head {
			names = append(names, n)
		}
		slices.Sort(names)
		for _, n := range names {
			if !slices.Contains([]string{"Accept-Encoding", "Anthropic-Version", "Authorization", "Connection", "Content-Length", "Content-Type", "User-Agent", "X-Api-Key"}, n) {
				t.Errorf("%s: %s leaves the device as well", company, n)
			}
		}
	}
}

func TestReady(t *testing.T) {
	for _, m := range []Model{
		{}, {Company: "nobody"}, {URL: "http://example.org/v1", Model: "m"}, {URL: "ftp://10.0.0.1/v1", Model: "m"}, {URL: "https:///v1", Model: "m"},
		{URL: "https://user:word@example.org/v1", Model: "m"}, {URL: "https://example.org/v1?key=1", Model: "m"}, {URL: "https://example.org/v1"}, {Company: "openai"},
		{URL: "http://127.0.0.1.example.org/v1", Model: "m"},
	} {
		if err := m.Ready(); err == nil {
			t.Errorf("%+v is accepted", m)
		}
	}
	for _, m := range []Model{{Company: "openrouter"}, {Company: "anthropic"}, {Company: "openai", Model: "m"}, {URL: "http://192.168.1.20:4000/v1", Model: "m"}, {URL: "https://example.org/v1", Model: "m"}} {
		if err := m.Ready(); err != nil || m.Name == "" || m.Model == "" || m.Host() == "" {
			t.Errorf("%+v: %v", m, err)
		}
	}
}

func TestTrouble(t *testing.T) {
	status, body := 200, ""
	followed := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed = true }))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", other.URL)
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	m := &Model{URL: srv.URL + "/v1", Model: "m", Key: keyFile(t, key)}
	for _, c := range []struct {
		status int
		body   string
		want   Trouble
	}{
		{401, `{"error":{"message":"invalid x-api-key"}}`, BadKey},
		{403, `{"error":{"message":"not allowed"}}`, BadKey},
		{402, `{"error":{"message":"Insufficient credits"}}`, NoCredit},
		{400, `{"error":{"message":"Your credit balance is too low"}}`, NoCredit},
		{429, `{"error":{"code":"insufficient_quota"}}`, NoCredit},
		{429, `{"error":{"type":"rate_limit_error"}}`, TooMany},
		{404, `{"error":{"message":"model: x"}}`, NoModel},
		{400, `{"error":{"message":"x is not a valid model ID"}}`, NoModel},
		{529, `{}`, Busy},
		{500, ``, Busy},
		{307, ``, "It answers with 307."},
		{200, `<html>`, Busy},
		{200, `{}`, Nothing},
		{200, `{"stop_reason":"max_tokens","content":[{"type":"thinking"}]}`, Nothing},
		{200, `{"stop_reason":"refusal","content":[{"type":"text","text":"I"}]}`, Refused},
		{200, `{"choices":[{"finish_reason":"content_filter","message":{"content":"I"}}]}`, Refused},
	} {
		status, body = c.status, c.body
		if a, err := m.Ask(t.Context(), "Why?"); err != c.want || a != "" {
			t.Errorf("%d %s: %q, %v", c.status, c.body, a, err)
		}
	}
	if followed {
		t.Error("the key went on to another address")
	}
	srv.Close()
	if _, err := m.Ask(t.Context(), "Why?"); err != NoNet {
		t.Error(err)
	}
	for _, k := range []string{"", "short", "sk-with a blank", "sk-line\r\nHost: x", "sk-ümlaut-123", strings.Repeat("k", 1100)} {
		m.Key = keyFile(t, k)
		if _, err := m.Ask(t.Context(), "Why?"); err != NoKey {
			t.Errorf("%q: %v", k, err)
		}
	}
	m.Key = "/does/not/exist"
	if _, err := m.Ask(t.Context(), "Why?"); err != NoKey {
		t.Error(err)
	}
}

// Somebody on the way who has no certificate for that name gets neither the key nor the question.
func TestSomebodyElse(t *testing.T) {
	asked := false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked = true }))
	defer srv.Close()
	m := &Model{URL: srv.URL + "/v1", Model: "m", Key: keyFile(t, key)}
	if _, err := m.Ask(t.Context(), "Why?"); err != NoTrust || asked {
		t.Error(err, asked)
	}
}

// The key is not in anything that a page or a log could show.
func TestKeyStaysHidden(t *testing.T) {
	m := &Model{URL: "http://127.0.0.1:1/v1", Model: "m", Key: keyFile(t, key)}
	_, err := m.Ask(t.Context(), "Why?")
	b, _ := json.Marshal(m)
	if s := fmt.Sprintf("%v %+v %s", err, m, b); strings.Contains(s, key) || !errors.Is(err, NoNet) {
		t.Error(s)
	}
}
