// SPDX-License-Identifier: GPL-2.0-only

package matter

import (
	"context"
	"errors"
	"fmt"
)

// The interaction model: a device has endpoints (a bridge has one per lamp), an
// endpoint has clusters (abilities), and a cluster has attributes to read and
// commands to give.

const (
	opStatusResponse = 0x01
	opRead           = 0x02
	opReport         = 0x05
	opInvoke         = 0x08
	opInvokeResponse = 0x09

	everyEndpoint = -1

	revisionTag = 0xff
	revision    = 11 // of the interaction model; what devices of 2023 and later know

	maxReports = 256
	maxValues  = 8192
	maxBytes   = 256 << 10
)

type path struct {
	endpoint  int // or everyEndpoint
	cluster   uint32
	attribute uint32
}

type value struct {
	path
	data element
}

// answerStatus is the code with which a device refuses something.
type answerStatus struct{ code, cluster uint64 }

func (s answerStatus) Error() string {
	return fmt.Sprintf("the device answered with status %#x/%#x", s.code, s.cluster)
}

const statusBusy = 0x9c

func refused(s answerStatus) error {
	if s.code == statusBusy {
		return because(ErrBusy, s)
	}
	return because(ErrRefused, s)
}

// readRequest asks for attributes. If it is filtered, the device shows of its
// lists per fabric only the part of ours.
func readRequest(filtered bool, paths ...path) []byte {
	var w tlvWriter
	w.open(noTag, kindStruct)
	w.open(0, kindArray)
	for _, p := range paths {
		w.open(noTag, kindList)
		if p.endpoint != everyEndpoint {
			w.uint(2, uint64(p.endpoint))
		}
		w.uint(3, uint64(p.cluster))
		w.uint(4, uint64(p.attribute))
		w.close()
	}
	w.close()
	w.bool(3, filtered)
	w.uint(revisionTag, revision)
	w.close()
	return w.b
}

// read asks for attributes. Those that do not exist are missing in the result.
func (s *session) read(ctx context.Context, paths ...path) ([]value, error) {
	return s.readReports(ctx, readRequest(true, paths...))
}

func (s *session) readReports(ctx context.Context, request []byte) ([]value, error) {
	x := s.exchange()
	defer x.close()
	m, err := x.ask(ctx, protocolInteraction, opRead, request)
	if err != nil {
		return nil, err
	}
	var values []value
	size := 0
	for range maxReports {
		e, err := expectAnswer(m, opReport)
		if err != nil {
			return nil, err
		}
		size += len(m.payload)
		if values, err = collect(values, e.get(1)); err != nil || len(values) > maxValues || size > maxBytes {
			return nil, because(ErrStrange, errMessage)
		}
		more, quiet := e.get(3).isTrue(), e.get(4).isTrue()
		if !more && quiet {
			return values, nil
		}
		if !more {
			// Only a courtesy to the device: everything is here already.
			x.post(ctx, protocolInteraction, opStatusResponse, statusResponse(0))
			return values, nil
		}
		if m, err = x.ask(ctx, protocolInteraction, opStatusResponse, statusResponse(0)); err != nil {
			return nil, err
		}
	}
	return nil, because(ErrStrange, errors.New("report without end"))
}

func statusResponse(code uint64) []byte {
	var w tlvWriter
	w.open(noTag, kindStruct)
	w.uint(0, code)
	w.uint(revisionTag, revision)
	w.close()
	return w.b
}

func expectAnswer(m message, op byte) (element, error) {
	if m.protocol != protocolInteraction || m.op != op && m.op != opStatusResponse {
		return element{}, because(ErrStrange, errMessage)
	}
	e, err := readTLV(m.payload)
	if err != nil || e.kind != kindStruct {
		return element{}, because(ErrStrange, errMessage)
	}
	if m.op == opStatusResponse {
		code, _ := e.get(0).uint(0xff)
		return element{}, refused(answerStatus{code: code})
	}
	return e, nil
}

// collect adds the attributes of one report. A long list comes in pieces: first
// its beginning, then single members marked with an empty list index.
func collect(values []value, reports element) ([]value, error) {
	for _, r := range reports.kids {
		data := r.get(1)
		if data.kind == kindNone {
			continue // only a status: there is no such attribute here
		}
		at := data.get(1)
		endpoint, ok1 := at.get(2).uint(0xffff)
		cluster, ok2 := at.get(3).uint(1<<32 - 1)
		attribute, ok3 := at.get(4).uint(1<<32 - 1)
		if !ok1 || !ok2 || !ok3 {
			return nil, errMessage
		}
		p := path{int(endpoint), uint32(cluster), uint32(attribute)}
		content := data.get(2)
		if at.get(5).kind == kindNull {
			// The pieces of a list follow each other without anything between.
			if n := len(values); n > 0 && values[n-1].path == p && values[n-1].data.kind == kindArray {
				content.tag = noTag
				values[n-1].data.kids = append(values[n-1].data.kids, content)
				continue
			}
			return nil, errMessage
		}
		values = append(values, value{p, content})
	}
	return values, nil
}

// find returns the content of one attribute, or an element of kindNone.
func find(values []value, endpoint int, cluster, attribute uint32) element {
	for _, v := range values {
		if v.path == (path{endpoint, cluster, attribute}) {
			return v.data
		}
	}
	return element{}
}

// invoke gives a command and returns the fields of the answer, if it has some.
func (s *session) invoke(ctx context.Context, endpoint uint16, cluster, command uint32, fields func(*tlvWriter)) (element, error) {
	var w tlvWriter
	w.open(noTag, kindStruct)
	w.bool(0, false) // we want the answer
	w.bool(1, false) // no timed command
	w.open(2, kindArray)
	w.open(noTag, kindStruct)
	w.open(0, kindList)
	w.uint(0, uint64(endpoint))
	w.uint(1, uint64(cluster))
	w.uint(2, uint64(command))
	w.close()
	w.open(1, kindStruct)
	if fields != nil {
		fields(&w)
	}
	w.close()
	w.close()
	w.close()
	w.uint(revisionTag, revision)
	w.close()

	x := s.exchange()
	defer x.close()
	m, err := x.ask(ctx, protocolInteraction, opInvoke, w.b)
	if err != nil {
		return element{}, err
	}
	e, err := expectAnswer(m, opInvokeResponse)
	if err != nil {
		return element{}, err
	}
	answers := e.get(1).kids
	if len(answers) != 1 {
		return element{}, because(ErrStrange, errMessage)
	}
	if data := answers[0].get(0); data.kind == kindStruct {
		return data.get(1), nil
	}
	code, ok := answers[0].get(1).get(1).get(0).uint(0xff)
	if !ok {
		return element{}, because(ErrStrange, errMessage)
	}
	if code != 0 {
		own, _ := answers[0].get(1).get(1).get(1).uint(0xff)
		return element{}, refused(answerStatus{code, own})
	}
	return element{}, nil
}
