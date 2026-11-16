// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !libc.membrk && linux && (amd64 || arm64 || loong64 || ppc64le || s390x || riscv64 || 386 || arm)

package libc // import "modernc.org/libc"

import (
	"testing"
	"time"
	"unsafe"
)

// liveAllocs returns the number of blocks malloc'd and not yet freed. The
// allocator counts them only with the memory.counters build tag, without it
// the result is always zero.
func liveAllocs() int {
	allocatorMu.Lock()

	defer allocatorMu.Unlock()

	return allocator.Allocs
}

// TestPthreadFreesPthread checks that the t__pthread of a thread started by
// pthread_create, which its pthread_t points to, is freed by pthread_join, by
// the exit of a detached thread and by pthread_detach of an exited one. The
// t__pthread is too small for the reuse check of TestTLSCloseLiveFrames. A leak
// is reported by the audit under libc.memgrind and by the count of live blocks
// under memory.counters. Other builds check only how the threads end.
func TestPthreadFreesPthread(t *testing.T) {
	NewTLS().Close() // allocations the first TLS of a process makes and keeps
	aux := NewTLS()
	other := NewTLS()

	defer aux.Close()
	defer other.Close()

	attr := Xmalloc(aux, Tsize_t(unsafe.Sizeof(Tpthread_attr_t{})))
	thread := Xmalloc(aux, Tsize_t(unsafe.Sizeof(Tpthread_t(0))))
	retval := Xmalloc(aux, Tsize_t(unsafe.Sizeof(uintptr(0))))

	defer Xfree(aux, attr)
	defer Xfree(aux, thread)
	defer Xfree(aux, retval)

	MemAuditStart() // a leak audit under libc.memgrind, a no-op otherwise

	// pthread_join and pthread_detach free the t__pthread into the cache of
	// their caller, where a slot still counts as allocated, so the counts
	// are taken with the caches empty. Emptying them puts the slots into
	// the depot, which MemTrim empties in turn.
	flush := func() {
		aux.tcacheFlushAll()
		other.tcacheFlushAll()
		if err := MemTrim(); err != nil {
			t.Fatal(err)
		}
	}
	flush()
	live := liveAllocs()
	create := func(detached bool, gate chan struct{}) Tpthread_t {
		start := func(tls *TLS, arg uintptr) uintptr {
			<-gate
			return arg
		}
		a := uintptr(0)
		if detached {
			Xpthread_attr_init(aux, attr)
			Xpthread_attr_setdetachstate(aux, attr, PTHREAD_CREATE_DETACHED)
			a = attr
		}
		if rc := Xpthread_create(aux, thread, a, cFunc(start), 42); rc != 0 {
			t.Fatalf("pthread_create: %d", rc)
		}

		return *(*Tpthread_t)(unsafe.Pointer(thread))
	}
	// waitFor waits until pthreadJoins says done for p.
	waitFor := func(p Tpthread_t, what string, done func(j *pthreadJoin, ok bool) bool) {
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
			pthreadJoinsMu.Lock()
			j, ok := pthreadJoins[p]
			r := done(j, ok)
			pthreadJoinsMu.Unlock()
			if r {
				return
			}

			if time.Now().After(deadline) {
				t.Fatalf("thread %#x: timed out waiting until %s", p, what)
			}
		}
	}
	waitFreed := func(p Tpthread_t) {
		waitFor(p, "freed", func(j *pthreadJoin, ok bool) bool { return !ok })
	}
	waitExited := func(p Tpthread_t) {
		waitFor(p, "exited", func(j *pthreadJoin, ok bool) bool { return ok && j.exited })
	}
	expect := func(what string, g, e int32) {
		t.Helper()
		if g != e {
			t.Errorf("%s: %d, expected %d", what, g, e)
		}
	}

	// Joinable, joined.
	gate := make(chan struct{})
	p := create(false, gate)
	close(gate)
	expect("pthread_join", Xpthread_join(aux, p, retval), 0)
	if g, e := *(*uintptr)(unsafe.Pointer(retval)), uintptr(42); g != e {
		t.Errorf("retval %v, expected %v", g, e)
	}
	expect("pthread_join of a joined thread", Xpthread_join(aux, p, retval), ESRCH)
	expect("pthread_detach of a joined thread", Xpthread_detach(aux, p), ESRCH)

	// Created detached, exits.
	gate = make(chan struct{})
	p = create(true, gate)
	expect("pthread_join of a detached thread", Xpthread_join(aux, p, retval), EINVAL)
	close(gate)
	waitFreed(p)

	// Joinable, detached, exits.
	gate = make(chan struct{})
	p = create(false, gate)
	expect("pthread_detach", Xpthread_detach(aux, p), 0)
	expect("pthread_join of a detached thread", Xpthread_join(aux, p, retval), EINVAL)
	close(gate)
	waitFreed(p)

	// Joinable, exits, detached.
	gate = make(chan struct{})
	p = create(false, gate)
	close(gate)
	waitExited(p)
	expect("pthread_detach of an exited thread", Xpthread_detach(aux, p), 0)
	waitFreed(p)

	// Threads not started by pthread_create.
	expect("pthread_join of a TLS", Xpthread_join(aux, other.pthread, retval), ESRCH)
	expect("pthread_detach of another TLS", Xpthread_detach(aux, other.pthread), ESRCH)
	expect("pthread_detach of the caller's TLS", Xpthread_detach(other, other.pthread), 0)

	flush()
	if g, e := liveAllocs(), live; g != e {
		t.Errorf("%d blocks live, expected %d", g, e)
	}
	if err := MemAuditReport(); err != nil {
		t.Fatal(err)
	}
}
