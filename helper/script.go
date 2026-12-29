package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"bytesos/phone/link"
)

const askScripts = `
  The phone asks for something special: SCRIPTS.

  The helper has its own list of repairs, and they are tried. For what is not on
  that list a larger model can write a script. Nobody has tried it before, and it
  can change everything on this computer. Each script is shown here and on the
  phone, word for word, and runs only after a yes on the phone.

  Allow this only if you know why it is needed. It counts until the helper ends.
  Type the word SCRIPTS and Enter to allow it. Only Enter means no: `

// beginScript is what PowerShell really starts. It is the same for every script:
//
// PowerShell loads parts of itself, and looks for them first in the documents of
// the person, where every ordinary program can put something. A script has more
// rights than those, so only the two places count that administrators can change.
// Then it writes plain UTF-8 and does not cut long lines in two, and hands on
// whether the script has worked.
const beginScript = `$env:PSModulePath = "$PSHOME\Modules;$([Environment]::GetFolderPath('ProgramFiles'))\WindowsPowerShell\Modules"
try { [Console]::OutputEncoding = [Text.UTF8Encoding]::new($false) } catch { }
try { $size = $Host.UI.RawUI.BufferSize; $size.Width = 1000; $Host.UI.RawUI.BufferSize = $size } catch { }
$global:LASTEXITCODE = 0
& "$PSScriptRoot\script.ps1"
exit $global:LASTEXITCODE
`

// planScript is the one way to do something that is not on the list. The rules
// are in link.Script.
func (h *helper) planScript(s link.Script, name string) (p plan, err error) {
	if !h.scripts {
		return p, errors.New("scripts are off. Somebody at the computer has to allow them first")
	}
	marks, err := s.Check()
	if err != nil {
		return p, err
	}
	if s.Look != "" && find(s.Look, false) == nil {
		return p, errors.New("there is no such look: " + link.Clean(s.Look, 40))
	}
	p.Name, p.Script, p.Minutes = name, &s, s.Minutes
	p.breakable, p.look, p.compare = true, s.Look, true
	what := "What it is for, in the words of its writer:"
	if name == "undo" {
		what = "It is meant to take another script back. What that one was for, in the words of its writer:"
	}
	p.Lines = append([]string{
		fmt.Sprintf("This is a script and none of my own repairs. %s has written it, and nobody has tried it.", link.Clean(s.By, 40)),
		what, link.Clean(s.For, link.MaxLine), // never shortened, see link.Script.Check
		fmt.Sprintf("It runs with all rights of an administrator, and I stop it after %s, or when the cable is pulled.", many(s.Minutes, "minute", "minutes")),
	}, marks...)
	if s.Undo != "" {
		p.Back = "Its writer has also written a script that is meant to take it back. It is shown before it runs."
	}
	p.do = func(ctx context.Context, step func(int, string)) result { return h.runScript(ctx, s, step) }
	if h.covered { // going back to before the first one takes them all back
		p.Back = strings.TrimSpace(p.Back + " There is a restore point from before the first script: search for \"Create a restore point\" in Windows, then \"System Restore\".")
		return p, nil
	}
	own, run := p.Back, p.do
	err = h.withPoint(&p, func(ctx context.Context, step func(int, string)) result {
		h.covered = p.point
		return run(ctx, step)
	})
	if p.point {
		p.Back = strings.TrimSpace(own + " " + backByPoint)
	}
	return p, err
}

func (h *helper) runScript(ctx context.Context, s link.Script, step func(int, string)) (r result) {
	dir, err := h.keep(h.c.folder("windows temp")) // only administrators can open it, so nobody changes the script after the yes
	if err != nil {
		return bad("There is no safe place for the script: %v. So I changed nothing.", err)
	}
	defer os.RemoveAll(dir)
	for name, text := range map[string]string{"script.ps1": s.Text, "begin.ps1": beginScript} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			return bad("The script could not be written down. So I changed nothing.")
		}
	}
	if ctx.Err() != nil {
		return bad("The script was not begun, because you wanted to stop or the phone was gone.")
	}
	step(10, "the script is running")
	began := time.Now()
	run, cancel := context.WithTimeout(ctx, time.Duration(s.Minutes)*time.Minute)
	defer cancel()
	o, err := h.c.script(run, dir, h.c.home())
	took := many(int(time.Since(began).Seconds()+0.5), "second", "seconds")
	switch {
	case ctx.Err() != nil:
		r = bad("The script was broken off after %s. What it had begun may be half done.", took)
	case run.Err() != nil:
		r = bad("The script was not finished after %s, so I stopped it. What it had begun may be half done.", many(s.Minutes, "minute", "minutes"))
	case err != nil:
		return bad("The script did not start: %v.", err)
	case o.Code != 0:
		r = bad("The script ended with an error after %s, code %d. A part of it may have been done.", took, o.Code)
	case o.Errors:
		r = part("The script ran to its end in %s, but Windows reported errors on the way.", took)
	default:
		r = good("The script ran to its end in %s. It does not say itself whether it helped.", took)
	}
	for _, l := range strings.Split(link.CleanText(o.Text, 4000), "\n") { // here with everything, because it is this computer's own screen
		if l != "" {
			h.show("  > " + l)
		}
	}
	r.Ran, r.Script = true, s.Text
	r.Output = link.Hide(h.hideName(link.CleanText(o.Text, link.MaxOut)))
	if s.Undo != "" {
		r.script = &link.Script{For: s.For, By: s.By, Text: s.Undo, Minutes: s.Minutes, Look: s.Look}
	}
	return
}
