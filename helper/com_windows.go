package main

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows offers its knowledge (WMI) and its updates as objects that scripts can
// ask by name. This is the smallest part of that which the helper needs. No
// script, no PowerShell, and the answers are the same in every language.

var (
	oleaut              = windows.NewLazySystemDLL("oleaut32.dll")
	ole                 = windows.NewLazySystemDLL("ole32.dll")
	coCreateInstance    = ole.NewProc("CoCreateInstance")
	clsidFromProgID     = ole.NewProc("CLSIDFromProgID")
	sysAllocStringLen   = oleaut.NewProc("SysAllocStringLen")
	sysStringLen        = oleaut.NewProc("SysStringLen")
	variantClear        = oleaut.NewProc("VariantClear")
	safeArrayGetDim     = oleaut.NewProc("SafeArrayGetDim")
	safeArrayGetLBound  = oleaut.NewProc("SafeArrayGetLBound")
	safeArrayGetUBound  = oleaut.NewProc("SafeArrayGetUBound")
	safeArrayGetElement = oleaut.NewProc("SafeArrayGetElement")
	safeArrayGetVartype = oleaut.NewProc("SafeArrayGetVartype")
	iidNull             windows.GUID
	iidDispatch         = windows.GUID{Data1: 0x00020400, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidEnumVariant      = windows.GUID{Data1: 0x00020404, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	errNothing          = errors.New("nothing there")
	_                   = [1]int{}[unsafe.Sizeof(variant{})-24] // a VARIANT has 24 bytes on 64-bit Windows, and nothing else is built
)

const (
	vtEmpty, vtNull, vtI2, vtI4, vtR4, vtR8, vtDate, vtBSTR, vtDispatch = 0, 1, 2, 3, 4, 5, 7, 8, 9
	vtError, vtBool, vtVariant, vtUnknown, vtDecimal                    = 10, 11, 12, 13, 14
	vtI1, vtUI1, vtUI2, vtUI4, vtI8, vtUI8, vtInt, vtUint               = 16, 17, 18, 19, 20, 21, 22, 23
	vtArray                                                             = 0x2000

	callMethod, getProperty, putProperty = 1, 2, 4
)

// variant is Windows' box for a value of any kind
type variant struct {
	kind uint16
	more [6]byte
	val  uint64
	_    uint64
}

// table is where the functions of an IDispatch object are. IEnumVARIANT has the
// same first three, then Next.
type table struct {
	queryInterface, addRef, release    uintptr
	next                               uintptr // IDispatch: GetTypeInfoCount
	getTypeInfo, getIDsOfNames, invoke uintptr
}

type object struct{ t *table }

func (o *object) release() {
	if o != nil {
		syscall.SyscallN(o.t.release, uintptr(unsafe.Pointer(o)))
	}
}

func code(r uintptr) error {
	if int32(r) < 0 {
		return fmt.Errorf("code %08x", uint32(r))
	}
	return nil
}

// comReady makes COM ready once, on a thread that stays for as long as the
// program runs. All other threads then belong to the same apartment.
var comReady = sync.OnceValue(func() error {
	c := make(chan error)
	go func() {
		runtime.LockOSThread()
		err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED)
		if err == windows.Errno(1) { // it was ready already
			err = nil
		}
		c <- err
		select {}
	}()
	return <-c
})

// apart runs f beside the caller. When ctx ends, the caller goes on and f is left
// to finish by itself: Windows has no way to break such a call off.
func apart[T any](ctx context.Context, f func() (T, error)) (T, error) {
	type both struct {
		v   T
		err error
	}
	if err := comReady(); err != nil {
		var none T
		return none, err
	}
	c := make(chan both, 1)
	go func() {
		var b both
		defer func() {
			if e := recover(); e != nil {
				b.err = fmt.Errorf("unexpected: %v", e)
			}
			c <- b
		}()
		b.v, b.err = f()
	}()
	select {
	case b := <-c:
		return b.v, b.err
	case <-ctx.Done():
		var none T
		return none, ctx.Err()
	}
}

func create(name string) (*object, error) {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	var class windows.GUID
	if r, _, _ := clsidFromProgID.Call(uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(&class))); int32(r) < 0 {
		return nil, code(r)
	}
	var o *object
	const inprocOrLocal = 1 | 4
	r, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&class)), 0, inprocOrLocal, uintptr(unsafe.Pointer(&iidDispatch)), uintptr(unsafe.Pointer(&o)))
	return o, code(r)
}

