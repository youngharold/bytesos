// SPDX-License-Identifier: GPL-2.0-only
package wifi

import (
	"bytes"
	"crypto/aes"
	"encoding/binary"
)

// wrap is the other way round, RFC 3394. Only a router needs it, and the tests.
func wrap(kek, in []byte) []byte { // RFC 3394, the other way round
	c, _ := aes.NewCipher(kek)
	n, a, b, out := len(in)/8, uint64(0xa6a6a6a6a6a6a6a6), make([]byte, 16), bytes.Clone(in)
	for j := 0; j < 6; j++ {
		for i := 1; i <= n; i++ {
			binary.BigEndian.PutUint64(b, a)
			copy(b[8:], out[(i-1)*8:i*8])
			c.Encrypt(b, b)
			a = binary.BigEndian.Uint64(b) ^ uint64(n*j+i)
			copy(out[(i-1)*8:], b[8:])
		}
	}
	return append(binary.BigEndian.AppendUint64(nil, a), out...)
}
