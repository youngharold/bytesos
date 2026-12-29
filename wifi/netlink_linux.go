// SPDX-License-Identifier: GPL-2.0-only
package wifi

import (
	"bytes"
	"encoding/binary"
	"errors"
	"syscall"
	"time"
	"unsafe"
)

// The numbers of the kernel's interface for Wi-Fi, from nl80211.h
const (
	cmdSetInterface  = 6
	cmdSetKey        = 10
	cmdNewKey        = 11
	cmdStartAP       = 15
	cmdGetStation    = 17
	cmdSetStation    = 18
	cmdNewStation    = 19
	cmdDelStation    = 20
	cmdGetScan       = 32
	cmdTriggerScan   = 33
	cmdScanResults   = 34
	cmdScanAborted   = 35
	cmdConnect       = 46
	cmdRoam          = 47
	cmdDisconnect    = 48
	cmdSetNetns      = 49
	cmdRegisterFrame = 58
	cmdFrame         = 59

	attrWiphy          = 1
	attrIfindex        = 3
	attrIftype         = 5
	attrMAC            = 6
	attrBeaconInterval = 12
	attrDTIM           = 13
	attrBeaconHead     = 14
	attrBeaconTail     = 15
	attrStaAID         = 16
	attrStaListen      = 18
	attrStaRates       = 19
	attrFreq           = 38
	attrIE             = 42
	attrScanSSIDs      = 45
	attrBSS            = 47
	attrFrame          = 51
	attrSSID           = 52
	attrAuthType       = 53
	attrReason         = 54
	attrStaFlags       = 67
	attrControlPort    = 68
	attrPrivacy        = 70
	attrStatus         = 72
	attrPairCiphers    = 73
	attrGroupCipher    = 74
	attrWPAVersions    = 75
	attrAKM            = 76
	attrKey            = 80
	attrFrameMatch     = 91
	attrFrameType      = 101
	attrHiddenSSID     = 126
	attrChannelWidth   = 159
	attrSocketOwner    = 204
	attrNetns          = 219

	keyData, keyIndex, keyCipher, keySeq, keyDefault = 1, 2, 3, 4, 5
	bssID, bssFreq, bssElements, bssSignal           = 1, 2, 6, 7

	authorized = 1 << 1

	suiteCCMP, suitePSK = 0x000fac04, 0x000fac02
	eapolType           = 0x888e
)

var native = binary.NativeEndian

func u16(v int) []byte { return native.AppendUint16(nil, uint16(v)) }
func u32(v int) []byte { return native.AppendUint32(nil, uint32(v)) }

func attr(kind int, data ...[]byte) []byte {
	b := bytes.Join(data, nil)
	b = append(append(u16(len(b)+4), u16(kind)...), b...)
	return append(b, make([]byte, (4-len(b)%4)%4)...)
}
func nest(kind int, inner ...[]byte) []byte { return attr(kind|0x8000, inner...) }

// find takes one attribute out. nil means that it is not there.
func find(b []byte, kind int) []byte {
	for len(b) >= 4 {
		n := int(native.Uint16(b))
		if n < 4 || n > len(b) {
			return nil
		}
		if int(native.Uint16(b[2:]))&0x3fff == kind {
			return b[4:n:n]
		}
		b = b[min((n+3)&^3, len(b)):]
	}
	return nil
}

// kernel is the way to the kernel's Wi-Fi for one network card
type kernel struct {
	cmd, evt int
	family   int
	seq      uint32
	index    int
	buf      []byte
}

func netlink() (int, error) {
	s, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, 16)
	if err == nil {
		err = syscall.Bind(s, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK})
	}
	return s, err
}

func newKernel(index int) (*kernel, error) {
	k := &kernel{index: index, buf: make([]byte, 65536)}
	var err1, err2 error
	k.cmd, err1 = netlink()
	k.evt, err2 = netlink()
	if err := errors.Join(err1, err2); err != nil {
		return nil, err
	}
	syscall.SetsockoptTimeval(k.cmd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &syscall.Timeval{Sec: 10})
	var groups []int
	k.family = 16 // the one that knows the others
	err := k.ask(3, 0, attr(2, []byte("nl80211\x00")), func(_ int, b []byte) {
		if f := find(b, 1); len(f) == 2 {
			k.family = int(native.Uint16(f))
		}
		all := find(b, 7)
		for i := 1; i < 32; i++ {
			g := find(all, i)
			name, id := string(bytes.TrimRight(find(g, 1), "\x00")), find(g, 2)
			if (name == "scan" || name == "mlme") && len(id) == 4 {
				groups = append(groups, int(native.Uint32(id)))
			}
		}
	})
	if err != nil || k.family == 16 || len(groups) != 2 {
		k.close()
		return nil, errors.New("this kernel has no Wi-Fi")
	}
	for _, g := range groups {
		if err := syscall.SetsockoptInt(k.evt, 270, 1, g); err != nil { // SOL_NETLINK, NETLINK_ADD_MEMBERSHIP
			k.close()
			return nil, err
		}
	}
	return k, nil
}

func (k *kernel) close() { syscall.Close(k.cmd); syscall.Close(k.evt) }

const dump = 0x300

