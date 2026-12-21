// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build darwin || freebsd || illumos || netbsd || openbsd

package libc // import "modernc.org/libc"

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	gotime "time"
	"unsafe"

	"modernc.org/libc/errno"
	"modernc.org/libc/locale"
	"modernc.org/libc/stdio"
	"modernc.org/libc/sys/types"
)

// The expected values below are what the system libcs do, measured with a C
// program on each OS (FreeBSD 15, NetBSD 10.1, OpenBSD 8.0, OmniOS, macOS 27)
// on 2026-11-18.

func TestDifftime(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	if g, e := Xdifftime(tls, 10, 3), 7.0; g != e {
		t.Errorf("difftime(10, 3) = %v, want %v", g, e)
	}
	if g, e := Xdifftime(tls, 3, 10), -7.0; g != e {
		t.Errorf("difftime(3, 10) = %v, want %v", g, e)
	}
}

func TestStrcoll(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	a, b := mustCString("a"), mustCString("b")
	if Xstrcoll(tls, a, b) >= 0 || Xstrcoll(tls, b, a) <= 0 || Xstrcoll(tls, a, a) != 0 {
		t.Errorf("strcoll(a, b) = %v, strcoll(b, a) = %v, strcoll(a, a) = %v", Xstrcoll(tls, a, b), Xstrcoll(tls, b, a), Xstrcoll(tls, a, a))
	}
}

func TestTime(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	p := tls.Alloc(8)
	defer tls.Free(8)

	now := gotime.Now().Unix()
	r := Xtime(tls, p)
	if g := *(*types.Time_t)(unsafe.Pointer(p)); g != r {
		t.Errorf("time stored %v, returned %v", g, r)
	}
	if d := int64(r) - now; d < -1 || d > 5 {
		t.Errorf("time = %v, Go says %v", r, now)
	}
}

// sigsetNative describes sigset_t: its size in 32-bit words, the highest signal
// sigaddset accepts and the words sigfillset stores.
func sigsetNative(t *testing.T) (words int, max int32, fill []uint32) {
	switch runtime.GOOS {
	case "darwin":
		return 1, 32, []uint32{0xffffffff}
	case "freebsd":
		return 4, 128, []uint32{0xffffffff, 0xffffffff, 0xffffffff, 0xffffffff}
	case "illumos":
		return 4, 74, []uint32{0xffffffff, 0xffffffff, 0x3ff, 0}
	case "netbsd":
		return 4, 63, []uint32{0xffffffff, 0xffffffff, 0xffffffff, 0xffffffff}
	case "openbsd":
		return 1, 32, []uint32{0xffffffff}
	}
	t.Skip(runtime.GOOS)
	panic("unreachable")
}

func TestSigset(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	words, max, fill := sigsetNative(t)
	// A canary word follows the set.
	p := tls.Alloc(4*words + 4)
	defer tls.Free(4*words + 4)

	set := unsafe.Slice((*uint32)(unsafe.Pointer(p)), words+1)
	reset := func(full bool) {
		for i := range set {
			set[i] = 0xdeadbeef
		}
		if full {
			Xsigfillset(tls, p)
		} else {
			Xsigemptyset(tls, p)
		}
	}
	check := func(what string, want []uint32) {
		t.Helper()
		for i, w := range want {
			if set[i] != w {
				t.Errorf("%s: word %d = %#x, want %#x", what, i, set[i], w)
			}
		}
		if set[words] != 0xdeadbeef {
			t.Errorf("%s: wrote past the set: %#x", what, set[words])
		}
	}

	empty := make([]uint32, words)
	reset(false)
	check("sigemptyset", empty)
	reset(true)
	check("sigfillset", fill)

	for _, sig := range []int32{-1, 0, 1, 31, 32, 33, 63, 64, 65, 74, 75, 127, 128, 129} {
		// darwin's libc accepts signal 0, which changes nothing.
		noop := sig == 0 && runtime.GOOS == "darwin"
		valid := sig >= 1 && sig <= max || noop
		bit := make([]uint32, words)
		if valid && !noop {
			bit[(sig-1)/32] = 1 << ((sig - 1) % 32)
		}

		reset(false)
		*(*int32)(unsafe.Pointer(tls.errnop)) = 0
		r := Xsigaddset(tls, p, sig)
		switch {
		case valid:
			if r != 0 {
				t.Errorf("sigaddset(%d) = %d", sig, r)
			}
			check("sigaddset", bit)
			if r, e := Xsigismember(tls, p, sig), Bool32(!noop); r != e {
				t.Errorf("sigismember(%d) = %d after sigaddset, want %d", sig, r, e)
			}
		default:
			if e := *(*int32)(unsafe.Pointer(tls.errnop)); r != -1 || e != errno.EINVAL {
				t.Errorf("sigaddset(%d) = %d, errno %d, want -1, EINVAL", sig, r, e)
			}
			check("sigaddset", empty)
			if r := Xsigismember(tls, p, sig); r != -1 {
				t.Errorf("sigismember(%d) = %d, want -1", sig, r)
			}
		}

		reset(true)
		r = Xsigdelset(tls, p, sig)
		switch {
		case valid:
			want := make([]uint32, words)
			for i := range want {
				want[i] = fill[i] &^ bit[i]
			}
			if r != 0 {
				t.Errorf("sigdelset(%d) = %d", sig, r)
			}
			check("sigdelset", want)
			if r := Xsigismember(tls, p, sig); r != 0 {
				t.Errorf("sigismember(%d) = %d after sigdelset", sig, r)
			}
		default:
			if r != -1 {
				t.Errorf("sigdelset(%d) = %d, want -1", sig, r)
			}
			check("sigdelset", fill)
		}
	}
}