type dispParams struct {
	args  *variant
	named *int32
	n     uint32
	nn    uint32
}

type excepInfo struct {
	code, _            uint16
	source, text, file *uint16
	help               uint32
	_, _               uintptr
	scode              int32
}

func free(b *uint16) {
	if b != nil {
		v := variant{kind: vtBSTR, val: uint64(uintptr(unsafe.Pointer(b)))}
		variantClear.Call(uintptr(unsafe.Pointer(&v)))
	}
}

func box(a any) (v variant, err error) {
	switch a := a.(type) {
	case nil:
		v.kind = vtNull
	case int:
		v.kind, v.val = vtI4, uint64(uint32(int32(a)))
	case int64:
		v.kind, v.val = vtI4, uint64(uint32(int32(a)))
	case bool:
		if v.kind = vtBool; a {
			v.val = 0xffff
		}
	case string:
		u, err := windows.UTF16FromString(a)
		if err != nil {
			return v, err
		}
		b, _, _ := sysAllocStringLen.Call(uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1))
		if b == 0 {
			return v, errors.New("no memory")
		}
		v.kind, v.val = vtBSTR, uint64(b)
	case *object:
		v.kind, v.val = vtDispatch, uint64(uintptr(unsafe.Pointer(a)))
	default:
		err = fmt.Errorf("cannot pass a %T", a)
	}
	return
}

// call asks an object by name. An object in the answer belongs to the caller,
// who has to release it.
func (o *object) call(how uint16, name string, arg ...any) (any, error) {
	if o == nil {
		return nil, errNothing
	}
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	var id int32
	const neutral = 0x0400
	if r, _, _ := syscall.SyscallN(o.t.getIDsOfNames, uintptr(unsafe.Pointer(o)), uintptr(unsafe.Pointer(&iidNull)), uintptr(unsafe.Pointer(&n)), 1, neutral, uintptr(unsafe.Pointer(&id))); int32(r) < 0 {
		return nil, fmt.Errorf("%s: %w", name, code(r))
	}
	p := dispParams{n: uint32(len(arg))}
	args := make([]variant, len(arg)+1)
	defer func() {
		for i := range args {
			if args[i].kind == vtBSTR { // objects still belong to the caller
				variantClear.Call(uintptr(unsafe.Pointer(&args[i])))
			}
		}
	}()
	for i, a := range arg { // they go in backwards
		if args[len(arg)-1-i], err = box(a); err != nil {
			return nil, err
		}
	}
	p.args = &args[0]
	put := int32(-3)
	if how == putProperty {
		p.named, p.nn = &put, 1
	}
	var res variant
	var ex excepInfo
	r, _, _ := syscall.SyscallN(o.t.invoke, uintptr(unsafe.Pointer(o)), uintptr(id), uintptr(unsafe.Pointer(&iidNull)), neutral, uintptr(how),
		uintptr(unsafe.Pointer(&p)), uintptr(unsafe.Pointer(&res)), uintptr(unsafe.Pointer(&ex)), 0)
	runtime.KeepAlive(arg)
	if int32(r) < 0 {
		free(ex.source)
		free(ex.text)
		free(ex.file)
		if ex.scode != 0 {
			r = uintptr(uint32(ex.scode))
		}
		return nil, fmt.Errorf("%s: %w", name, code(r))
	}
	return unbox(&res), nil
}

func (o *object) get(name string, arg ...any) (any, error) {
	return o.call(callMethod|getProperty, name, arg...)
}

// object asks for something that is an object itself
func (o *object) object(name string, arg ...any) (*object, error) {
	v, err := o.get(name, arg...)
	if err != nil {
		return nil, err
	}
	if q, ok := v.(*object); ok && q != nil {
		return q, nil
	}
	return nil, fmt.Errorf("%s: %w", name, errNothing)
}

func (o *object) put(name string, v any) error {
	_, err := o.call(putProperty, name, v)
	return err
}

