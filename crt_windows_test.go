// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build windows

package libc // import "modernc.org/libc"

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	gotime "time"
	"unsafe"

	"golang.org/x/sys/windows"
	"modernc.org/libc/errno"
	"modernc.org/libc/stdio"
	"modernc.org/libc/sys/types"
	"modernc.org/libc/time"
	"modernc.org/libc/unistd"
)

// The expected values come from the UCRT (ucrtbase.dll), probed on Windows 11
// amd64 on 2026-11-23.

func crtTLS(t *testing.T) *TLS {
	tls := NewTLS()
	t.Cleanup(tls.Close)
	return tls
}

func crtErrno(tls *TLS) int32 { return *(*int32)(unsafe.Pointer(X_errno(tls))) }

func crtSetErrno(tls *TLS, v int32) { *(*int32)(unsafe.Pointer(X_errno(tls))) = v }

func crtCString(t *testing.T, s string) uintptr {
	p := mustCString(s)
	t.Cleanup(func() { Xfree(nil, p) })
	return p
}

// errno gets the UCRT's value for a Windows error, GetLastError the error.
func TestCrtErrno(t *testing.T) {
	tls := crtTLS(t)
	for _, v := range []struct {
		err   error
		errno int32
		last  uint32
	}{
		{windows.Errno(0), 0, 0},
		{windows.ERROR_FILE_NOT_FOUND, errno.ENOENT, 2},
		{windows.ERROR_PATH_NOT_FOUND, errno.ENOENT, 3},
		{windows.ERROR_ACCESS_DENIED, errno.EACCES, 5},
		{windows.ERROR_INVALID_HANDLE, errno.EBADF, 6},
		{windows.ERROR_SHARING_VIOLATION, errno.EACCES, 32},
		{windows.ERROR_FILE_EXISTS, errno.EEXIST, 80},
		{windows.ERROR_INVALID_PARAMETER, errno.EINVAL, 87},
		{windows.ERROR_BROKEN_PIPE, errno.EPIPE, 109},
		{windows.ERROR_DIR_NOT_EMPTY, errno.ENOTEMPTY, 145},
		{windows.ERROR_ALREADY_EXISTS, errno.EEXIST, 183},
		{windows.Errno(193), errno.ENOEXEC, 193}, // ERROR_BAD_EXE_FORMAT
		{windows.ERROR_NOT_SUPPORTED, errno.EINVAL, 50},
		{syscall.EINVAL, errno.EINVAL, uint32(syscall.EINVAL)},
		{syscall.ENOTEMPTY, errno.ENOTEMPTY, uint32(syscall.ENOTEMPTY)},
		{syscall.EWINDOWS, errno.ENOSYS, uint32(syscall.EWINDOWS)},
		{&os.PathError{Err: windows.ERROR_FILE_NOT_FOUND}, errno.ENOENT, 2},
	} {
		tls.setErrno(v.err)
		if g, l := crtErrno(tls), XGetLastError(tls); g != v.errno || l != v.last {
			t.Errorf("%v: errno %v, GetLastError %v; want %v, %v", v.err, g, l, v.errno, v.last)
		}
	}

	tls.setErrno(errno.EOVERFLOW)
	if g, l := crtErrno(tls), XGetLastError(tls); g != errno.EOVERFLOW || l != errno.EOVERFLOW {
		t.Errorf("errno.EOVERFLOW: errno %v, GetLastError %v; want both %v", g, l, errno.EOVERFLOW)
	}
}

func TestCrtStrerror(t *testing.T) {
	tls := crtTLS(t)
	for _, v := range []struct {
		errnum int32
		want   string
	}{
		{-1, "Unknown error"},
		{0, "No error"},
		{errno.ENOENT, "No such file or directory"},
		{errno.EIO, "Input/output error"},
		{errno.EACCES, "Permission denied"},
		{errno.EBUSY, "Resource device"},
		{15, "Unknown error"},
		{errno.EILSEQ, "Illegal byte sequence"},
		{43, "Unknown error"},
		{99, "Unknown error"},
		{errno.EADDRINUSE, "address in use"},
		{131, "Unknown error"},
		{errno.EOVERFLOW, "value too large"},
		{errno.EWOULDBLOCK, "operation would block"},
		{141, "Unknown error"},
		{1000, "Unknown error"},
	} {
		if g := GoString(Xstrerror(tls, v.errnum)); g != v.want {
			t.Errorf("strerror(%v) = %q, want %q", v.errnum, g, v.want)
		}
	}
}