// ask sends one command for our network card and waits until the kernel has done it
func (k *kernel) ask(cmd, flags int, attrs []byte, fn func(cmd int, b []byte)) error {
	if k.family != 16 {
		attrs = append(attr(attrIfindex, u32(k.index)), attrs...)
	}
	if flags != dump {
		flags |= 4 // say when it is done
	}
	k.seq++
	b := append(append(u32(20+len(attrs)), u16(k.family)...), u16(flags|1)...)
	b = append(append(b, u32(int(k.seq))...), 0, 0, 0, 0, byte(cmd), 1, 0, 0)
	if err := syscall.Sendto(k.cmd, append(b, attrs...), 0, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK}); err != nil {
		return err
	}
	for {
		n, _, err := syscall.Recvfrom(k.cmd, k.buf, 0)
		if err == syscall.EINTR {
			continue
		} else if err != nil {
			return err
		}
		for b := k.buf[:n]; len(b) >= 16; {
			l := int(native.Uint32(b))
			if l < 16 || l > len(b) {
				break
			}
			m := b[:l]
			b = b[min((l+3)&^3, len(b)):]
			if native.Uint32(m[8:]) != k.seq {
				continue
			}
			switch t := native.Uint16(m[4:]); {
			case t == 3:
				return nil
			case t == 2 && l >= 20:
				if e := int32(native.Uint32(m[16:])); e != 0 {
					return syscall.Errno(-e)
				}
				return nil
			case fn != nil && l >= 20:
				fn(int(m[16]), m[20:])
			}
		}
	}
}

type event struct {
	cmd  int
	data []byte
}

const lost = -1 // the command of an event that says that some did not arrive

// listen passes on what one socket of the kernel says about our card, until it is closed
func (k *kernel) listen(socket int, to chan<- event) {
	b := make([]byte, 65536)
	for {
		n, _, err := syscall.Recvfrom(socket, b, 0)
		switch {
		case err == syscall.EINTR || err == syscall.EAGAIN:
		case err == syscall.ENOBUFS:
			to <- event{cmd: lost}
		case err != nil:
			close(to)
			return
		case n >= 20 && int(native.Uint16(b[4:])) == k.family && int(native.Uint32(b)) <= n:
			d := bytes.Clone(b[20:max(20, native.Uint32(b))])
			if i := find(d, attrIfindex); len(i) == 4 && int(native.Uint32(i)) == k.index {
				to <- event{int(b[16]), d}
			}
		}
	}
}

func (k *kernel) key(mac []byte, index int, key, seq []byte) error {
	a := append(attr(keyData, key), attr(keyCipher, u32(suiteCCMP))...)
	a = append(a, attr(keyIndex, []byte{byte(index)})...)
	if seq != nil {
		a = append(a, attr(keySeq, seq)...)
	}
	a = nest(attrKey, a)
	if mac != nil {
		a = append(attr(attrMAC, mac), a...)
	}
	return k.ask(cmdNewKey, 0, a, nil)
}

func (k *kernel) authorize(mac []byte) error {
	return k.ask(cmdSetStation, 0, append(attr(attrMAC, mac), attr(attrStaFlags, u32(authorized), u32(authorized))...), nil)
}

// packets is the socket for the messages about keys
func packets(index int) (int, error) {
	s, err := syscall.Socket(syscall.AF_PACKET, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, int(big16(eapolType)))
	if err == nil {
		err = syscall.Bind(s, &syscall.SockaddrLinklayer{Protocol: big16(eapolType), Ifindex: index})
	}
	return s, err
}

func big16(v uint16) uint16 { return native.Uint16(binary.BigEndian.AppendUint16(nil, v)) }

func sendTo(s, index int, mac [6]byte, b []byte) error {
	to := &syscall.SockaddrLinklayer{Protocol: big16(eapolType), Ifindex: index, Halen: 6}
	copy(to.Addr[:], mac[:])
	return syscall.Sendto(s, b, 0, to)
}

type packet struct {
	from [6]byte
	data []byte
}

func receive(s int, to chan<- packet) {
	b := make([]byte, 4096)
	for {
		n, from, err := syscall.Recvfrom(s, b, 0)
		if err == syscall.EINTR || err == syscall.EAGAIN || err == syscall.ENETDOWN {
			time.Sleep(10 * time.Millisecond)
			continue
		} else if err != nil {
			close(to)
			return
		}
		if l, ok := from.(*syscall.SockaddrLinklayer); ok && l.Halen == 6 && l.Pkttype == 0 {
			to <- packet{[6]byte(l.Addr[:6]), bytes.Clone(b[:n])}
		}
	}
}

// flags switches the card on or off
func flags(name string, on bool) error {
	s, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(s)
	var r [40]byte
	copy(r[:15], name)
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(s), syscall.SIOCGIFFLAGS, uintptr(unsafe.Pointer(&r))); e != 0 {
		return e
	}
	f := native.Uint16(r[16:])
	if on == (f&syscall.IFF_UP != 0) {
		return nil
	}
	native.PutUint16(r[16:], f^syscall.IFF_UP)
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(s), syscall.SIOCSIFFLAGS, uintptr(unsafe.Pointer(&r))); e != 0 {
		return e
	}
	return nil
}
