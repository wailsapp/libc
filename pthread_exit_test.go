// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !libc.membrk && !(linux && (amd64 || arm64 || loong64 || ppc64le || s390x || riscv64 || 386 || arm))

package libc // import "modernc.org/libc"

import (
	"runtime"
	"testing"
	"unsafe"

	"modernc.org/libc/pthread"
	"modernc.org/libc/sys/types"
)

// TestPthreadExitFreesTLS checks that the memory of a thread's TLS is freed by
// the time pthread_join returns. The thread calls pthread_exit with frames
// live, so their deferred frees run after it was called and before the memory
// is freed. Leaks are detected as in TestTLSCloseLiveFrames.
func TestPthreadExitFreesTLS(t *testing.T) {
	NewTLS().Close() // allocations the first TLS of a process makes and keeps
	aux := NewTLS()

	defer aux.Close()

	if err := trimAllocator(); err != nil { // so that everything freed below is retained for reuse
		t.Fatal(err)
	}

	thread := Xmalloc(aux, types.Size_t(unsafe.Sizeof(pthread.Pthread_t(0))))
	retval := Xmalloc(aux, types.Size_t(unsafe.Sizeof(uintptr(0))))

	defer Xfree(aux, thread)
	defer Xfree(aux, retval)

	MemAuditStart() // a leak audit under libc.memgrind, a no-op otherwise

	var blocks, chunks []uintptr // what the end of the thread must free
	start := func(tls *TLS, arg uintptr) uintptr {
		defer tls.FreeAlloca()()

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

	if rc := Xpthread_join(aux, *(*pthread.Pthread_t)(unsafe.Pointer(thread)), retval); rc != 0 {
		t.Fatalf("pthread_join: %d", rc)
	}

	runtime.KeepAlive(start)
	if g, e := *(*uintptr)(unsafe.Pointer(retval)), uintptr(42); g != e {
		t.Fatalf("retval %v, expected %v", g, e)
	}

	if err := MemAuditReport(); err != nil {
		t.Fatal(err)
	}

	if allocaBump && len(chunks) == 0 {
		t.Fatal("no bump region chunk")
	}

	for _, v := range []struct {
		size  types.Size_t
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