// files.lua: reading a stream opened "w", and writing one opened "r", fail
// with the error flag set and an errno.
func TestCrtStdioErrors(t *testing.T) {
	tls := crtTLS(t)
	fn := crtCString(t, filepath.Join(t.TempDir(), "f"))
	crtSetErrno(tls, 0)
	if f := Xfopen(tls, fn, crtCString(t, "r")); f != 0 || crtErrno(tls) != errno.ENOENT {
		t.Fatalf("fopen of a missing file: %#x, errno %v; want 0, ENOENT", f, crtErrno(tls))
	}

	f := Xfopen(tls, fn, crtCString(t, "w"))
	if f == 0 {
		t.Fatal("fopen w")
	}

	crtSetErrno(tls, 0)
	if c := Xfgetc(tls, f); c != stdio.EOF || Xferror(tls, f) == 0 || Xfeof(tls, f) != 0 || crtErrno(tls) == 0 {
		t.Fatalf("fgetc of a \"w\" stream: %v, ferror %v, feof %v, errno %v", c, Xferror(tls, f), Xfeof(tls, f), crtErrno(tls))
	}

	Xclearerr(tls, f)
	p := tls.Alloc(16)
	defer tls.Free(16)
	if n := Xfread(tls, p, 1, 16, f); n != 0 || Xferror(tls, f) == 0 {
		t.Fatalf("fread of a \"w\" stream: %v, ferror %v", n, Xferror(tls, f))
	}

	if Xfputs(tls, crtCString(t, "abc"), f) < 0 || Xfflush(tls, f) != 0 || Xfclose(tls, f) != 0 {
		t.Fatal("fputs/fflush/fclose")
	}

	f = Xfopen(tls, fn, crtCString(t, "rb"))
	crtSetErrno(tls, 0)
	if n := Xfwrite(tls, crtCString(t, "x"), 1, 1, f); n != 0 || Xferror(tls, f) == 0 || crtErrno(tls) == 0 {
		t.Fatalf("fwrite to an \"r\" stream: %v, ferror %v, errno %v", n, Xferror(tls, f), crtErrno(tls))
	}

	Xclearerr(tls, f)
	if n := Xfread(tls, p, 1, 16, f); n != 3 || Xfeof(tls, f) == 0 || Xferror(tls, f) != 0 {
		t.Fatalf("fread: %v, feof %v, ferror %v; want 3, EOF", n, Xfeof(tls, f), Xferror(tls, f))
	}

	Xfclose(tls, f)
	if f := Xfopen(tls, fn, crtCString(t, "rw")); f != 0 || crtErrno(tls) != errno.EINVAL {
		t.Fatalf("fopen mode rw: %#x, errno %v; want 0, EINVAL", f, crtErrno(tls))
	}
}

// files.lua: flushing a device works.
func TestCrtFflush(t *testing.T) {
	tls := crtTLS(t)
	f := Xfopen(tls, crtCString(t, "NUL"), crtCString(t, "w"))
	if f == 0 {
		t.Fatal("fopen NUL")
	}

	if Xfputs(tls, crtCString(t, "abcd"), f) < 0 || Xfflush(tls, f) != 0 || Xfflush(tls, 0) != 0 || Xfclose(tls, f) != 0 {
		t.Fatalf("fflush of NUL failed, errno %v", crtErrno(tls))
	}
}

