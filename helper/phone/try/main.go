// try is the phone's side for a terminal, until the start screen has it: it
// meets the helper, shows, asks, lets a person agree, and reports.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"bytesos/phone"
	"bytesos/phone/link"
)

func main() {
	card := flag.String("card", "", "network card towards the computer")
	at := flag.String("at", "127.0.0.1:4243", "listen here instead, for tests on one machine")
	dir := flag.String("records", "records", "folder for the records")
	flag.Parse()
	l, err := net.Listener(nil), error(nil)
	if *card != "" {
		for range 50 { // a card gets its address a moment after the cable is in
			if l, err = phone.Listen(*card); err == nil {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
	} else {
		l, err = net.Listen("tcp", *at)
	}
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("Waiting for the helper.")
	conn, err := l.Accept()
	if errors.Is(err, net.ErrClosed) {
		log.Fatal("The cable is out, so I stopped listening.")
	} else if err != nil {
		log.Fatal(err)
	}
	l.Close() // one computer at a time
	if err := visit(conn, *dir); err != nil {
		log.Fatal(err)
	}
}

var in = bufio.NewScanner(os.Stdin)

func line(say string) (string, bool) {
	fmt.Print(say)
	ok := in.Scan()
	return strings.TrimSpace(in.Text()), ok
}

func yes(say string) bool {
	s, _ := line(say + " (y/n) ")
	return s == "y" || s == "yes"
}

func visit(conn net.Conn, dir string) error {
	rec, err := phone.NewRecord(dir)
	if err != nil {
		return err
	}
	defer rec.Close()
	v, err := phone.Meet(conn, rec)
	if err != nil {
		return err
	}
	fmt.Printf("\n    %s\n\n", v.Code)
	if err := v.Same(func() bool { return yes("Does the computer show the same digits?") }); err != nil {
		return err
	}
	defer v.End()
	fmt.Println(`Commands: all, look NAME, fix NAME [VALUE...], undo NUMBER, report, menu, end
For a larger model: everything WHAT IS WRONG, scripts, answer JSON`)
	for {
		s, ok := line("> ")
		w := strings.Fields(s)
		switch {
		case !ok || s == "end":
			return nil
		case s == "all":
			for _, a := range v.Actions {
				if !a.Fix {
					look(v, a.Name)
				}
			}
		case len(w) > 0 && w[0] == "everything":
			b, err := v.Everything(strings.TrimPrefix(s, "everything"), percent)
			if err != nil {
				fmt.Println(err)
				continue
			}
			fmt.Println(b.Text)
			if yes("Send this, exactly as it stands here?") { // nothing is sent from here: a person copies it
				fmt.Printf("%d bytes.\n", len(b.Agreed("by hand")))
			}
		case s == "scripts":
			fmt.Println("A script can change everything on that computer, and nobody has tried it before. Each one is shown and needs its own yes. Somebody at the computer has to allow it too.")
			if err := v.AllowScripts(func() bool { return yes("Allow scripts for this visit?") }); err != nil {
				fmt.Println(err)
			} else {
				fmt.Println("Scripts are on until the end of this visit.")
			}
		case len(w) > 1 && w[0] == "answer":
			answer(v, strings.TrimPrefix(s, "answer"))
		case s == "report":
			fmt.Println(v.Report())
		case s == "menu":
			fmt.Println(v.Menu())
		case len(w) == 2 && w[0] == "undo":
			if _, err := strconv.Atoi(w[1]); err == nil {
				fix(v, "undo", map[string]string{"record": w[1]})
			}
		default: // the same words that a model may use
			c, err := v.Choose(s)
			switch {
			case err != nil:
				fmt.Println("I do not know that.")
			case c.Do == "look":
				look(v, c.Name)
			case c.Do == "fix":
				fix(v, c.Name, c.With)
			}
		}
	}
}

func percent(n int, s string) { fmt.Printf("  %3d %% %s\n", n, s) }

// answer goes through what a larger model has proposed
func answer(v *phone.Visit, s string) {
	a, err := v.ReadProposal([]byte(s), "a larger model")
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("It thinks: " + a.Cause)
	if a.Tell != "" {
		fmt.Println("It asks you: " + a.Tell)
	}
	for w := v.Begin(a); ; {
		p, err := w.Next()
		if err != nil {
			fmt.Println(err)
			return
		}
		if p == nil {
			fmt.Println("That was all.")
			return
		}
		do(p)
	}
}

func look(v *phone.Visit, name string) {
	f, err := v.Look(name)
	if err != nil {
		fmt.Printf("%s: %v\n", name, err)
		return
	}
	show(f)
}

func show(f link.Found) {
	fmt.Printf("%s: %s\n", f.What, f.State)
	for _, l := range f.Lines {
		fmt.Println("  " + l)
	}
	for _, i := range f.Items {
		fmt.Printf("  [%s] %s\n", i.ID, i.Text)
	}
	if len(f.Fix) > 0 {
		fmt.Println("  may help: " + strings.Join(f.Fix, ", "))
	}
}

func fix(v *phone.Visit, name string, with map[string]string) {
	p, err := v.Plan(name, with)
	if err != nil {
		fmt.Printf("%s: %v\n", name, err)
		return
	}
	do(p)
}

func tell(p link.Plan, in string) {
	for _, l := range p.Lines {
		fmt.Println(in + l)
	}
	for _, l := range p.Screen {
		fmt.Println(in + "only here: " + l)
	}
	if p.Script != nil {
		fmt.Println(in + "THIS IS A SCRIPT. Word for word:")
		for _, l := range strings.Split(p.Script.Text, "\n") {
			fmt.Println(in + "| " + l)
		}
	}
	if p.Back != "" {
		fmt.Println(in + "Way back: " + p.Back)
	}
}

func do(p *phone.Plan) {
	tell(p.Plan, "  ")
	for i, s := range p.Steps {
		if s.Look {
			s.Name = "look " + s.Name
		}
		fmt.Printf("  %d. %s\n", i+1, s.Name)
		tell(s, "     ")
	}
	long := "about a minute"
	if p.Minutes > 1 {
		long = fmt.Sprintf("about %d minutes", p.Minutes)
	}
	fmt.Printf("  Takes %s.\n", long)
	if !yes("Shall I do it?") {
		p.No()
		return
	}
	p.Each = done
	d, err := p.Yes(percent)
	if err != nil {
		fmt.Println(err)
		return
	}
	done(d)
}

func done(d link.Done) {
	if d.Record > 0 {
		fmt.Printf("%d. ", d.Record)
	}
	fmt.Printf("%s: %s\n", d.Name, d.State)
	for _, l := range d.Lines {
		fmt.Println("  " + l)
	}
	if d.Output != "" {
		fmt.Println("  It said:\n  > " + strings.ReplaceAll(d.Output, "\n", "\n  > "))
	}
	if d.Check != nil {
		show(*d.Check)
	}
	if d.Restart {
		fmt.Println("  Please restart the computer.")
	}
}
