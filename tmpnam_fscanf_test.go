// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build (linux && (amd64 || arm64 || loong64 || ppc64le || s390x || riscv64 || 386 || arm)) || darwin || freebsd || illumos || netbsd || openbsd

package libc // import "modernc.org/libc"

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"
)

// tmpnam returns a name in /tmp that does not exist, in a static buffer for
// NULL. Both paths run it.
func TestTmpnam(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	p := Xtmpnam(tls, 0)
	if p == 0 {
		t.Fatal("tmpnam(NULL) returned NULL")
	}

	name := GoString(p)
	if !strings.HasPrefix(name, "/tmp/") {
		t.Errorf("tmpnam(NULL) = %q, want a name in /tmp", name)
	}
	if _, err := os.Lstat(name); !os.IsNotExist(err) {
		t.Errorf("tmpnam(NULL) = %q, which exists: %v", name, err)
	}
	if q := Xtmpnam(tls, 0); q != p {
		t.Errorf("tmpnam(NULL) returned %#x, then %#x; want the same static buffer", p, q)
	}

	buf := Xmalloc(tls, 64)
	defer Xfree(tls, buf)
	if q := Xtmpnam(tls, buf); q != buf {
		t.Fatalf("tmpnam(buf) returned %#x, want buf %#x", q, buf)
	}

	if name := GoString(buf); !strings.HasPrefix(name, "/tmp/") {
		t.Errorf("tmpnam(buf) wrote %q, want a name in /tmp", name)
	}
}

// fscanf reads a stream and leaves it at the first byte it did not use, and
// returns EOF at the end of the input. Both paths run it.
func TestFscanf(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	cstr := func(s string) uintptr {
		p, err := CString(s)
		if err != nil {
			t.Fatal(err)
		}

		return p
	}
	fn := filepath.Join(t.TempDir(), "in.txt")
	// gcc's printf-2.c and fprintf-2.c read back their output with
	// fscanf(f, "%s", buf).
	if err := os.WriteFile(fn, []byte("123456789\n  42 x"), 0o600); err != nil {
		t.Fatal(err)
	}

	path := cstr(fn)
	defer Xfree(tls, path)
	r := cstr("r")
	defer Xfree(tls, r)
	f := Xfopen(tls, path, r)
	if f == 0 {
		t.Fatalf("fopen %q, \"r\" failed", fn)
	}

	defer Xfclose(tls, f)
	buf := Xmalloc(tls, 32)
	defer Xfree(tls, buf)
	ip := Xmalloc(tls, 4)
	defer Xfree(tls, ip)
	sf := func(format string, args ...interface{}) int32 {
		copy(formatString[:], format+"\x00")
		return Xfscanf(tls, f, uintptr(unsafe.Pointer(&formatString[0])), VaList(uintptr(unsafe.Pointer(&valist[0])), args...))
	}

	if g := sf("%s", buf); g != 1 || GoString(buf) != "123456789" {
		t.Fatalf("fscanf %%s: %v, %q, want 1, \"123456789\"", g, GoString(buf))
	}
	if g := sf("%d", ip); g != 1 || *(*int32)(unsafe.Pointer(ip)) != 42 {
		t.Fatalf("fscanf %%d: %v, %v, want 1, 42", g, *(*int32)(unsafe.Pointer(ip)))
	}
	if c := Xfgetc(tls, f); c != ' ' {
		t.Fatalf("fgetc after fscanf %%d: %q, want ' '", c)
	}
	if g := sf("%s", buf); g != 1 || GoString(buf) != "x" {
		t.Fatalf("fscanf %%s: %v, %q, want 1, \"x\"", g, GoString(buf))
	}
	if g := sf("%s", buf); g != -1 {
		t.Fatalf("fscanf %%s at the end: %v, want EOF (-1)", g)
	}
}