func TestCrtPopen(t *testing.T) {
	tls := crtTLS(t)
	p := X_popen(tls, crtCString(t, `echo hi "there"`), crtCString(t, "r"))
	if p == 0 {
		t.Fatalf("_popen: errno %v", crtErrno(tls))
	}

	b := tls.Alloc(100)
	defer tls.Free(100)
	n := Xfread(tls, b, 1, 100, p)
	if g := string(unsafe.Slice((*byte)(unsafe.Pointer(b)), n)); g != "hi \"there\"\r\n" {
		t.Errorf("_popen read %q", g)
	}

	if rc := X_pclose(tls, p); rc != 0 {
		t.Errorf("_pclose = %v, want 0", rc)
	}

	if rc := X_pclose(tls, X_popen(tls, crtCString(t, "exit 5"), crtCString(t, "r"))); rc != 5 {
		t.Errorf("_pclose of exit 5 = %v", rc)
	}

	fn := filepath.Join(t.TempDir(), "piped")
	p = X_popen(tls, crtCString(t, "more > "+fn), crtCString(t, "w"))
	if p == 0 {
		t.Fatalf("_popen w: errno %v", crtErrno(tls))
	}

	Xfputs(tls, crtCString(t, "line1\nline2\n"), p)
	if rc := X_pclose(tls, p); rc != 0 {
		t.Errorf("_pclose of more = %v", rc)
	}

	if g, err := os.ReadFile(fn); err != nil || !strings.Contains(string(g), "line1") || !strings.Contains(string(g), "line2") {
		t.Errorf("more wrote %q, %v", g, err)
	}

	crtSetErrno(tls, 0)
	if p := X_popen(tls, crtCString(t, "echo x"), crtCString(t, "rw")); p != 0 || crtErrno(tls) != errno.EINVAL {
		t.Errorf("_popen mode rw: %#x, errno %v; want 0, EINVAL", p, crtErrno(tls))
	}

	f := Xfopen(tls, crtCString(t, fn), crtCString(t, "r"))
	if rc := X_pclose(tls, f); rc != -1 || crtErrno(tls) != errno.EINVAL {
		t.Errorf("_pclose of an fopen stream: %v, errno %v; want -1, EINVAL", rc, crtErrno(tls))
	}

	Xfclose(tls, f)
}

func TestCrtSystem(t *testing.T) {
	tls := crtTLS(t)
	if rc := Xsystem(tls, 0); rc == 0 {
		t.Errorf("system(NULL) = 0, want nonzero")
	}

	if rc := Xsystem(tls, crtCString(t, "exit 3")); rc != 3 {
		t.Errorf("system(exit 3) = %v", rc)
	}
}

func TestCrtRenameRemove(t *testing.T) {
	tls := crtTLS(t)
	dir := t.TempDir()
	f, g, sub := filepath.Join(dir, "f"), filepath.Join(dir, "g"), filepath.Join(dir, "sub")
	os.WriteFile(f, []byte("F"), 0o666)
	os.WriteFile(g, []byte("G"), 0o666)
	os.Mkdir(sub, 0o777)
	if rc := Xrename(tls, crtCString(t, f), crtCString(t, g)); rc != -1 || crtErrno(tls) != errno.EEXIST {
		t.Errorf("rename onto an existing file: %v, errno %v; want -1, EEXIST", rc, crtErrno(tls))
	}

	if b, _ := os.ReadFile(g); string(b) != "G" {
		t.Errorf("rename replaced the existing file: %q", b)
	}

	h := filepath.Join(dir, "h")
	if rc := Xrename(tls, crtCString(t, f), crtCString(t, h)); rc != 0 {
		t.Errorf("rename: %v, errno %v", rc, crtErrno(tls))
	}

	if rc := Xrename(tls, crtCString(t, f), crtCString(t, h)); rc != -1 || crtErrno(tls) != errno.ENOENT {
		t.Errorf("rename of a missing file: %v, errno %v; want -1, ENOENT", rc, crtErrno(tls))
	}

	if rc := Xremove(tls, crtCString(t, sub)); rc != -1 || crtErrno(tls) != errno.EACCES {
		t.Errorf("remove of a directory: %v, errno %v; want -1, EACCES", rc, crtErrno(tls))
	}

	if rc := Xremove(tls, crtCString(t, h)); rc != 0 {
		t.Errorf("remove: %v, errno %v", rc, crtErrno(tls))
	}

	if rc := Xremove(tls, crtCString(t, h)); rc != -1 || crtErrno(tls) != errno.ENOENT {
		t.Errorf("remove of a missing file: %v, errno %v; want -1, ENOENT", rc, crtErrno(tls))
	}
}

