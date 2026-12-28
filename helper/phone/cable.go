package phone

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"bytesos/phone/link"
)

// Listen waits for the helper on the cable and nowhere else. card is the name of
// the phone's network card towards the computer.
//
// Linux answers on every card for the addresses of all its cards. So an address
// alone would let the Wi-Fi in. Here the listener belongs to the card itself (see
// only), takes only callers whose address cannot come through a router, and ends
// by itself, together with every talk over it, when the cable is out or the card
// is switched off. Call it again then. While the cable is out there is nothing
// that listens.
func Listen(card string) (net.Listener, error) {
	i, err := cable(card)
	if err != nil {
		return nil, err
	}
	all, err := i.Addrs()
	if err != nil {
		return nil, err
	}
	l := &onCable{come: make(chan net.Conn), over: make(chan bool), gone: make(chan bool)}
	for _, a := range all {
		n, ok := a.(*net.IPNet)
		if !ok || !n.IP.IsLinkLocalUnicast() {
			continue
		}
		at := n.IP.String()
		if n.IP.To4() == nil {
			at += "%" + strconv.Itoa(i.Index) // a name may still mean the card from before
		}
		c := net.ListenConfig{Control: only(card)}
		if one, err := c.Listen(context.Background(), "tcp", net.JoinHostPort(at, strconv.Itoa(link.Port))); err == nil {
			l.all = append(l.all, one)
		} else if !strings.Contains(err.Error(), "assign") { // the address is still being checked
			l.Close()
			return nil, err
		}
	}
	if len(l.all) == 0 {
		return nil, errors.New(card + " has no address yet")
	}
	go l.watch(card, i.Index)
	for _, one := range l.all {
		go l.hear(one)
	}
	return l, nil
}

// cable gives the card if it is the one towards the computer and a computer is on
// its other end
func cable(card string) (*net.Interface, error) {
	i, err := net.InterfaceByName(card)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(i.HardwareAddr.String(), link.PhoneCard) {
		return nil, errors.New(card + " is not the card towards the computer")
	}
	if on := net.FlagUp | net.FlagRunning; i.Flags&on != on {
		return nil, errors.New("there is no computer on the cable")
	}
	return i, nil
}

// onCable listens on the new and the old kind of address at once
type onCable struct {
	all  []net.Listener
	come chan net.Conn
	over chan bool // nobody listens any more
	once sync.Once
	gone chan bool // the cable is out
}

func (l *onCable) hear(one net.Listener) {
	defer l.Close()
	for {
		c, err := one.Accept()
		if err != nil {
			return
		}
		if a, ok := c.RemoteAddr().(*net.TCPAddr); !ok || !a.IP.IsLinkLocalUnicast() {
			c.Close()
			continue
		}
		t := &talk{Conn: c, over: make(chan bool)}
		go func() {
			select {
			case <-l.gone:
				t.Close()
			case <-t.over:
			}
		}()
		select {
		case l.come <- t:
		case <-l.over:
			t.Close()
			return
		}
	}
}

func (l *onCable) watch(card string, index int) {
	for missed := 0; missed < 2; { // once can be a mistake
		time.Sleep(time.Second)
		if i, err := cable(card); err != nil || i.Index != index {
			missed++
		} else {
			missed = 0
		}
	}
	close(l.gone)
	l.Close()
}

func (l *onCable) Accept() (net.Conn, error) {
	select {
	case c := <-l.come:
		return c, nil
	case <-l.over:
		return nil, net.ErrClosed
	}
}

func (l *onCable) Close() error {
	l.once.Do(func() {
		close(l.over)
		for _, one := range l.all {
			one.Close()
		}
	})
	return nil
}

func (l *onCable) Addr() net.Addr { return l.all[0].Addr() }

// talk is one connection, which ends with the cable
type talk struct {
	net.Conn
	over chan bool
	once sync.Once
}

func (t *talk) Close() error {
	t.once.Do(func() { close(t.over) })
	return t.Conn.Close()
}