func TestFlockfile(t *testing.T) {
	a := NewTLS()
	defer a.Close()

	b := NewTLS()
	defer b.Close()

	f := Xtmpfile(a)
	if f == 0 {
		t.Fatal("tmpfile failed")
	}

	defer Xfclose(a, f)

	Xflockfile(a, f)
	if Xftrylockfile(a, f) != 0 {
		t.Fatal("the owner cannot lock again")
	}

	if Xftrylockfile(b, f) == 0 {
		t.Fatal("another thread took a held lock")
	}

	Xfunlockfile(a, f)
	if Xftrylockfile(b, f) == 0 {
		t.Fatal("another thread took a lock held once more")
	}

	locked := make(chan struct{})
	go func() {
		Xflockfile(b, f)
		close(locked)
	}()
	select {
	case <-locked:
		t.Fatal("flockfile did not wait for the owner")
	case <-gotime.After(100 * gotime.Millisecond):
	}

	Xfunlockfile(a, f)
	select {
	case <-locked:
	case <-gotime.After(10 * gotime.Second):
		t.Fatal("flockfile still waits after the owner unlocked")
	}

	if Xftrylockfile(a, f) == 0 {
		t.Fatal("the old owner took the new owner's lock")
	}

	Xfunlockfile(b, f)
	if Xftrylockfile(a, f) != 0 {
		t.Fatal("cannot lock an unlocked FILE")
	}

	Xfunlockfile(a, f)
}

// TestReleaseFileLocks unwinds a C thread that holds flockfile locks, one of
// them several times, by a panic. Another thread waits for one of the FILEs.
// ReleaseFileLocks releases both FILEs and wakes the waiter, but leaves the
// FILE of a third thread alone.
func TestReleaseFileLocks(t *testing.T) {
	a := NewTLS()
	defer a.Close()

	b := NewTLS()
	defer b.Close()

	c := NewTLS()
	defer c.Close()

	var files [3]uintptr
	for i := range files {
		if files[i] = Xtmpfile(a); files[i] == 0 {
			t.Fatal("tmpfile failed")
		}

		defer Xfclose(a, files[i])
	}
	f, g, h := files[0], files[1], files[2]
	Xflockfile(c, h)
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("no panic")
			}
		}()

		for range 3 {
			Xflockfile(a, f)
		}
		Xflockfile(a, g)
		panic("unwind")
	}()

	locked := make(chan struct{})
	go func() {
		Xflockfile(b, f)
		close(locked)
	}()
	select {
	case <-locked:
		t.Fatal("flockfile did not wait for the unwound thread")
	case <-gotime.After(100 * gotime.Millisecond):
	}

	a.ReleaseFileLocks()
	select {
	case <-locked:
	case <-gotime.After(10 * gotime.Second):
		t.Fatal("flockfile still waits after ReleaseFileLocks")
	}

	if Xftrylockfile(a, f) == 0 {
		t.Fatal("the released thread took the waiter's lock")
	}

	if Xftrylockfile(b, g) != 0 {
		t.Fatal("ReleaseFileLocks left the FILE locked")
	}

	if Xftrylockfile(a, h) == 0 {
		t.Fatal("ReleaseFileLocks released another thread's FILE")
	}

	a.ReleaseFileLocks() // Holds nothing.
	Xfunlockfile(b, f)
	Xfunlockfile(b, g)
	Xfunlockfile(c, h)
	for _, f := range files {
		if Xftrylockfile(a, f) != 0 {
			t.Fatal("cannot lock an unlocked FILE")
		}

		Xfunlockfile(a, f)
	}
}

