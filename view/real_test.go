// SPDX-License-Identifier: GPL-2.0-only
package view

import (
	"image"
	"image/png"
	"os"
	"testing"
	"time"
)

// A real server: VNC=address WORD=password PICTURE=file.png go test -run Real -v
func TestReal(t *testing.T) {
	if os.Getenv("VNC") == "" {
		t.Skip("no server to look at")
	}
	v, err := Open(t.Context(), To{Address: os.Getenv("VNC"), User: os.Getenv("WHO"), Password: os.Getenv("WORD"), Seal: os.Getenv("SEAL")})
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(4*time.Second, v.Close)
	n := 0
	for {
		if err := v.Want(); err != nil {
			break
		}
		where, err := v.Next()
		if err == ErrOver {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if n++; n == 2 {
			v.Point(300, 200, 0)
			v.Key(0xff0d, true)
			v.Key(0xff0d, false)
			ok, err := v.Fit(1280, 720)
			t.Log("another size: ", ok, err)
		}
		if n < 12 {
			t.Log(where)
		}
	}
	w, h := v.Size()
	t.Logf("%q, %d x %d, %d pictures", v.Name, w, h, n)
	if file := os.Getenv("PICTURE"); file != "" {
		m := image.NewRGBA(image.Rect(0, 0, w, h))
		v.Read(func(pix []uint32, w, h int) {
			for i, k := range pix {
				m.Pix[4*i], m.Pix[4*i+1], m.Pix[4*i+2], m.Pix[4*i+3] = byte(k>>16), byte(k>>8), byte(k), 255
			}
		})
		f, err := os.Create(file)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		png.Encode(f, m)
	}
}
