// SPDX-License-Identifier: GPL-2.0-only

// try asks a model at home for a program, and checks what it has written:
//
//	go run ./try http://127.0.0.1:1234/v1 MODEL "a tip calculator"
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"time"

	"bytesos/programs"
	"bytesos/programs/run"
)

func main() {
	type message struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	text := programs.Letter(os.Args[3], "", "")
	for i := range 4 {
		b, _ := json.Marshal(map[string]any{"model": os.Args[2], "messages": []message{{"user", text}}, "max_tokens": 16000})
		t := time.Now()
		r, err := http.Post(os.Args[1]+"/chat/completions", "application/json", bytes.NewReader(b))
		if err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		var a struct {
			Choices []struct{ Message message }
			Usage   struct {
				Prompt int `json:"prompt_tokens"`
				Out    int `json:"completion_tokens"`
			}
		}
		json.NewDecoder(r.Body).Decode(&a)
		r.Body.Close()
		if len(a.Choices) == 0 {
			fmt.Println("no answer", r.Status)
			os.Exit(1)
		}
		answer := a.Choices[0].Message.Content
		code, err := programs.Code(answer)
		if err == nil {
			err = programs.Check(code, run.Do)
		}
		fmt.Printf("try %d: %.1f s, %d + %d word pieces: %v\n", i+1, time.Since(t).Seconds(), a.Usage.Prompt, a.Usage.Out, err)
		if err == nil {
			os.WriteFile(os.Args[4], []byte(code), 0644)
			s := run.Do(programs.Step{Text: code, Now: time.Now()})
			for _, l := range s.Page {
				j, _ := json.Marshal(l)
				fmt.Println("   ", string(j))
			}
			return
		}
		fmt.Println(code)
		text = programs.Letter(os.Args[3], code, err.Error())
	}
	os.Exit(1)
}