// unbox takes the value out and frees the box. Numbers become int64, dates and
// broken numbers float64, lists []any.
func unbox(v *variant) any {
	keep := false
	defer func() {
		if !keep {
			variantClear.Call(uintptr(unsafe.Pointer(v)))
		}
	}()
	if v.kind&vtArray != 0 && v.kind&0x4000 == 0 {
		return list(uintptr(v.val))
	}
	switch v.kind {
	case vtI1:
		return int64(int8(v.val))
	case vtI2:
		return int64(int16(v.val))
	case vtI4, vtInt, vtError:
		return int64(int32(v.val))
	case vtI8:
		return int64(v.val)
	case vtUI1:
		return int64(uint8(v.val))
	case vtUI2:
		return int64(uint16(v.val))
	case vtUI4, vtUint:
		return int64(uint32(v.val))
	case vtUI8:
		return int64(v.val)
	case vtDecimal: // a size of an update, only as a whole number
		if v.more == [6]byte{} {
			return int64(v.val)
		}
	case vtR4:
		return float64(*(*float32)(unsafe.Pointer(&v.val)))
	case vtR8, vtDate:
		return *(*float64)(unsafe.Pointer(&v.val))
	case vtBool:
		return uint16(v.val) != 0
	case vtBSTR:
		if v.val == 0 {
			return ""
		}
		p := *(**uint16)(unsafe.Pointer(&v.val))
		n, _, _ := sysStringLen.Call(uintptr(unsafe.Pointer(p)))
		return windows.UTF16ToString(unsafe.Slice(p, n))
	case vtDispatch:
		keep = true
		return *(**object)(unsafe.Pointer(&v.val))
	case vtUnknown:
		o := *(**object)(unsafe.Pointer(&v.val))
		if o == nil {
			return nil
		}
		var d *object
		syscall.SyscallN(o.t.queryInterface, uintptr(unsafe.Pointer(o)), uintptr(unsafe.Pointer(&iidDispatch)), uintptr(unsafe.Pointer(&d)))
		if d == nil {
			return nil
		}
		return d
	}
	return nil
}

func list(a uintptr) (all []any) {
	if a == 0 {
		return nil
	}
	if d, _, _ := safeArrayGetDim.Call(a); d != 1 {
		return nil
	}
	var from, to int32
	var kind uint16
	safeArrayGetLBound.Call(a, 1, uintptr(unsafe.Pointer(&from)))
	safeArrayGetUBound.Call(a, 1, uintptr(unsafe.Pointer(&to)))
	safeArrayGetVartype.Call(a, uintptr(unsafe.Pointer(&kind)))
	for i := from; i <= to && len(all) < 1000; i++ {
		var v variant
		into := unsafe.Pointer(&v.val)
		if v.kind = kind; kind == vtVariant {
			v.kind, into = vtEmpty, unsafe.Pointer(&v)
		}
		if r, _, _ := safeArrayGetElement.Call(a, uintptr(unsafe.Pointer(&i)), uintptr(into)); int32(r) < 0 {
			return
		}
		all = append(all, unbox(&v))
	}
	return
}

// each goes through a collection
func (o *object) each(f func(*object) error) error {
	v, err := o.enum()
	if err != nil {
		return err
	}
	defer v.release()
	for {
		var item variant
		var n uint32
		r, _, _ := syscall.SyscallN(v.t.next, uintptr(unsafe.Pointer(v)), 1, uintptr(unsafe.Pointer(&item)), uintptr(unsafe.Pointer(&n)))
		if err := code(r); err != nil {
			return err
		}
		if n == 0 {
			return nil
		}
		if q, ok := unbox(&item).(*object); ok && q != nil {
			err := f(q)
			q.release()
			if err != nil {
				return err
			}
		}
	}
}

// enum is like get for the one answer that is no IDispatch
func (o *object) enum() (*object, error) {
	newEnum := int32(-4) // the number of _NewEnum everywhere
	var res variant
	var p dispParams
	r, _, _ := syscall.SyscallN(o.t.invoke, uintptr(unsafe.Pointer(o)), uintptr(newEnum), uintptr(unsafe.Pointer(&iidNull)), 0x0400, callMethod|getProperty,
		uintptr(unsafe.Pointer(&p)), uintptr(unsafe.Pointer(&res)), 0, 0)
	if err := code(r); err != nil {
		return nil, err
	}
	defer variantClear.Call(uintptr(unsafe.Pointer(&res)))
	u := *(**object)(unsafe.Pointer(&res.val))
	if u == nil || res.kind != vtUnknown && res.kind != vtDispatch {
		return nil, errNothing
	}
	var e *object
	r, _, _ = syscall.SyscallN(u.t.queryInterface, uintptr(unsafe.Pointer(u)), uintptr(unsafe.Pointer(&iidEnumVariant)), uintptr(unsafe.Pointer(&e)))
	if err := code(r); err != nil {
		return nil, err
	}
	return e, nil
}
