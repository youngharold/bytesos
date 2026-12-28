// The little things that the test of the gadget needs and that a small system does
// not have: usb-test.sh runs this in a virtual computer, never on the phone.
package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

func main() {
	log.SetFlags(0)
	a := append(os.Args, "", "", "", "")
	var err error
	switch filepath.Base(a[0]) + " " + a[1] {
	case "ip link": // ip link set CARD up|down
		err = flags(a[3], a[4] == "up")
	case "cable give": // give CARD PID: the card goes to the network of that process
		err = give(a[2], a[3])
	case "cable own": // own CARD: which IPv6 and IPv4 addresses it has
		err = own(a[2])
	case "cable windows": // what Windows asks a new device
		err = windows()
	case "cable listen": // listen NETWORK ADDRESS
		var l net.Listener
		if l, err = net.Listen(a[2], a[3]); err == nil {
			for {
				if c, e := l.Accept(); e == nil {
					c.Close()
				}
			}
		}
	case "cable call": // call NETWORK ADDRESS [FROM]
		d := net.Dialer{Timeout: 3 * time.Second}
		var c net.Conn
		if c, err = d.Dial(a[2], a[3]); err == nil {
			c.Close()
			fmt.Println("yes")
		}
	case "cable old": // old CARD ADDRESS OTHER MAC: an IPv4 address, and the way to another one
		err = old(a[2], a[3], a[4], a[5])
	case "cable lo": // lo ADDRESS: one more address of this machine
		err = address("lo", a[2])
	case "cable eject": // eject DISK
		var f *os.File
		if f, err = os.OpenFile(a[2], os.O_RDONLY|syscall.O_NONBLOCK, 0); err == nil {
			ioctl(f.Fd(), 0x5381, 0) // Linux keeps the door of an open drive shut
			err = ioctl(f.Fd(), 0x5309, 0)
		}
	case "cable insmod":
		for _, m := range a[2:] {
			if m == "" {
				continue
			}
			var b []byte
			name, with, _ := strings.Cut(m, ",")
			if b, err = os.ReadFile(name); err != nil {
				break
			}
			p, _ := syscall.BytePtrFromString(with)
			if _, _, e := syscall.Syscall(syscall.SYS_INIT_MODULE, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), uintptr(unsafe.Pointer(p))); e != 0 && e != syscall.EEXIST {
				log.Print(name, ": ", e)
			}
		}
	case "cable halt":
		syscall.Sync()
		err = syscall.Reboot(syscall.LINUX_REBOOT_CMD_POWER_OFF)
	default:
		err = errors.New("what?")
	}
	if err != nil {
		log.Fatal(strings.Join(os.Args, " "), ": ", err)
	}
}

func ioctl(fd uintptr, what uintptr, with uintptr) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, what, with); e != 0 {
		return e
	}
	return nil
}

func ask(what uintptr, b []byte) error {
	s, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(s)
	return ioctl(uintptr(s), what, uintptr(unsafe.Pointer(&b[0])))
}

func flags(card string, up bool) error {
	b := make([]byte, 40)
	copy(b, card)
	if err := ask(syscall.SIOCGIFFLAGS, b); err != nil {
		return err
	}
	f := binary.LittleEndian.Uint16(b[16:]) &^ syscall.IFF_UP
	if up {
		f |= syscall.IFF_UP
	}
	binary.LittleEndian.PutUint16(b[16:], f)
	return ask(syscall.SIOCSIFFLAGS, b)
}

func in4(b []byte, ip string) {
	binary.LittleEndian.PutUint16(b, syscall.AF_INET)
	copy(b[4:], net.ParseIP(ip).To4())
}

func address(card, ip string) error {
	b := make([]byte, 40)
	copy(b, card)
	in4(b[16:], ip)
	if err := ask(syscall.SIOCSIFADDR, b); err != nil {
		return err
	}
	return flags(card, true)
}