func TestCrtTmp(t *testing.T) {
	tls := crtTLS(t)
	tmp := os.TempDir()
	s := GoString(Xtmpnam(tls, 0))
	if !strings.HasPrefix(strings.ToLower(s), strings.ToLower(tmp)) || len(s) >= 260 {
		t.Errorf("tmpnam(NULL) = %q, want a path in %q", s, tmp)
	}

	if _, err := os.Lstat(s); !os.IsNotExist(err) {
		t.Errorf("tmpnam(NULL) = %q, which exists", s)
	}

	b := tls.Alloc(260)
	defer tls.Free(260)
	if p := Xtmpnam(tls, b); p != b || GoString(b) == s {
		t.Errorf("tmpnam(buf) = %#x %q", p, GoString(b))
	}

	f := Xtmpfile(tls)
	if f == 0 {
		t.Fatalf("tmpfile: errno %v", crtErrno(tls))
	}

	Xfputs(tls, crtCString(t, "xyz"), f)
	Xfseek(tls, f, 0, 0)
	if c := Xfgetc(tls, f); c != 'x' {
		t.Errorf("tmpfile read back %v", c)
	}

	if Xfclose(tls, f) != 0 {
		t.Error("fclose of tmpfile")
	}
}

// luaL_loadfilex reopens a binary chunk with "rb".
func TestCrtFreopen(t *testing.T) {
	tls := crtTLS(t)
	fn := crtCString(t, filepath.Join(t.TempDir(), "f"))
	f := Xfopen(tls, fn, crtCString(t, "w"))
	Xfputs(tls, crtCString(t, "x"), f)
	if r := Xfreopen(tls, fn, crtCString(t, "rb"), f); r != f {
		t.Fatalf("freopen = %#x, want the same stream %#x; errno %v", r, f, crtErrno(tls))
	}

	if c := Xfgetc(tls, f); c != 'x' {
		t.Errorf("fgetc after freopen = %v", c)
	}

	if r := Xfreopen(tls, 0, crtCString(t, "rb"), f); r != 0 || crtErrno(tls) != errno.EINVAL {
		t.Errorf("freopen(NULL): %#x, errno %v; want 0, EINVAL", r, crtErrno(tls))
	}

	if r := Xfreopen(tls, crtCString(t, filepath.Join(t.TempDir(), "missing")), crtCString(t, "r"), f); r != 0 || crtErrno(tls) != errno.ENOENT {
		t.Errorf("freopen of a missing file: %#x, errno %v; want 0, ENOENT", r, crtErrno(tls))
	}
}

func TestCrtLocaleconv(t *testing.T) {
	tls := crtTLS(t)
	lc := (*ucrtLconv)(unsafe.Pointer(Xlocaleconv(tls)))
	if g := GoString(lc.decimal_point); g != "." {
		t.Errorf("decimal_point %q", g)
	}

	for i, p := range []uintptr{lc.thousands_sep, lc.grouping, lc.int_curr_symbol, lc.currency_symbol, lc.mon_decimal_point, lc.mon_thousands_sep, lc.mon_grouping, lc.positive_sign, lc.negative_sign} {
		if p == 0 || GoString(p) != "" {
			t.Errorf("string field %v: %#x %q, want \"\"", i+1, p, GoString(p))
		}
	}

	for i, c := range []int8{lc.int_frac_digits, lc.frac_digits, lc.p_cs_precedes, lc.p_sep_by_space, lc.n_cs_precedes, lc.n_sep_by_space, lc.p_sign_posn, lc.n_sign_posn} {
		if c != 127 {
			t.Errorf("char field %v: %v, want CHAR_MAX", i, c)
		}
	}

	if c := *(*uint16)(unsafe.Pointer(lc.w[0])); c != '.' {
		t.Errorf("_W_decimal_point %q", rune(c))
	}
}

func TestCrtCtype(t *testing.T) {
	tls := crtTLS(t)
	in := func(c int32, ranges ...[2]int32) bool {
		for _, r := range ranges {
			if c >= r[0] && c <= r[1] {
				return true
			}
		}
		return false
	}
	for c := int32(-1); c < 256; c++ {
		if g, w := Xiscntrl(tls, c) != 0, in(c, [2]int32{0, 31}, [2]int32{127, 127}); g != w {
			t.Errorf("iscntrl(%v) %v", c, g)
		}
		if g, w := Xisgraph(tls, c) != 0, in(c, [2]int32{33, 126}); g != w {
			t.Errorf("isgraph(%v) %v", c, g)
		}
		if g, w := Xispunct(tls, c) != 0, in(c, [2]int32{33, 47}, [2]int32{58, 64}, [2]int32{91, 96}, [2]int32{123, 126}); g != w {
			t.Errorf("ispunct(%v) %v", c, g)
		}
	}
	if Xstrcoll(tls, crtCString(t, "a"), crtCString(t, "b")) >= 0 || Xstrcoll(tls, crtCString(t, "A"), crtCString(t, "a")) >= 0 || Xstrcoll(tls, crtCString(t, "a"), crtCString(t, "a")) != 0 {
		t.Error("strcoll")
	}
}

