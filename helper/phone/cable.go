package phone

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"bytesos/phone/link"
)

// Listen waits for the helper on the cable and nowhere else. card is the name of
// the phone's network card towards the computer.
//
// The listener belongs to the card itself (see only). An address would not be
// enough, because Linux answers on every card for the addresses of all its cards,
// so the Wi-Fi could come in. It takes only callers whose address cannot come
// through a router, and ends by itself, together with every talk over it, when the
// cable is out or the card is switched off. Call it again then. While the cable is
// out there is nothing that listens.
func Listen(card string) (net.Listener, error) {
	i, err := cable(card)
	if err != nil {
		return nil, err
	}
	c := net.ListenConfig{Control: only(card)}
	in, err := c.Listen(context.Background(), "tcp", ":"+strconv.Itoa(link.Port))
	if err != nil {
		return nil, err
	}
	l := &onCable{Listener: in, over: make(chan bool), gone: make(chan bool)}
	go l.watch(card, i.Index)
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

type onCable struct {
	net.Listener
	over  chan bool // nobody listens any more
	once  sync.Once
	gone  chan bool // the cable is out
	talks atomic.Int32
}

func (l *onCable) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if a, ok := c.RemoteAddr().(*net.TCPAddr); !ok || !a.IP.IsLinkLocalUnicast() {
			c.Close()
			continue
		}
		l.talks.Add(1)
		t := &talk{Conn: c, over: make(chan bool)}
		go func() {
			defer l.talks.Add(-1)
			select {
			case <-l.gone:
				t.Close()
			case <-t.over:
			}
		}()
		return t, nil
	}
}

// watch looks after the cable as long as somebody listens or talks over it
func (l *onCable) watch(card string, index int) {
	for missed := 0; missed < 2; { // once can be a mistake
		time.Sleep(time.Second)
		if i, err := cable(card); err != nil || i.Index != index {
			missed++
		} else {
			missed = 0
		}
		select {
		case <-l.over:
			if l.talks.Load() == 0 {
				return
			}
		default:
		}
	}
	close(l.gone)
	l.Close()
}

func (l *onCable) Close() (err error) {
	l.once.Do(func() {
		close(l.over)
		err = l.Listener.Close()
	})
	return
}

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
