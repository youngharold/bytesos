// SPDX-License-Identifier: GPL-2.0-only

package matter

import (
	"errors"
	"strconv"
	"strings"
)

// Code is what stands on a setup code: the secret for the first contact and a
// hint which device in the house it belongs to.
type Code struct {
	Passcode      uint32
	Discriminator uint16 // 12 bits, or only the upper 4 of them if Short
	Short         bool
}

// ParseCode reads the 11 (or 21) digits that an app shows when it shares a
// device, or the text of a QR code that begins with "MT:".
func ParseCode(text string) (Code, error) {
	text = strings.ToUpper(strings.TrimSpace(text))
	var c Code
	var err error
	if rest, ok := strings.CutPrefix(text, "MT:"); ok {
		c, err = parseQR(rest)
	} else {
		c, err = parseDigits(text)
	}
	if err == nil && !goodPasscode(c.Passcode) {
		err = errors.New("passcode is not allowed")
	}
	if err != nil {
		return Code{}, because(ErrCode, err)
	}
	return c, nil
}

// goodPasscode refuses the numbers that the standard forbids because everybody
// would guess them.
func goodPasscode(p uint32) bool {
	return p >= 1 && p <= 99999998 && p%11111111 != 0 && p != 12345678 && p != 87654321
}

func parseDigits(text string) (Code, error) {
	digits := strings.NewReplacer("-", "", " ", "").Replace(text)
	if len(digits) != 11 && len(digits) != 21 {
		return Code{}, errors.New("wrong number of digits")
	}
	if !verhoeffGood(digits) {
		return Code{}, errors.New("check digit does not fit")
	}
	first := digits[0] - '0'
	long := first&4 != 0
	if first > 7 || long != (len(digits) == 21) {
		return Code{}, errors.New("first digit does not fit")
	}
	// Five digits hold 2 bits of the discriminator and 14 of the passcode, four
	// more the other 13. The digits were checked above, so Atoi cannot fail.
	low, _ := strconv.Atoi(digits[1:6])
	high, _ := strconv.Atoi(digits[6:10])
	if low > 0xffff || high > 0x1fff {
		return Code{}, errors.New("number too large")
	}
	return Code{
		Passcode:      uint32(high)<<14 | uint32(low)&0x3fff,
		Discriminator: uint16(first&3)<<2 | uint16(low>>14),
		Short:         true,
	}, nil
}

// The last digit is a Verhoeff check digit: a calculation in the group of the
// turns and flips of a pentagon, which finds every single wrong digit and every
// swap of two neighbours.
func verhoeffTimes(a, b int) int {
	switch {
	case a < 5 && b < 5:
		return (a + b) % 5
	case a < 5:
		return 5 + (a+b)%5
	case b < 5:
		return 5 + (a-b)%5
	default:
		return (a - b + 5) % 5
	}
}

func verhoeffGood(digits string) bool {
	turn := [10]int{1, 5, 7, 6, 2, 8, 3, 0, 9, 4}
	sum := 0
	for i := range len(digits) {
		c := digits[len(digits)-1-i]
		if c < '0' || c > '9' {
			return false
		}
		d := int(c - '0')
		for range i % 8 {
			d = turn[d]
		}
		sum = verhoeffTimes(sum, d)
	}
	return sum == 0
}

const base38 = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ-."

// unBase38 turns 5 characters into 3 bytes, a rest of 4 into 2, of 2 into 1.
func unBase38(text string) ([]byte, error) {
	var out []byte
	for len(text) > 0 {
		n := min(5, len(text))
		size := [6]int{2: 1, 4: 2, 5: 3}[n]
		v := 0
		for i := n - 1; i >= 0; i-- {
			d := strings.IndexByte(base38, text[i])
			if d < 0 {
				return nil, errors.New("character that a code never has")
			}
			v = v*38 + d
		}
		if size == 0 || v >= 1<<(8*size) {
			return nil, errors.New("code is cut off")
		}
		for range size {
			out = append(out, byte(v))
			v >>= 8
		}
		text = text[n:]
	}
	return out, nil
}

func parseQR(text string) (Code, error) {
	if len(text) > 200 {
		return Code{}, errors.New("code too long")
	}
	b, err := unBase38(text)
	if err != nil {
		return Code{}, err
	}
	if len(b) < 11 {
		return Code{}, errors.New("code too short")
	}
	// 88 bits, the lowest first: version 3, maker 16, product 16, flow 2, ways
	// to find it 8, discriminator 12, passcode 27, padding 4.
	bits := func(from, count int) (v uint32) {
		for i := range count {
			at := from + i
			v |= uint32(b[at/8]>>(at%8)&1) << i
		}
		return v
	}
	if bits(0, 3) != 0 || bits(84, 4) != 0 {
		return Code{}, errors.New("unknown version of code")
	}
	return Code{Discriminator: uint16(bits(45, 12)), Passcode: bits(57, 27)}, nil
}