func old(card, ip, other, mac string) error {
	if err := address(card, ip); err != nil {
		return err
	}
	way := make([]byte, 120) // struct rtentry
	in4(way[8:], other)
	in4(way[24:], "0.0.0.0")
	in4(way[40:], "255.255.255.255")
	binary.LittleEndian.PutUint16(way[56:], 1|4) // up, one host
	name := append([]byte(card), 0)
	*(*uintptr)(unsafe.Pointer(&way[88])) = uintptr(unsafe.Pointer(&name[0]))
	if err := ask(syscall.SIOCADDRT, way); err != nil {
		return fmt.Errorf("the way: %w", err)
	}
	m, err := net.ParseMAC(mac)
	if err != nil {
		return err
	}
	arp := make([]byte, 68) // struct arpreq
	in4(arp, other)
	binary.LittleEndian.PutUint16(arp[16:], syscall.ARPHRD_ETHER)
	copy(arp[18:], m)
	binary.LittleEndian.PutUint32(arp[32:], 2|4) // complete, stays
	copy(arp[52:], card)
	return ask(0x8955, arp)
}

func give(card, pid string) error {
	i, err := net.InterfaceByName(card)
	if err != nil {
		return err
	}
	p, err := strconv.Atoi(pid)
	if err != nil {
		return err
	}
	s, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW, syscall.NETLINK_ROUTE)
	if err != nil {
		return err
	}
	defer syscall.Close(s)
	b := make([]byte, 40)
	e := binary.LittleEndian
	e.PutUint32(b, 40)
	e.PutUint16(b[4:], syscall.RTM_NEWLINK)
	e.PutUint16(b[6:], syscall.NLM_F_REQUEST|syscall.NLM_F_ACK)
	e.PutUint32(b[20:], uint32(i.Index))
	e.PutUint16(b[32:], 8)
	e.PutUint16(b[34:], 19) // IFLA_NET_NS_PID
	e.PutUint32(b[36:], uint32(p))
	if err := syscall.Sendto(s, b, 0, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK}); err != nil {
		return err
	}
	r := make([]byte, 4096)
	n, _, err := syscall.Recvfrom(s, r, 0)
	if err == nil && n >= 20 && e.Uint32(r[16:]) != 0 {
		err = syscall.Errno(-int32(e.Uint32(r[16:])))
	}
	return err
}

func own(card string) error {
	i, err := net.InterfaceByName(card)
	if err != nil {
		return err
	}
	all, err := i.Addrs()
	for _, a := range all {
		fmt.Println(a)
	}
	return err
}

// windows asks what Windows asks when it sees a device for the first time
func windows() error {
	all, _ := filepath.Glob("/sys/bus/usb/devices/*/idProduct")
	for _, f := range all {
		dir := filepath.Dir(f)
		read := func(n string) string {
			b, _ := os.ReadFile(filepath.Join(dir, n))
			return strings.TrimSpace(string(b))
		}
		if read("idVendor") != "1d6b" || read("product") != "BytesOS helper" {
			continue
		}
		bus, _ := strconv.Atoi(read("busnum"))
		dev, _ := strconv.Atoi(read("devnum"))
		d, err := os.OpenFile(fmt.Sprintf("/dev/bus/usb/%03d/%03d", bus, dev), os.O_RDWR, 0)
		if err != nil {
			return err
		}
		defer d.Close()
		get := func(kind, what byte, value, index uint16, long int) ([]byte, error) {
			b := make([]byte, long)
			q := struct {
				kind, what          byte
				value, index, long_ uint16
				wait                uint32
				data                unsafe.Pointer
			}{kind, what, value, index, uint16(long), 2000, unsafe.Pointer(&b[0])}
			n, _, e := syscall.Syscall(syscall.SYS_IOCTL, d.Fd(), 0xc0185500, uintptr(unsafe.Pointer(&q)))
			if e != 0 {
				return nil, e
			}
			return b[:n], nil
		}
		s, err := get(0x80, 6, 0x03ee, 0, 18)
		if err != nil || len(s) != 18 || !bytes.Equal(s[2:16], []byte("M\x00S\x00F\x00T\x001\x000\x000\x00")) {
			return fmt.Errorf("the sign for Windows is missing: %q %v", s, err)
		}
		c, err := get(0xc0, s[16], 0, 4, 256)
		if err != nil {
			return fmt.Errorf("no kinds of interfaces: %w", err)
		}
		found := ""
		for at := 16; at+24 <= len(c); at += 24 {
			found += fmt.Sprintf("interface %d: %s ", c[at], strings.TrimRight(string(c[at+2:at+10]), "\x00"))
		}
		fmt.Printf("maker %s product %s version %s class %s serial %s; %s\n", read("idVendor"), read("idProduct"), read("bcdDevice"), read("bDeviceClass"), read("serial"), found)
		return nil
	}
	return errors.New("there is no such device")
}
