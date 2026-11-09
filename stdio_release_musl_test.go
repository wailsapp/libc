// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux && (amd64 || arm64 || loong64 || ppc64le || s390x || riscv64 || 386 || arm)

package libc // import "modernc.org/libc"

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

func fileLock(f uintptr) int32 { return atomic.LoadInt32(&(*TFILE)(unsafe.Pointer(f)).Flock) }

func tlsTid(tls *TLS) int32 { return (*t__pthread)(unsafe.Pointer(tls.pthread)).Ftid }

func openTestFile(t *testing.T, tls *TLS, name string) (f uintptr, path string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), name)
	if f = Xfopen(tls, mustCString(path), mustCString("w")); f == 0 {
		t.Fatalf("fopen %s failed", path)
	}
	return f, path
}

// TestReleaseFileLocks abandons the internal locks of a FILE from fopen and of
// stdout, as a panic in a stdio call would, with another TLS waiting for the
// first. ReleaseFileLocks must release both and wake the waiter.
func TestReleaseFileLocks(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	tls2 := NewTLS()
	defer tls2.Close()

	f, _ := openTestFile(t, tls, "a")
	defer Xfclose(tls, f)

	stdout := uintptr(unsafe.Pointer(&X__stdout_FILE))
	___lockfile(tls, f)
	___lockfile(tls, stdout)
	acquired := make(chan struct{})
	go func() {
		___lockfile(tls2, f)
		close(acquired)
	}()
	for deadline := time.Now().Add(5 * time.Second); fileLock(f)&MAYBE_WAITERS == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the waiter did not park")
		}
	}

	tls.ReleaseFileLocks()
	select {
	case <-acquired:
	case <-time.After(5 * time.Second):
		t.Fatal("the waiter was not woken")
	}
	if g, e := fileLock(f)&^MAYBE_WAITERS, tlsTid(tls2); g != e {
		t.Fatalf("f is locked by %d, want %d", g, e)
	}

	___unlockfile(tls2, f)
	if g := fileLock(stdout); g != 0 {
		t.Fatalf("stdout lock word %#x, want 0", g)
	}
}

// TestReleaseFileLocksFlockfile checks that ReleaseFileLocks releases a FILE
// locked by flockfile, whatever its count, and leaves the lock of another TLS
// alone.
func TestReleaseFileLocksFlockfile(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	tls2 := NewTLS()
	defer tls2.Close()

	f, _ := openTestFile(t, tls, "a")
	defer Xfclose(tls, f)

	g, _ := openTestFile(t, tls, "b")
	defer Xfclose(tls, g)

	for range 3 {
		Xflockfile(tls, f)
	}
	Xflockfile(tls2, g)
	tls.ReleaseFileLocks()
	if p := (*TFILE)(unsafe.Pointer(f)); p.Flock != 0 || p.Flockcount != 0 || p.Fnext_locked != 0 || p.Fprev_locked != 0 {
		t.Fatalf("f: lock %#x, lockcount %d, next %#x, prev %#x", p.Flock, p.Flockcount, p.Fnext_locked, p.Fprev_locked)
	}

	if l := (*t__pthread)(unsafe.Pointer(tls.pthread)).Fstdio_locks; l != 0 {
		t.Fatalf("stdio_locks %#x, want 0", l)
	}

	if Xftrylockfile(tls2, f) != 0 {
		t.Fatal("ftrylockfile failed after ReleaseFileLocks")
	}

	Xfunlockfile(tls2, f)
	if g, e := fileLock(g), tlsTid(tls2); g != e {
		t.Fatalf("the FILE of the other TLS is locked by %d, want %d", g, e)
	}

	Xfunlockfile(tls2, g)
}

// faultingFprintf calls fprintf(f, "%s", s) for an s in a PROT_NONE page under
// SetPanicOnFault and reports whether it panicked.
func faultingFprintf(t *testing.T, tls *TLS, f uintptr) (panicked bool) {
	t.Helper()
	page, err := unix.Mmap(-1, 0, os.Getpagesize(), unix.PROT_NONE, unix.MAP_ANON|unix.MAP_PRIVATE)
	if err != nil {
		t.Fatal(err)
	}

	defer unix.Munmap(page)

	va := mustMalloc(16)

	defer Xfree(tls, va)

	defer debug.SetPanicOnFault(debug.SetPanicOnFault(true))
	defer func() { panicked = recover() != nil }()

	VaList(va, uintptr(unsafe.Pointer(&page[0])))
	Xfprintf(tls, f, mustCString("%s"), va)
	return false
}

// TestReleaseFileLocksFault faults inside fprintf on a buffered and an
// unbuffered FILE. Both stay locked. The unbuffered one is left using
// vfprintf's temporary buffer in a released TLS.Alloc slot. After
// ReleaseFileLocks both work again and the unbuffered one has a buffer of its
// own.
func TestReleaseFileLocksFault(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	for _, unbuffered := range []bool{false, true} {
		f, path := openTestFile(t, tls, "f")
		if unbuffered {
			Xsetvbuf(tls, f, 0, _IONBF, 0)
		}
		if !faultingFprintf(t, tls, f) {
			t.Fatalf("unbuffered=%v: fprintf did not fault", unbuffered)
		}

		if g, e := fileLock(f)&^MAYBE_WAITERS, tlsTid(tls); g != e {
			t.Fatalf("unbuffered=%v: f is locked by %d, want %d", unbuffered, g, e)
		}

		p := (*TFILE)(unsafe.Pointer(f))
		if unbuffered && !(p.Fbuf_size == vfprintfBufSize && tls.isStackSlot(p.Fbuf)) {
			t.Fatalf("f was not left using vfprintf's buffer: buf %#x, size %d", p.Fbuf, p.Fbuf_size)
		}

		tls.ReleaseFileLocks()
		if g := fileLock(f); g != 0 {
			t.Fatalf("unbuffered=%v: lock word %#x, want 0", unbuffered, g)
		}

		if unbuffered && (p.Fbuf_size != 0 || tls.isStackSlot(p.Fbuf)) {
			t.Fatalf("f still uses vfprintf's buffer: buf %#x, size %d", p.Fbuf, p.Fbuf_size)
		}

		// Write through the TLS.Alloc slots the panic released, then check
		// the output.
		va := mustMalloc(16)
		VaList(va, int32(42))
		Xfprintf(tls, f, mustCString("ok %d\n"), va)
		Xfree(tls, va)
		if Xfclose(tls, f) != 0 {
			t.Fatalf("unbuffered=%v: fclose failed", unbuffered)
		}

		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}

		if g, e := string(b), "ok 42\n"; g != e {
			t.Fatalf("unbuffered=%v: got %q, want %q", unbuffered, g, e)
		}
	}
}

// TestReleaseFileLocksStderr faults inside fprintf(stderr, ...). stderr is
// unbuffered, so ReleaseFileLocks must also give it back its own buffer.
func TestReleaseFileLocksStderr(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	stderr := uintptr(unsafe.Pointer(&X__stderr_FILE))
	if !faultingFprintf(t, tls, stderr) {
		t.Fatal("fprintf did not fault")
	}

	tls.ReleaseFileLocks()
	if p := (*TFILE)(unsafe.Pointer(stderr)); p.Flock != 0 || p.Fbuf != stdFiles[2].buf || p.Fbuf_size != 0 {
		t.Fatalf("stderr: lock %#x, buf %#x (want %#x), size %d", p.Flock, p.Fbuf, stdFiles[2].buf, p.Fbuf_size)
	}
}
