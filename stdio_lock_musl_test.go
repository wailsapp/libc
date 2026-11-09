// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux && (amd64 || arm64 || loong64 || ppc64le || s390x || riscv64 || 386 || arm)

package libc // import "modernc.org/libc"

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
)

// TestStdioLocks checks that the standard streams and newly opened FILEs lock.
// musl's stdio skips the lock of a FILE whose lock word is negative.
func TestStdioLocks(t *testing.T) {
	tls := NewTLS()

	defer tls.Close()

	for _, v := range []struct {
		name string
		f    *TFILE
	}{
		{"stdin", &X__stdin_FILE},
		{"stdout", &X__stdout_FILE},
		{"stderr", &X__stderr_FILE},
	} {
		if v.f.Flock < 0 {
			t.Errorf("%s: lock %d", v.name, v.f.Flock)
		}
	}

	buf := tls.Alloc(16)

	defer tls.Free(16)

	f := Xfmemopen(tls, buf, 16, mustCString("w"))
	if f == 0 {
		t.Fatal("fmemopen failed")
	}

	defer Xfclose(tls, f)

	if g := (*TFILE)(unsafe.Pointer(f)).Flock; g < 0 {
		t.Errorf("fmemopen: lock %d", g)
	}
}

// stdioStress writes lines to f from two TLSs at once, 200000 lines each, and
// returns the line.
func stdioStress(f uintptr) (line string, n int) {
	const writers, lines = 2, 200000
	line = "0123456789012345678901234567890123456789012345678901234567890123456789\n"
	s := mustCString(line)
	var wg sync.WaitGroup
	for range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()

			tls := NewTLS()

			defer tls.Close()

			for range lines {
				Xfputs(tls, s, f)
			}
		}()
	}
	wg.Wait()
	return line, writers * lines
}

// checkStdioStress checks that the file fn holds n copies of line and nothing
// else.
func checkStdioStress(t *testing.T, fn, line string, n int) {
	t.Helper()
	b, err := os.ReadFile(fn)
	if err != nil {
		t.Fatal(err)
	}

	if g, e := len(b), n*len(line); g != e {
		t.Fatalf("wrote %d bytes, expected %d", g, e)
	}

	if g := strings.Count(string(b), line); g != n {
		t.Fatalf("%d whole lines, expected %d", g, n)
	}
}

// TestStdioConcurrent checks that lines written to one fopen'd FILE from two
// TLSs at once all arrive whole. Without the FILE lock the writers corrupt the
// buffer pointers and write past the buffer.
func TestStdioConcurrent(t *testing.T) {
	tls := NewTLS()

	defer tls.Close()

	fn := filepath.Join(t.TempDir(), "out")
	f := Xfopen(tls, mustCString(fn), mustCString("w"))
	if f == 0 {
		t.Fatal("fopen failed")
	}

	line, n := stdioStress(f)
	if rc := Xfclose(tls, f); rc != 0 {
		t.Fatalf("fclose: %d", rc)
	}

	checkStdioStress(t, fn, line, n)
}

// TestStdioConcurrentStdout is TestStdioConcurrent for stdout, a FILE whose lock
// word starts out negative. The FILE writes to a temporary file meanwhile.
func TestStdioConcurrentStdout(t *testing.T) {
	tls := NewTLS()

	defer tls.Close()

	stdout := uintptr(unsafe.Pointer(&X__stdout_FILE))
	Xfflush(tls, stdout)
	fn := filepath.Join(t.TempDir(), "out")
	fd, err := unix.Open(fn, unix.O_WRONLY|unix.O_CREAT|unix.O_CLOEXEC, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	defer unix.Close(fd)

	fd0 := X__stdout_FILE.Ffd
	X__stdout_FILE.Ffd = int32(fd)

	defer func() { X__stdout_FILE.Ffd = fd0 }()

	line, n := stdioStress(stdout)
	if rc := Xfflush(tls, stdout); rc != 0 {
		t.Fatalf("fflush: %d", rc)
	}

	checkStdioStress(t, fn, line, n)
}

// BenchmarkStdio measures stdio calls on one TLS, which pay for the FILE lock
// without contention.
func BenchmarkStdio(b *testing.B) {
	tls := NewTLS()

	defer tls.Close()

	fd, err := unix.Open("/dev/null", unix.O_WRONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		b.Fatal(err)
	}

	f := Xfdopen(tls, int32(fd), mustCString("w"))

	defer Xfclose(tls, f)

	b.Run("fputc", func(b *testing.B) {
		for range b.N {
			Xfputc(tls, 'x', f)
		}
	})
	b.Run("fputs", func(b *testing.B) {
		s := mustCString("0123456789012345678901234567890123456789\n")
		for range b.N {
			Xfputs(tls, s, f)
		}
	})
	b.Run("fprintf", func(b *testing.B) {
		fm := mustCString("%d\n")
		va := tls.Alloc(16)

		defer tls.Free(16)

		for i := range b.N {
			VaList(va, int32(i))
			Xfprintf(tls, f, fm, va)
		}
	})
}