func TestCrtClockTime(t *testing.T) {
	tls := crtTLS(t)
	c0 := Xclock(tls)
	gotime.Sleep(20 * gotime.Millisecond)
	if c1 := Xclock(tls); c0 < 0 || c1-c0 < 15 {
		t.Errorf("clock %v, then %v after 20 ms", c0, c1)
	}

	now := gotime.Now().Unix()
	p := tls.Alloc(8)
	defer tls.Free(8)
	if g := int64(Xtime(tls, 0)); g < now || g > now+2 {
		t.Errorf("time %v, want about %v", g, now)
	}

	if g := X_time64(tls, p); g < now || g > now+2 || *(*int64)(unsafe.Pointer(p)) != g {
		t.Errorf("_time64 %v, stored %v; want about %v", g, *(*int64)(unsafe.Pointer(p)), now)
	}

	if g := X_difftime64(tls, 1<<40, -1); g != 1<<40+1 {
		t.Errorf("_difftime64 = %v", g)
	}

	if g := Xdifftime(tls, 7, 10); g != -3 {
		t.Errorf("difftime = %v", g)
	}
}

// The 64-bit time functions use all 64 bits on windows/386 too, where time_t has
// 32.
func TestCrtTime64(t *testing.T) {
	tls := crtTLS(t)
	p := tls.Alloc(8)
	defer tls.Free(8)
	const y2100 = 4102444800 // 2100-01-01 00:00:00 UTC
	for _, v := range []struct {
		t                   int64
		year, mon, mday, hh int32
	}{
		{y2100, 200, 0, 1, 0},
		{-1, 69, 11, 31, 23},
		{1 << 40, 34912, 1, 20, 0}, // year 36812
	} {
		*(*int64)(unsafe.Pointer(p)) = v.t
		tm := (*time.Tm)(unsafe.Pointer(X_gmtime64(tls, p)))
		if tm == nil || tm.Ftm_year != v.year || tm.Ftm_mon != v.mon || tm.Ftm_mday != v.mday || tm.Ftm_hour != v.hh {
			t.Errorf("_gmtime64(%v) = %+v", v.t, tm)
		}
	}

	*(*int64)(unsafe.Pointer(p)) = y2100
	ptm := X_localtime64(tls, p)
	if ptm == 0 {
		t.Fatalf("_localtime64(%v): errno %v", int64(y2100), crtErrno(tls))
	}

	if y := (*time.Tm)(unsafe.Pointer(ptm)).Ftm_year; y != 199 && y != 200 {
		t.Errorf("_localtime64(%v) year %v", int64(y2100), y)
	}

	tm := *(*time.Tm)(unsafe.Pointer(ptm))
	if g := X_mktime64(tls, uintptr(unsafe.Pointer(&tm))); g != y2100 {
		t.Errorf("_mktime64 of _localtime64(%v) = %v", int64(y2100), g)
	}
}

func TestCrtGetModuleFileNameA(t *testing.T) {
	tls := crtTLS(t)
	b := tls.Alloc(1024)
	defer tls.Free(1024)
	n := XGetModuleFileNameA(tls, 0, b, 1024)
	exe, _ := os.Executable()
	if g := GoString(b); n == 0 || int(n) != len(g) || !strings.EqualFold(filepath.Base(g), filepath.Base(exe)) {
		t.Errorf("GetModuleFileNameA = %v %q, want %q", n, g, exe)
	}

	if n := XFormatMessageA(tls, windows.FORMAT_MESSAGE_FROM_SYSTEM|windows.FORMAT_MESSAGE_IGNORE_INSERTS, 0, 2, 0, b, 1024, 0); n == 0 || GoString(b) == "" {
		t.Errorf("FormatMessageA(2) = %v %q", n, GoString(b))
	}
}