// writeTemp writes s to a new file in dir and returns its path.
func writeTemp(t *testing.T, dir, name, s string) string {
	fn := filepath.Join(dir, name)
	if err := os.WriteFile(fn, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}

	return fn
}

func TestUngetc(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	f := Xfopen(tls, mustCString(writeTemp(t, t.TempDir(), "f", "abc")), mustCString("r"))
	if f == 0 {
		t.Fatal("fopen failed")
	}

	defer Xfclose(tls, f)

	expect := func(what string, g, e int64) {
		t.Helper()
		if g != e {
			t.Errorf("%s = %d, want %d", what, g, e)
		}
	}

	expect("fgetc", int64(Xgetc_unlocked(tls, f)), 'a')
	expect("ungetc", int64(Xungetc(tls, 'q', f)), 'q')
	expect("ftell after ungetc", int64(Xftell(tls, f)), 0)
	expect("fgetc after ungetc", int64(Xfgetc(tls, f)), 'q')
	expect("ftell", int64(Xftello(tls, f)), 1)
	Xfgetc(tls, f)
	Xfgetc(tls, f)
	expect("feof before the end", int64(Xfeof(tls, f)), 0)
	expect("fgetc at the end", int64(Xfgetc(tls, f)), stdio.EOF)
	if Xfeof(tls, f) == 0 {
		t.Error("feof is 0 at the end")
	}
	expect("ungetc at the end", int64(Xungetc(tls, 'z', f)), 'z')
	expect("feof after ungetc", int64(Xfeof(tls, f)), 0)
	expect("fgetc after ungetc at the end", int64(Xfgetc(tls, f)), 'z')
	expect("ftell at the end", int64(Xftell(tls, f)), 3)

	Xrewind(tls, f)
	expect("ungetc at the start", int64(Xungetc(tls, 'w', f)), 'w')
	expect("ftell after ungetc at the start", int64(Xftell(tls, f)), -1)
	Xfseek(tls, f, 0, stdio.SEEK_SET)
	expect("fgetc after fseek dropped the pushback", int64(Xfgetc(tls, f)), 'a')

	Xungetc(tls, 'a', f)
	expect("fseeko(1, SEEK_CUR) after ungetc", int64(Xfseeko(tls, f, 1, stdio.SEEK_CUR)), 0)
	expect("fgetc after fseeko(1, SEEK_CUR)", int64(Xfgetc(tls, f)), 'b')

	Xrewind(tls, f)
	Xfgetc(tls, f)
	Xfgetc(tls, f)
	expect("first ungetc", int64(Xungetc(tls, '1', f)), '1')
	expect("second ungetc", int64(Xungetc(tls, '2', f)), '2')
	expect("ftell after two ungetc", int64(Xftell(tls, f)), 0)
	expect("fgetc after two ungetc", int64(Xfgetc(tls, f)), '2')
	expect("fgetc after two ungetc", int64(Xfgetc(tls, f)), '1')
	expect("fgetc after the pushed back bytes", int64(Xfgetc(tls, f)), 'c')

	Xrewind(tls, f)
	Xfgetc(tls, f)
	Xungetc(tls, 'x', f)
	buf := tls.Alloc(8)
	defer tls.Free(8)

	expect("fread after ungetc", int64(Xfread(tls, buf, 1, 8, f)), 3)
	if g, e := string(unsafe.Slice((*byte)(unsafe.Pointer(buf)), 3)), "xbc"; g != e {
		t.Errorf("fread after ungetc read %q, want %q", g, e)
	}
	if Xfeof(tls, f) == 0 {
		t.Error("feof is 0 after a short fread")
	}

	Xclearerr(tls, f)
	expect("feof after clearerr", int64(Xfeof(tls, f)), 0)
}

