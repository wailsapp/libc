// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build (linux && (amd64 || arm64)) || (darwin && arm64)

package libc // import "modernc.org/libc"

import (
	"testing"
	"unsafe"

	"modernc.org/libc/internal/abi0test"
)

// TestABI0Callback checks that abi0Callback makes one func value per address
// and signature, that abi0Entry maps it back and that neither converts NULL or
// the signal handler sentinels.
func TestABI0Callback(t *testing.T) {
	if rc := Ypthread_atfork(NewTLS(), abi0test.Exit42, 0, abi0test.Exit42); rc != 0 {
		t.Errorf("pthread_atfork: %d", rc)
	}

	a, b := abi0Callback(abi0test.StoreP, abi0SigP), abi0Callback(abi0test.StoreP, abi0SigP)
	if a == 0 || a != b {
		t.Errorf("one address, two func values: %#x and %#x", a, b)
	}

	if g, e := abi0Entry(a), abi0test.StoreP; g != e {
		t.Errorf("entry %#x, expected %#x", g, e)
	}

	if g := abi0Callback(abi0test.StoreP, abi0SigI); g == a {
		t.Errorf("two signatures, one func value %#x", g)
	}

	if g := abi0Callback(0, abi0SigV); g != 0 {
		t.Errorf("NULL became %#x", g)
	}

	for _, v := range abi0TestSentinels {
		if g := abi0Handler(v, abi0SigI); g != v {
			t.Errorf("sentinel %#x became %#x", v, g)
		}

		if g := abi0Entry(v); g != v {
			t.Errorf("sentinel %#x became %#x", v, g)
		}
	}
}

// TestABI0CallbackFunopen calls ABI0 functions of the shapes of funopen's
// readfn or writefn and seekfn through the func values abi0Callback makes, as
// libc calls them.
func TestABI0CallbackFunopen(t *testing.T) {
	tls := NewTLS()

	defer tls.Close()

	abi0test.Got, abi0test.N = 0, 0
	w := abi0Callback(abi0test.WriteI, abi0SigPPI_I)
	for _, n := range []int32{5, 7} {
		if g := (*(*func(*TLS, uintptr, uintptr, int32) int32)(unsafe.Pointer(&struct{ uintptr }{w})))(tls, 1, 2, n); g != n {
			t.Errorf("write returned %d, expected %d", g, n)
		}
	}
	if g, e := abi0test.N, int64(12); g != e {
		t.Errorf("wrote %d bytes, expected %d", g, e)
	}

	s := abi0Callback(abi0test.Seek64, abi0SigPLI_L)
	for _, v := range []struct {
		off    int64
		whence int32
	}{
		{1 << 40, 2},
		{-3, 1},
		{0, 0},
	} {
		if g, e := (*(*func(*TLS, uintptr, int64, int32) int64)(unsafe.Pointer(&struct{ uintptr }{s})))(tls, 555, v.off, v.whence), v.off+int64(v.whence); g != e {
			t.Errorf("seek(%d, %d) returned %d, expected %d", v.off, v.whence, g, e)
		}
	}
	if g, e := abi0test.Got, int64(555); g != e {
		t.Errorf("seek got cookie %d, expected %d", g, e)
	}
}
