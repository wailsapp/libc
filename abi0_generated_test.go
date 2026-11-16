// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build (linux && (amd64 || arm64)) || (darwin && arm64)

package libc // import "modernc.org/libc"

import (
	"slices"
	"testing"
	"unsafe"

	"modernc.org/libc/internal/abi0test"
)

// TestABI0Generated calls two of the Y wrappers that qbecc --abi0wrap
// generates, from assembly, as ABI0 code does: strlen, and qsort with a
// comparator that is an ABI0 function. The wrapper converts it to a func value
// for the duration of the call.
func TestABI0Generated(t *testing.T) {
	tls := NewTLS()

	defer tls.Close()

	tp := uintptr(unsafe.Pointer(tls))
	s := mustCString("hello, world")

	defer Xfree(tls, s)

	if g, e := abi0test.CallYstrlen(tp, s), uint64(12); g != e {
		t.Errorf("strlen: %d, expected %d", g, e)
	}

	a := []int64{3, -1, 7, 0, 7, -5, 1 << 40, -1 << 40}
	n := len(a) * 8
	p := tls.Alloc(n)

	defer tls.Free(n)

	b := unsafe.Slice((*int64)(unsafe.Pointer(p)), len(a))
	copy(b, a)
	// The wrapper allocates its closures with TLSAlloc and must free all of
	// it, so the TLS hands out the same memory before and after.
	next := func() uintptr {
		r := tls.Alloc(16)
		tls.Free(16)
		return r
	}
	before := next()
	abi0test.CallYqsort(tp, p, uintptr(len(a)), 8, abi0test.Cmp)
	if g := next(); g != before {
		t.Errorf("TLS memory after qsort starts at %#x, expected %#x", g, before)
	}

	slices.Sort(a)
	if !slices.Equal(b, a) {
		t.Errorf("qsort: %v, expected %v", b, a)
	}
}
