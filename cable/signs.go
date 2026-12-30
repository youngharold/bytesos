package cable

import (
	"errors"
	"io"
	"strings"
)

// A computer that starts from a phone cannot say anything before its network works, and that comes
// last. But the phone sees which places of its drive are read. So BytesOS reads one certain place
// for each thing that it wants to say. They lie in the empty part of the drive, where no BIOS
// and no other system has a reason to look, and nothing is written anywhere.

const (
	SignsAt  = 512 << 20 // bytes from the beginning of the drive
	SignStep = 64 << 10  // so far apart that the phone's kernel never reads two at once
	Signs    = 2048
)

const (
	SignRuns    = iota // the first program of BytesOS runs
	SignAwake          // it has tried all drivers
	SignSeen           // and has looked at the computer
	signDrivers = 16   // from here on two for each driver
)

const mostDrivers = (Signs - signDrivers) / 2

// SignBegins is for a driver that is about to look at its part of the computer, and SignDone for one that
// came back. n is its place in the list of all drivers, and -1 is no sign
func SignBegins(n int) int {
	if n < 0 || n >= mostDrivers {
		return -1
	}
	return signDrivers + 2*n
}

func SignDone(n int) int {
	if n = SignBegins(n); n >= 0 {
		n++
	}
	return n
}

// DriverOf is the other way round
func DriverOf(sign int) (n int, done, ok bool) {
	if sign < signDrivers || sign >= Signs {
		return 0, false, false
	}
	return (sign - signDrivers) / 2, (sign-signDrivers)%2 == 1, true
}

// Drivers is the list that comes with a drive
func Drivers(f io.ReaderAt) ([]string, error) {
	i, err := openImage(f)
	if err != nil {
		return nil, err
	}
	b, err := i.file("plug/drivers")
	if err != nil {
		return nil, err
	}
	all := strings.Fields(string(b))
	if len(all) > mostDrivers {
		return nil, errors.New("too many drivers")
	}
	return all, nil
}
