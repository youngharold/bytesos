package door

import "fmt"

// Put adds one file to what the kernel unpacks when it starts, in the form that it
// wants to have (cpio, "newc"). at is how much lies there already.
func Put(b []byte, at int, name, data string, mode int) []byte {
	fill := func() { b = append(b, make([]byte, (4-(at+len(b))%4)%4)...) }
	fill()
	b = fmt.Appendf(b, "070701%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%s\x00", 1, mode, 0, 0, 1, 0, len(data), 0, 0, 0, 0, len(name)+1, 0, name)
	fill()
	b = append(b, data...)
	fill()
	return b
}

// End says that nothing comes any more
func End(b []byte, at int) []byte { return Put(b, at, "TRAILER!!!", "", 0) }