// abort exits with 3; _assert says what failed first.
func TestCrtAbort(t *testing.T) {
	if os.Getenv("LIBC_TEST_CRT_ABORT") != "" {
		tls := NewTLS()
		X_assert(tls, mustCString("1 == 2"), mustCString("f.c"), 7)
		return
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestCrtAbort$")
	cmd.Env = append(os.Environ(), "LIBC_TEST_CRT_ABORT=1")
	out, _ := cmd.CombinedOutput()
	if code := cmd.ProcessState.ExitCode(); code != 3 || !strings.Contains(string(out), "Assertion failed: 1 == 2, file f.c, line 7\n") {
		t.Errorf("exit code %v, output %q", code, out)
	}
}

// crtFile returns a function that reads the file name as the system has it.
func crtFile(t *testing.T, name string) func() string {
	return func() string {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}

		return string(b)
	}
}

// files.lua's "testing buffers": a full buffer keeps the output until fflush
// or fclose, no buffer writes it at once, a line buffer at a newline.
func TestCrtBufferModes(t *testing.T) {
	tls := crtTLS(t)
	name := filepath.Join(t.TempDir(), "f")
	fn := crtCString(t, name)
	content := crtFile(t, name)
	f := Xfopen(tls, fn, crtCString(t, "w"))
	if f == 0 {
		t.Fatalf("fopen: errno %v", crtErrno(tls))
	}

	if Xsetvbuf(tls, f, 0, stdio.X_IOFBF, 2000) != 0 {
		t.Fatal("setvbuf _IOFBF")
	}

	Xfputs(tls, crtCString(t, "x"), f)
	if g := content(); g != "" {
		t.Errorf("a full buffer wrote %q before fflush", g)
	}

	if Xfflush(tls, f) != 0 || content() != "x" {
		t.Errorf("after fflush: %q", content())
	}

	if Xsetvbuf(tls, f, 0, stdio.X_IONBF, 0) != 0 {
		t.Fatal("setvbuf _IONBF")
	}

	Xfputs(tls, crtCString(t, "y"), f)
	if g := content(); g != "xy" {
		t.Errorf("no buffer: %q, want \"xy\"", g)
	}

	if Xsetvbuf(tls, f, 0, stdio.X_IOLBF, 100) != 0 {
		t.Fatal("setvbuf _IOLBF")
	}

	Xfputs(tls, crtCString(t, "z"), f)
	if g := content(); g != "xy" {
		t.Errorf("a line buffer wrote %q before the newline", g)
	}

	Xfputc(tls, '\n', f)
	Xfputs(tls, crtCString(t, "w"), f)
	if g := content(); g != "xyz\n" {
		t.Errorf("a line buffer at the newline: %q, want \"xyz\\n\"", g)
	}

	if Xfclose(tls, f) != 0 || content() != "xyz\nw" {
		t.Errorf("after fclose: %q", content())
	}

	// A stream is fully buffered from the start, and output larger than
	// the buffer is written at once.
	f = Xfopen(tls, fn, crtCString(t, "a"))
	Xfputs(tls, crtCString(t, "v"), f)
	if g := content(); g != "xyz\nw" {
		t.Errorf("a new stream wrote %q before fflush", g)
	}

	big := strings.Repeat("0123456789", 500)
	if n := Xfwrite(tls, crtCString(t, big), 1, types.Size_t(len(big)), f); int(n) != len(big) || content() != "xyz\nwv"+big {
		t.Errorf("fwrite of %v bytes: %v, the file has %v bytes", len(big), n, len(content()))
	}

	Xfclose(tls, f)
	f = Xfopen(tls, fn, crtCString(t, "w"))
	Xsetbuf(tls, f, 0)
	Xfputs(tls, crtCString(t, "u"), f)
	if g := content(); g != "u" {
		t.Errorf("setbuf(NULL): %q, want \"u\"", g)
	}

	crtSetErrno(tls, 0)
	if r := Xsetvbuf(tls, f, 0, 1, 100); r != -1 || crtErrno(tls) != errno.EINVAL {
		t.Errorf("setvbuf mode 1: %v, errno %v; want -1, EINVAL", r, crtErrno(tls))
	}

	crtSetErrno(tls, 0)
	if r := Xsetvbuf(tls, f, 0, stdio.X_IOFBF, 1); r != -1 || crtErrno(tls) != errno.EINVAL {
		t.Errorf("setvbuf size 1: %v, errno %v; want -1, EINVAL", r, crtErrno(tls))
	}

	Xfclose(tls, f)
}

