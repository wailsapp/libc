// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build freebsd || netbsd || openbsd

package libc // import "modernc.org/libc"

import (
	"testing"
	"unsafe"

	"modernc.org/libc/errno"
	"modernc.org/libc/pthread"
)

func tlsErrno(tls *TLS) int32 { return *(*int32)(unsafe.Pointer(tls.errnop)) }

// cAlloc returns n zeroed bytes of C heap, freed when t ends. Unlike Go
// memory, it never moves.
func cAlloc(t *testing.T, tls *TLS, n uintptr) uintptr {
	p := Xcalloc(tls, 1, Tsize_t(n))
	if p == 0 {
		t.Fatal("calloc failed")
	}

	t.Cleanup(func() { Xfree(tls, p) })
	return p
}

// TestPthreadAttrBSD checks the detach state of a pthread_attr_t and that no
// access goes beyond it. It is a pointer on FreeBSD and OpenBSD, 16 bytes on
// NetBSD (12 on arm). pthread_attr_setdetachstate used to write, and
// pthread_create to read, the detach state at offset 24.
func TestPthreadAttrBSD(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	const guard = 32
	var attr pthread.Pthread_attr_t
	size := unsafe.Sizeof(attr)
	a := cAlloc(t, tls, size+guard)
	buf := unsafe.Slice((*byte)(unsafe.Pointer(a)), size+guard)
	for i := range buf {
		buf[i] = 0xa5
	}
	statep := cAlloc(t, tls, 4)
	state := (*int32)(unsafe.Pointer(statep))
	if rc := Xpthread_attr_init(tls, a); rc != 0 {
		t.Fatalf("pthread_attr_init = %d", rc)
	}

	if rc := Xpthread_attr_getdetachstate(tls, a, statep); rc != 0 || *state != 0 {
		t.Fatalf("default detach state %d, rc %d, want 0, 0", *state, rc)
	}

	if rc := Xpthread_attr_setdetachstate(tls, a, 1); rc != 0 {
		t.Fatalf("pthread_attr_setdetachstate(PTHREAD_CREATE_DETACHED) = %d", rc)
	}

	if rc := Xpthread_attr_getdetachstate(tls, a, statep); rc != 0 || *state != 1 {
		t.Fatalf("detach state %d, rc %d, want 1, 0", *state, rc)
	}

	if g := X__ccgo_pthreadAttrGetDetachState(tls, a); g != 1 {
		t.Fatalf("__ccgo_pthreadAttrGetDetachState = %d, want 1", g)
	}

	if rc := Xpthread_attr_setdetachstate(tls, a, 2); rc != errno.EINVAL {
		t.Fatalf("pthread_attr_setdetachstate(2) = %d, want EINVAL", rc)
	}

	if rc := Xpthread_attr_destroy(tls, a); rc != 0 {
		t.Fatalf("pthread_attr_destroy = %d", rc)
	}

	for i := size; i < size+guard; i++ {
		if buf[i] != 0xa5 {
			t.Fatalf("byte %d after the %d-byte pthread_attr_t changed to %#x", i-size, size, buf[i])
		}
	}
}
