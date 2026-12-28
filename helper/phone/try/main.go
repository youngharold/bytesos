// try is the phone's side for a terminal, until the start screen has it: it
// meets the helper, shows, asks, lets a person agree, and reports.
package main

import (
	"bufio"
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
	if err != nil {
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
	fmt.Println(`Commands: all, look NAME, fix NAME [VALUE...], undo NUMBER, report, menu, end`)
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
	for _, l := range p.Lines {
		fmt.Println("  " + l)
	}
	for _, l := range p.Screen {
		fmt.Println("  only here: " + l)
	}
	long := "about a minute"
	if p.Minutes > 1 {
		long = fmt.Sprintf("about %d minutes", p.Minutes)
	}
	fmt.Printf("  Way back: %s\n  Takes %s.\n", p.Back, long)
	if !yes("Shall I do it?") {
		p.No()
		return
	}
	d, err := p.Yes(func(n int, s string) { fmt.Printf("  %3d %% %s\n", n, s) })
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Printf("%d. %s: %s\n", d.Record, d.Name, d.State)
	for _, l := range d.Lines {
		fmt.Println("  " + l)
	}
	if d.Check != nil {
		show(*d.Check)
	}
	if d.Restart {
		fmt.Println("  Please restart the computer.")
	}
}