func TestFreadPipe(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	// The command writes in two parts, so the first read returns early.
	f := Xpopen(tls, mustCString("printf ab; sleep 1; printf cd"), mustCString("r"))
	if f == 0 {
		t.Fatal("popen failed")
	}

	buf := tls.Alloc(8)
	defer tls.Free(8)

	n := Xfread(tls, buf, 1, 8, f)
	if g, e := string(unsafe.Slice((*byte)(unsafe.Pointer(buf)), n)), "abcd"; g != e {
		t.Errorf("fread read %q, want %q", g, e)
	}
	if r := Xpclose(tls, f); r != 0 {
		t.Errorf("pclose = %#x", r)
	}
}

// TestSeekPipe does on a pipe what SQLite's readfile does on a FIFO: fseek
// to the end and ftell fail with ESPIPE, rewind, then read the bytes and check
// ferror. A failed seek leaves the error indicator alone, as in the system
// libcs, and rewind clears it even when its own seek fails (C11 7.21.9.2).
func TestSeekPipe(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	f := Xpopen(tls, mustCString("printf abc"), mustCString("r"))
	if f == 0 {
		t.Fatal("popen failed")
	}

	defer Xpclose(tls, f)

	errnop := (*int32)(unsafe.Pointer(tls.errnop))
	*errnop = 0
	if r := Xfseek(tls, f, 0, stdio.SEEK_END); r != -1 || *errnop != errno.ESPIPE {
		t.Errorf("fseek = %d, errno %d, want -1, ESPIPE", r, *errnop)
	}
	if Xferror(tls, f) != 0 {
		t.Error("ferror is set after a failed fseek")
	}

	*errnop = 0
	if r := Xftell(tls, f); r != -1 || *errnop != errno.ESPIPE {
		t.Errorf("ftell = %d, errno %d, want -1, ESPIPE", r, *errnop)
	}
	if Xferror(tls, f) != 0 {
		t.Error("ferror is set after a failed ftell")
	}

	file(f).setErr()
	Xrewind(tls, f)
	if Xferror(tls, f) != 0 {
		t.Error("ferror is set after rewind")
	}

	buf := tls.Alloc(8)
	defer tls.Free(8)

	n := Xfread(tls, buf, 1, 8, f)
	if g, e := string(unsafe.Slice((*byte)(unsafe.Pointer(buf)), n)), "abc"; g != e {
		t.Errorf("fread read %q, want %q", g, e)
	}
	if Xferror(tls, f) != 0 {
		t.Error("ferror is set after fread")
	}
	if Xfeof(tls, f) == 0 {
		t.Error("feof is 0 after a short fread")
	}
}

func TestFseekoLarge(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	f := Xtmpfile(tls)
	if f == 0 {
		t.Fatal("tmpfile failed")
	}

	defer Xfclose(tls, f)

	const off types.Off_t = 1<<32 + 5
	if r := Xfseeko(tls, f, off, stdio.SEEK_SET); r != 0 {
		t.Fatalf("fseeko = %d", r)
	}

	if g := Xftello(tls, f); g != off {
		t.Errorf("ftello = %d, want %d", g, off)
	}

	*(*int32)(unsafe.Pointer(tls.errnop)) = 0
	g := int64(Xftell(tls, f))
	switch e := *(*int32)(unsafe.Pointer(tls.errnop)); {
	case unsafe.Sizeof(long(0)) == 4:
		if g != -1 || e != errno.EOVERFLOW {
			t.Errorf("ftell = %d, errno %d, want -1, EOVERFLOW", g, e)
		}
	case g != off:
		t.Errorf("ftell = %d, want %d", g, off)
	}
}

