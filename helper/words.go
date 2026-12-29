package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf16"
)

// decode reads what programs of Windows print. Some print UTF-16, sfc even
// without saying so. The others are only used where their words are ASCII.
func decode(b []byte) string {
	b, marked := bytes.CutPrefix(b, []byte{0xff, 0xfe})
	zeros := 0
	for i := 1; i < min(len(b), 400); i += 2 {
		if b[i] == 0 {
			zeros++
		}
	}
	if !marked && zeros*8 < min(len(b), 400) { // a quarter of the letters at least are plain
		return strings.ToValidUTF8(string(b), "")
	}
	return fromUTF16(b)
}

func fromUTF16(b []byte) string {
	b = bytes.TrimPrefix(b, []byte{0xff, 0xfe})
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	return string(utf16.Decode(u))
}

// printed reads what one program has printed. sfc writes UTF-16 in every language
// and does not say so. In Russian or Chinese hardly a letter gives that away, but
// the ends of its lines do.
func printed(program string, b []byte) string {
	for i := 1; program == "sfc" && i < len(b); i += 2 {
		if b[i] == 0 {
			return fromUTF16(b)
		}
	}
	return decode(b)
}

// testPage is what Windows itself asks to find out whether there is an internet.
// So nobody learns anything from it that they do not know already.
const testPage = "http://www.msftconnecttest.com/connecttest.txt"

func reach(ctx context.Context, page string) (names bool, web string) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	u, err := url.Parse(page)
	if err != nil {
		return false, "no"
	}
	_, err = net.DefaultResolver.LookupHost(ctx, u.Hostname())
	names = err == nil
	q, err := http.NewRequestWithContext(ctx, "GET", page, nil)
	if err != nil {
		return names, "no"
	}
	q.Header.Set("User-Agent", "")
	direct := &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true, MaxResponseHeaderBytes: 16 << 10},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := direct.Do(q)
	if err != nil {
		return names, "no"
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(r.Body, 100))
	if string(b) == "Microsoft Connect Test" {
		return true, "yes"
	}
	return names, "other"
}
