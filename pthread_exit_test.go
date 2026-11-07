// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !libc.membrk

package libc // import "modernc.org/libc"

import (
	"runtime"
	"testing"
	"unsafe"
)

// TestPthreadExitFreesTLS checks that the memory of a thread's TLS is freed by
// the time pthread_join returns. The thread calls pthread_exit with frames
// live, so their deferred frees and alloca region exits run after it was
// called and must still find its TLS intact. Leaks are detected as in
// TestTLSCloseLiveFrames.
func TestPthreadExitFreesTLS(t *testing.T) {
	NewTLS().Close() // allocations the first TLS of a process makes and keeps
	aux := NewTLS()

	defer aux.Close()

	if err := trimAllocator(); err != nil { // so that everything freed below is retained for reuse
		t.Fatal(err)
	}

	thread := Xmalloc(aux, 8 /* >= sizeof(pthread_t) */)
	retval := Xmalloc(aux, Tsize_t(unsafe.Sizeof(uintptr(0))))

	defer Xfree(aux, thread)
	defer Xfree(aux, retval)

	if pthreadAuditClean {
		MemAuditStart() // a leak audit under libc.memgrind, a no-op otherwise
	}

	var blocks, chunks []uintptr // what the end of the thread must free
	start := func(tls *TLS, arg uintptr) uintptr {
		defer allocaRegion(tls)()

		tls.Alloc(tlsCloseBlockSize)

		defer tls.Free(tlsCloseBlockSize)

		blocks = append(blocks, tlsStackBlock(tls), Xalloca(tls, tlsCloseBlockSize))
		Xalloca(tls, 1)
		for _, v := range tls.allocaChunks {
			chunks = append(chunks, v.mem)
		}
		Xpthread_exit(tls, arg)
		panic("unreachable")
	}
	if rc := Xpthread_create(aux, thread, 0, *(*uintptr)(unsafe.Pointer(&start)), 42); rc != 0 {
		t.Fatalf("pthread_create: %d", rc)
	}

	if rc := testPthreadJoin(aux, thread, retval); rc != 0 {
		t.Fatalf("pthread_join: %d", rc)
	}

	runtime.KeepAlive(start)
	if g, e := *(*uintptr)(unsafe.Pointer(retval)), uintptr(42); g != e {
		t.Fatalf("retval %v, expected %v", g, e)
	}

	if pthreadAuditClean {
		if err := MemAuditReport(); err != nil {
			t.Fatal(err)
		}
	}

	if allocaBump && len(chunks) == 0 {
		t.Fatal("no bump region chunk")
	}

	for _, v := range []struct {
		size  Tsize_t
		freed []uintptr
	}{
		{tlsCloseBlockSize, blocks},
		{allocaChunkSize + allocaAlign - 1, chunks},
	} {
		got := map[uintptr]bool{}
		var again []uintptr
		for i := 0; i < len(v.freed)+2; i++ {
			p := Xmalloc(aux, v.size)
			if p == 0 {
				t.Fatal("out of memory")
			}

			again = append(again, p)
			got[p] = true
		}
		for _, p := range again {
			Xfree(aux, p)
		}
		for i, p := range v.freed {
			if !got[p] {
				t.Errorf("block %d of size %d at %#x was not freed", i, v.size, p)
			}
		}
	}
}