func TestFreopen(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	dir := t.TempDir()
	p1 := writeTemp(t, dir, "p1", "abc")
	p2 := writeTemp(t, dir, "p2", "XYZ")
	errnoIs := func(what string, e int32) {
		t.Helper()
		if g := *(*int32)(unsafe.Pointer(tls.errnop)); g != e {
			t.Errorf("%s: errno %d, want %d", what, g, e)
		}
	}

	f := Xfopen(tls, mustCString(p1), mustCString("r"))
	if f == 0 {
		t.Fatal("fopen failed")
	}

	fd := Xfileno(tls, f)
	Xfgetc(tls, f)
	Xungetc(tls, 'q', f)
	if g := Xfreopen(tls, mustCString(p2), mustCString("r"), f); g != f {
		t.Fatalf("freopen = %#x, want %#x", g, f)
	}

	if g := Xfileno(tls, f); g != fd {
		t.Errorf("freopen changed the descriptor from %d to %d", fd, g)
	}
	if g := Xfgetc(tls, f); g != 'X' {
		t.Errorf("fgetc after freopen = %d, want 'X'", g)
	}

	// With a NULL path the stream moves to the start, as on FreeBSD,
	// illumos and glibc. The freopen of NetBSD and OpenBSD fails with
	// EFAULT instead.
	if g := Xfreopen(tls, 0, mustCString("r"), f); g != f {
		t.Fatalf("freopen(NULL, r) = %#x, want %#x", g, f)
	}

	if g := Xfgetc(tls, f); g != 'X' {
		t.Errorf("fgetc after freopen(NULL, r) = %d, want 'X'", g)
	}
	if g := Xftell(tls, f); g != 1 {
		t.Errorf("ftell after freopen(NULL, r) = %d, want 1", g)
	}

	// The descriptor was opened for reading only.
	*(*int32)(unsafe.Pointer(tls.errnop)) = 0
	if g := Xfreopen(tls, 0, mustCString("w"), f); g != 0 {
		t.Fatalf("freopen(NULL, w) of a read-only stream = %#x", g)
	}

	errnoIs("freopen(NULL, w)", errno.EBADF)

	if f = Xfopen(tls, mustCString(p1), mustCString("r")); f == 0 {
		t.Fatal("fopen failed")
	}

	*(*int32)(unsafe.Pointer(tls.errnop)) = 0
	if g := Xfreopen(tls, mustCString(filepath.Join(dir, "no", "such")), mustCString("r"), f); g != 0 {
		t.Fatalf("freopen of a missing file = %#x", g)
	}

	errnoIs("freopen of a missing file", errno.ENOENT)

	if f = Xfopen(tls, mustCString(p1), mustCString("r")); f == 0 {
		t.Fatal("fopen failed")
	}

	*(*int32)(unsafe.Pointer(tls.errnop)) = 0
	if g := Xfreopen(tls, mustCString(p2), mustCString("z"), f); g != 0 {
		t.Fatalf("freopen with mode z = %#x", g)
	}

	errnoIs("freopen with mode z", errno.EINVAL)

	// Writing and appending.
	p3 := filepath.Join(dir, "p3")
	if f = Xfopen(tls, mustCString(p1), mustCString("r")); f == 0 {
		t.Fatal("fopen failed")
	}

	if g := Xfreopen(tls, mustCString(p3), mustCString("w"), f); g != f {
		t.Fatalf("freopen(w) = %#x, want %#x", g, f)
	}

	Xfputs(tls, mustCString("hello"), f)
	if g := Xfreopen(tls, mustCString(p3), mustCString("a"), f); g != f {
		t.Fatalf("freopen(a) = %#x, want %#x", g, f)
	}

	Xfputs(tls, mustCString(" world"), f)
	Xfclose(tls, f)
	if b, err := os.ReadFile(p3); err != nil || string(b) != "hello world" {
		t.Errorf("the file has %q, %v, want %q", b, err, "hello world")
	}
}

// TestCtypeC checks the ctype functions against the C locale, where only ASCII
// characters have classes.
func TestCtypeC(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	digit := func(c int32) bool { return c >= '0' && c <= '9' }
	upper := func(c int32) bool { return c >= 'A' && c <= 'Z' }
	lower := func(c int32) bool { return c >= 'a' && c <= 'z' }
	alpha := func(c int32) bool { return upper(c) || lower(c) }
	graph := func(c int32) bool { return c > ' ' && c < 0x7f }
	for _, test := range []struct {
		name string
		f    func(*TLS, int32) int32
		want func(int32) bool
	}{
		{"isalnum", Xisalnum, func(c int32) bool { return alpha(c) || digit(c) }},
		{"isalpha", Xisalpha, alpha},
		{"isblank", Xisblank, func(c int32) bool { return c == ' ' || c == '\t' }},
		{"iscntrl", Xiscntrl, func(c int32) bool { return c >= 0 && c < ' ' || c == 0x7f }},
		{"isdigit", Xisdigit, digit},
		{"isgraph", Xisgraph, graph},
		{"islower", Xislower, lower},
		{"isprint", Xisprint, func(c int32) bool { return c >= ' ' && c < 0x7f }},
		{"ispunct", Xispunct, func(c int32) bool { return graph(c) && !alpha(c) && !digit(c) }},
		{"isspace", Xisspace, func(c int32) bool { return c == ' ' || c >= '\t' && c <= '\r' }},
		{"isupper", Xisupper, upper},
		{"isxdigit", Xisxdigit, func(c int32) bool { return digit(c) || c|32 >= 'a' && c|32 <= 'f' }},
	} {
		for c := int32(-1); c < 256; c++ {
			if g, e := test.f(tls, c) != 0, test.want(c); g != e {
				t.Errorf("%s(%d) = %v, want %v", test.name, c, g, e)
			}
		}
	}
	for c := int32(-1); c < 256; c++ {
		lo, up := c, c
		switch {
		case upper(c):
			lo = c + 32
		case lower(c):
			up = c - 32
		}
		if g := Xtolower(tls, c); g != lo {
			t.Errorf("tolower(%d) = %d, want %d", c, g, lo)
		}
		if g := Xtoupper(tls, c); g != up {
			t.Errorf("toupper(%d) = %d, want %d", c, g, up)
		}
	}
}

