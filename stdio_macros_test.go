// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build darwin || freebsd || netbsd || openbsd

package libc // import "modernc.org/libc"

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"unsafe"

	"modernc.org/libc/stdio"
)

// The BSD and darwin stdio.h turn feof, ferror, clearerr, getc_unlocked and
// putc_unlocked, and on FreeBSD also feof, ferror, clearerr, getc and putc
// while __isthreaded is 0, into macros that use the FILE fields directly.
// These tests do in Go what those macros do in transpiled C.
const (
	sEOF = 0x20 // __SEOF
	sERR = 0x40 // __SERR
)

func stdioMacroFile(t *testing.T, content, mode string) (string, *TLS, uintptr, *stdio.FILE) {
	fn := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(fn, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	tls := NewTLS()
	t.Cleanup(tls.Close)
	p, q := mustCString(fn), mustCString(mode)
	f := Xfopen(tls, p, q)
	Xfree(tls, p)
	Xfree(tls, q)
	if f == 0 {
		t.Fatal("fopen")
	}

	return fn, tls, f, (*stdio.FILE)(unsafe.Pointer(f))
}

// files.lua:377: reading a stream opened "w" fails, and the ferror macro sees it.
func TestStdioFlagMacros(t *testing.T) {
	_, tls, f, s := stdioMacroFile(t, "", "w")
	if c := Xfgetc(tls, f); c != stdio.EOF {
		t.Fatalf("fgetc of a \"w\" stream = %v, want EOF", c)
	}

	if Xferror(tls, f) == 0 || s.F_flags&sERR == 0 {
		t.Fatalf("fgetc of a \"w\" stream: ferror %v, _flags %#x; want both to show the error", Xferror(tls, f), s.F_flags)
	}

	s.F_flags &^= sERR | sEOF // the clearerr macro
	if Xferror(tls, f) != 0 {
		t.Fatalf("ferror after the clearerr macro = %v, want 0", Xferror(tls, f))
	}

	Xfclose(tls, f)

	_, tls, f, s = stdioMacroFile(t, "", "r")
	defer Xfclose(tls, f)
	if c := Xfgetc(tls, f); c != stdio.EOF {
		t.Fatalf("fgetc of an empty file = %v, want EOF", c)
	}

	if Xfeof(tls, f) == 0 || s.F_flags&sEOF == 0 || s.F_flags&sERR != 0 {
		t.Fatalf("fgetc of an empty file: feof %v, _flags %#x; want EOF only", Xfeof(tls, f), s.F_flags)
	}

	Xclearerr(tls, f)
	if s.F_flags&(sERR|sEOF) != 0 {
		t.Fatalf("_flags after clearerr = %#x, want no EOF or error bits", s.F_flags)
	}
}

// getc_unlocked is --_r < 0 ? __srget(p) : *_p++. _r must not count down
// without bound, or after 2^31 calls it wraps and the macro reads through _p.
func TestStdioGetcMacro(t *testing.T) {
	_, tls, f, s := stdioMacroFile(t, "abc", "r")
	defer Xfclose(tls, f)

	var b []byte
	for i := 0; i < 8; i++ {
		var c int32
		if s.F_r--; s.F_r < 0 {
			c = X__srget(tls, f)
		} else {
			if s.F_p == 0 {
				t.Fatalf("call %v: _r %v with a NULL _p", i, s.F_r+1)
			}

			c = int32(*(*byte)(unsafe.Pointer(s.F_p)))
			s.F_p++
		}
		if s.F_r < 0 {
			t.Fatalf("call %v: _r %v after getc_unlocked, want >= 0", i, s.F_r)
		}

		if c != stdio.EOF {
			b = append(b, byte(c))
		}
	}
	if string(b) != "abc" {
		t.Fatalf("read %q, want \"abc\"", b)
	}
}

// putc_unlocked is --_w >= 0 || _w >= _lbfsize && c != '\n' ? *_p++ = c : __swbuf(c, p).
func TestStdioPutcMacro(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("__swbuf is not implemented on darwin")
	}

	fn, tls, f, s := stdioMacroFile(t, "", "w")
	for i, c := range []byte("xy\nz") {
		if s.F_w--; s.F_w >= 0 || s.F_w >= s.F_lbfsize && c != '\n' {
			if s.F_p == 0 {
				t.Fatalf("byte %v: _w %v with a NULL _p", i, s.F_w)
			}

			*(*byte)(unsafe.Pointer(s.F_p)) = c
			s.F_p++
		} else if r := X__swbuf(tls, int32(c), f); r != int32(c) {
			t.Fatalf("byte %v: __swbuf = %v, want %v", i, r, c)
		}

		if s.F_w < 0 {
			t.Fatalf("byte %v: _w %v after putc_unlocked, want >= 0", i, s.F_w)
		}
	}
	if Xfclose(tls, f) != 0 {
		t.Fatal("fclose")
	}

	if b, err := os.ReadFile(fn); err != nil || string(b) != "xy\nz" {
		t.Fatalf("file holds %q, %v; want \"xy\\nz\"", b, err)
	}
}