// Reading through a small buffer: fgetc, ungetc, fread, ftell and fseek keep
// the position of the reader.
func TestCrtBufferRead(t *testing.T) {
	tls := crtTLS(t)
	name := filepath.Join(t.TempDir(), "f")
	data := make([]byte, 10000)
	for i := range data {
		data[i] = byte(i*7 + i>>8)
	}
	if err := os.WriteFile(name, data, 0o666); err != nil {
		t.Fatal(err)
	}

	f := Xfopen(tls, crtCString(t, name), crtCString(t, "rb"))
	if f == 0 {
		t.Fatalf("fopen: errno %v", crtErrno(tls))
	}

	defer Xfclose(tls, f)
	Xsetvbuf(tls, f, 0, stdio.X_IOFBF, 512)
	for i := 0; i < 5000; i++ {
		if c := Xfgetc(tls, f); c != int32(data[i]) {
			t.Fatalf("fgetc #%v = %v, want %v", i, c, data[i])
		}
	}

	if n := Xftell(tls, f); n != 5000 {
		t.Errorf("ftell = %v, want 5000", n)
	}

	Xungetc(tls, 'Q', f)
	if n := Xftell(tls, f); n != 4999 {
		t.Errorf("ftell after ungetc = %v, want 4999", n)
	}

	if c := Xfgetc(tls, f); c != 'Q' {
		t.Errorf("fgetc after ungetc = %v, want 'Q'", c)
	}

	p := tls.Alloc(3000)
	defer tls.Free(3000)
	b := unsafe.Slice((*byte)(unsafe.Pointer(p)), 3000)
	if n := Xfread(tls, p, 1, 3000, f); n != 3000 || string(b) != string(data[5000:8000]) {
		t.Errorf("fread = %v, the bytes match %v", n, string(b) == string(data[5000:8000]))
	}

	if Xfseek(tls, f, -100, unistd.SEEK_CUR) != 0 || Xftell(tls, f) != 7900 {
		t.Errorf("fseek -100 SEEK_CUR: ftell %v, want 7900", Xftell(tls, f))
	}

	if c := Xfgetc(tls, f); c != int32(data[7900]) {
		t.Errorf("fgetc after fseek = %v, want %v", c, data[7900])
	}

	if n := Xfread(tls, p, 1, 3000, f); n != 2099 || Xfeof(tls, f) == 0 || Xferror(tls, f) != 0 || string(b[:n]) != string(data[7901:]) {
		t.Errorf("fread to the end = %v, feof %v, ferror %v; want 2099, EOF", n, Xfeof(tls, f), Xferror(tls, f))
	}

	Xrewind(tls, f)
	if c := Xfgetc(tls, f); c != int32(data[0]) || Xfeof(tls, f) != 0 {
		t.Errorf("fgetc after rewind = %v, feof %v", c, Xfeof(tls, f))
	}
}

// Switching between reading and writing an update stream keeps the position.
func TestCrtBufferUpdate(t *testing.T) {
	tls := crtTLS(t)
	name := filepath.Join(t.TempDir(), "f")
	content := crtFile(t, name)
	f := Xfopen(tls, crtCString(t, name), crtCString(t, "w+"))
	if f == 0 {
		t.Fatalf("fopen: errno %v", crtErrno(tls))
	}

	defer Xfclose(tls, f)
	Xfputs(tls, crtCString(t, "hello world"), f)
	if n := Xftell(tls, f); n != 11 || content() != "" {
		t.Errorf("ftell of buffered output = %v, the file has %q", n, content())
	}

	Xrewind(tls, f)
	if g := content(); g != "hello world" {
		t.Errorf("rewind wrote out %q", g)
	}

	p := tls.Alloc(4)
	defer tls.Free(4)
	if c := Xfgetc(tls, f); c != 'h' || Xfread(tls, p, 1, 4, f) != 4 || string(GoBytes(p, 4)) != "ello" || Xftell(tls, f) != 5 {
		t.Errorf("reading back: %v %q, ftell %v", c, GoBytes(p, 4), Xftell(tls, f))
	}

	Xfputc(tls, 'X', f)
	if c := Xfgetc(tls, f); c != 'w' || Xftell(tls, f) != 7 {
		t.Errorf("fgetc after fputc = %v, ftell %v; want 'w', 7", c, Xftell(tls, f))
	}

	if g := content(); g != "helloXworld" {
		t.Errorf("the file has %q, want \"helloXworld\"", g)
	}
}