// TestLocaleconv checks the C locale's lconv. On darwin and illumos only
// decimal_point is checked.
func TestLocaleconv(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	l := Xlocaleconv(tls)
	if l == 0 {
		t.Fatal("localeconv returned NULL")
	}

	ptrs := unsafe.Slice((*uintptr)(unsafe.Pointer(l)), 10)
	str := func(i int) string { return GoString(ptrs[i]) }
	if g := str(0); g != "." {
		t.Errorf("decimal_point = %q, want \".\"", g)
	}

	var grouping string
	switch runtime.GOOS {
	case "freebsd":
		grouping = string([]byte{charMaxNative()})
	case "netbsd", "openbsd":
	default:
		return
	}

	// thousands_sep, grouping, int_curr_symbol, currency_symbol,
	// mon_decimal_point, mon_thousands_sep, mon_grouping, positive_sign,
	// negative_sign.
	for i, e := range []string{"", grouping, "", "", "", "", grouping, "", ""} {
		if g := str(i + 1); g != e {
			t.Errorf("string field %d = %q, want %q", i+1, g, e)
		}
	}

	// The 14 char fields follow the 10 pointers. All are CHAR_MAX.
	chars := unsafe.Slice((*byte)(unsafe.Pointer(l+10*unsafe.Sizeof(uintptr(0)))), 14)
	for i, c := range chars {
		if c != charMaxNative() {
			t.Errorf("char field %d = %d, want %d", i, c, charMaxNative())
		}
	}
}

// charMaxNative returns CHAR_MAX of the system C compiler: char is unsigned on
// arm and arm64.
func charMaxNative() byte {
	switch runtime.GOARCH {
	case "arm", "arm64":
		return 0xff
	}
	return 0x7f
}

// TestSetlocale checks setlocale of a libc that has only the C locale.
func TestSetlocale(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	str := func(p uintptr) string {
		if p == 0 {
			return "NULL"
		}

		return strconv.Quote(GoString(p))
	}
	expect := func(category int32, name string, null bool, want string) {
		t.Helper()
		p := uintptr(0)
		if !null {
			p = mustCString(name)
		}
		if g := str(Xsetlocale(tls, category, p)); g != want {
			t.Errorf("setlocale(%d, %q) = %s, want %s", category, name, g, want)
		}
	}

	expect(locale.LC_ALL, "", true, `"C"`)
	expect(locale.LC_NUMERIC, "", true, `"C"`)
	for _, name := range []string{"C", "POSIX", ""} {
		expect(locale.LC_ALL, name, false, `"C"`)
		expect(locale.LC_NUMERIC, name, false, `"C"`)
	}
	for _, name := range []string{"ptb", "pt_BR.iso88591", "ISO-8859-1", "en_US.UTF-8"} {
		expect(locale.LC_ALL, name, false, "NULL")
		expect(locale.LC_CTYPE, name, false, "NULL")
	}
	expect(locale.LC_ALL, "", true, `"C"`)

	*(*int32)(unsafe.Pointer(tls.errnop)) = 0
	if r := Xsetlocale(tls, 99, 0); r != 0 {
		t.Errorf("setlocale(99, NULL) = %s, want NULL", str(r))
	}
	if e := *(*int32)(unsafe.Pointer(tls.errnop)); e != errno.EINVAL {
		t.Errorf("setlocale(99, NULL): errno %d, want EINVAL", e)
	}
}