func TestCrtFflushAll(t *testing.T) {
	tls := crtTLS(t)
	dir := t.TempDir()
	var fs []uintptr
	var contents []func() string
	for _, s := range []string{"a", "b"} {
		name := filepath.Join(dir, s)
		f := Xfopen(tls, crtCString(t, name), crtCString(t, "w"))
		if f == 0 {
			t.Fatalf("fopen: errno %v", crtErrno(tls))
		}

		defer Xfclose(tls, f)
		Xfputs(tls, crtCString(t, s), f)
		fs = append(fs, f)
		contents = append(contents, crtFile(t, name))
	}
	if contents[0]() != "" || contents[1]() != "" {
		t.Fatal("output written before fflush")
	}

	if Xfflush(tls, 0) != 0 || contents[0]() != "a" || contents[1]() != "b" {
		t.Errorf("fflush(NULL): %q %q", contents[0](), contents[1]())
	}
}

// exit writes out what the streams buffered, _exit does not. With a buffer on
// stdout, printf, fputs, puts and putchar all go through it, in order.
func TestCrtBufferExit(t *testing.T) {
	if name := os.Getenv("LIBC_TEST_CRT_EXIT"); name != "" {
		tls := NewTLS()
		f := Xfopen(tls, mustCString(name), mustCString("w"))
		Xfputs(tls, mustCString("pending"), f)
		stdout := X__acrt_iob_func(tls, 1)
		Xsetvbuf(tls, stdout, 0, stdio.X_IOFBF, 4096)
		Xprintf(tls, mustCString("a"), 0)
		Xfputs(tls, mustCString("b"), stdout)
		Xputs(tls, mustCString("c"))
		Xputchar(tls, 'd')
		Xfputs(tls, mustCString("E"), X__acrt_iob_func(tls, 2))
		if os.Getenv("LIBC_TEST_CRT_EXIT_RAW") != "" {
			X_exit(tls, 5)
		}

		Xexit(tls, 4)
	}

	for _, test := range []struct {
		raw     bool
		code    int
		out     string
		content string
	}{
		{false, 4, "Eabc\nd", "pending"},
		{true, 5, "E", ""},
	} {
		name := filepath.Join(t.TempDir(), "f")
		cmd := exec.Command(os.Args[0], "-test.run=^TestCrtBufferExit$")
		cmd.Env = append(os.Environ(), "LIBC_TEST_CRT_EXIT="+name)
		if test.raw {
			cmd.Env = append(cmd.Env, "LIBC_TEST_CRT_EXIT_RAW=1")
		}
		out, _ := cmd.CombinedOutput()
		b, _ := os.ReadFile(name)
		if code := cmd.ProcessState.ExitCode(); code != test.code || string(out) != test.out || string(b) != test.content {
			t.Errorf("_exit %v: exit code %v, output %q, the file has %q; want %v, %q, %q", test.raw, code, out, b, test.code, test.out, test.content)
		}
	}
}

// The cost of fgetc with and without a buffer, as lua's io.read and io.lines
// call it.
func BenchmarkCrtFgetc(b *testing.B) {
	name := filepath.Join(b.TempDir(), "f")
	if err := os.WriteFile(name, []byte(strings.Repeat("0123456789abcdef", 4096)), 0o666); err != nil {
		b.Fatal(err)
	}

	for _, test := range []struct {
		name string
		mode int32
	}{
		{"unbuffered", stdio.X_IONBF},
		{"buffered", stdio.X_IOFBF},
	} {
		b.Run(test.name, func(b *testing.B) {
			tls := NewTLS()
			defer tls.Close()

			f := Xfopen(tls, mustCString(name), mustCString("rb"))
			if f == 0 {
				b.Fatal("fopen")
			}

			defer Xfclose(tls, f)
			Xsetvbuf(tls, f, 0, test.mode, streamBufSize)
			b.SetBytes(1)
			for range b.N {
				if Xfgetc(tls, f) < 0 {
					Xrewind(tls, f)
				}
			}
		})
	}
}
