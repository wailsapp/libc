// Copyright 2025 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package libc // import "modernc.org/libc"

import (
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"unsafe"

	_ "golang.org/x/tools/go/packages" // genasm.go
	ccgo "modernc.org/ccgo/v4/lib"
	_ "modernc.org/goabi0" // genasm.go
	"modernc.org/libc/errno"
)

var (
	goarch = runtime.GOARCH
	goos   = runtime.GOOS
)

// https://gitlab.com/cznic/libc/-/issues/42
func TestIssue42(t *testing.T) {
	if goos == "windows" {
		t.Skip("SKIP: windows")
	}

	dir := t.TempDir()

	defer os.Remove("test_pread_pwrite.txt")

	gof := filepath.Join(dir, "main.go")
	if err := ccgo.NewTask(
		goos, goarch,
		[]string{
			os.Args[0],
			"-ignore-unsupported-alignment",
			"-o", gof,
			filepath.Join("testdata", "pread_test.c"),
		},
		os.Stdout, os.Stderr,
		nil,
	).Main(); err != nil {
		t.Fatal(err)
	}

	b, err := exec.Command("go", "run", gof).CombinedOutput()
	if err != nil {
		t.Fatalf("FAIL err=%v\n%s", err, b)
	}

	t.Logf("%s", b)
}

func TestPutchar(t *testing.T) {
	tls := NewTLS()

	defer tls.Close()

	for c := '!'; c < 127; c++ {
		Xputchar(tls, int32(c))
	}
	Xputchar(tls, '\r')
	Xputchar(tls, '\n')
}

var (
	strlen0 = [...]byte{0}
	strlen1 = [...]byte{1, 0}
)

func TestStrlen(t *testing.T) {
	if g, e := strlen(0), Tsize_t(0); g != e {
		t.Fatal(g, e)
	}

	if g, e := strlen(uintptr(unsafe.Pointer(&strlen0[0]))), Tsize_t(0); g != e {
		t.Fatal(g, e)
	}

	if g, e := strlen(uintptr(unsafe.Pointer(&strlen1[0]))), Tsize_t(1); g != e {
		t.Fatal(g, e)
	}
}

// TestVaListString checks that a Go string is rejected instead of landing in the
// va_list as its 16 byte {ptr, len} header, which C would read as a char* and,
// Go strings not being NUL terminated, walk past the end of, appending adjacent
// Go heap. See https://gitlab.com/cznic/quickjs/-/issues/14.
func TestVaListString(t *testing.T) {
	defer func() {
		e := "libc.VaList: a Go string is not a valid C variadic argument, use CString"
		switch g := recover().(type) {
		case nil:
			t.Fatal("VaList accepted a Go string")
		case string:
			if g != e {
				t.Fatalf("got %q, expected %q", g, e)
			}
		default:
			t.Fatalf("got a %T panic value: %v", g, g)
		}
	}()

	VaList(uintptr(unsafe.Pointer(&valist[0])), "foo")
}

// %a and %A as musl prints them. Both paths run it: printf.go on the
// hand-written ports, musl's vfprintf on linux.
//
// %.12a is missing on purpose: musl, where long double is double, prints all
// 13 fraction digits for it.
func TestSnprintfHexFloat(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	// Not a Go array: the stack can move while snprintf runs.
	const outSize = 128
	out := Xmalloc(tls, outSize)
	defer Xfree(tls, out)
	pf := func(f string, args ...interface{}) string {
		copy(formatString[:], f+"\x00")
		n := Xsnprintf(tls, out, outSize, uintptr(unsafe.Pointer(&formatString[0])), VaList(uintptr(unsafe.Pointer(&valist[0])), args...))
		if n < 0 || n >= outSize {
			t.Fatalf("%s %v: snprintf returned %d", f, args, n)
		}
		return string(unsafe.Slice((*byte)(unsafe.Pointer(out)), n))
	}
	negZero := math.Copysign(0, -1)
	negNaN := math.Float64frombits(0xfff8000000000000)
	for _, test := range []struct {
		fmt  string
		args []interface{}
		want string
	}{
		{"%a", []interface{}{0.1}, "0x1.999999999999ap-4"},
		{"%A", []interface{}{0.1}, "0X1.999999999999AP-4"},
		{"%a", []interface{}{-0.1}, "-0x1.999999999999ap-4"},
		{"%La", []interface{}{0.1}, "0x1.999999999999ap-4"},
		{"%a", []interface{}{1.0 / 3}, "0x1.5555555555555p-2"},
		{"%a", []interface{}{1.0}, "0x1p+0"},
		{"%a", []interface{}{-2.0}, "-0x1p+1"},
		{"%a", []interface{}{0.5}, "0x1p-1"},
		{"%a", []interface{}{1e30}, "0x1.93e5939a08ceap+99"},
		{"%a", []interface{}{-3e-20}, "-0x1.1b578c96db19bp-65"},
		{"%a", []interface{}{math.MaxFloat64}, "0x1.fffffffffffffp+1023"},
		{"%a", []interface{}{math.SmallestNonzeroFloat64}, "0x1p-1074"},
		{"%a", []interface{}{math.Float64frombits(0x000fffffffffffff)}, "0x1.ffffffffffffep-1023"},
		{"%a", []interface{}{0.0}, "0x0p+0"},
		{"%A", []interface{}{0.0}, "0X0P+0"},
		{"%a", []interface{}{negZero}, "-0x0p+0"},
		{"%.3a", []interface{}{0.0}, "0x0.000p+0"},
		{"%#a", []interface{}{0.0}, "0x0.p+0"},
		{"%+.2A", []interface{}{12.0}, "+0X1.80P+3"},
		{"%.4A", []interface{}{-12.0}, "-0X1.8000P+3"},
		{"%.3a", []interface{}{0.1}, "0x1.99ap-4"},
		{"%.0a", []interface{}{1.5}, "0x2p+0"},
		{"%.0a", []interface{}{1.25}, "0x1p+0"},
		{"%.1a", []interface{}{1.96875}, "0x2.0p+0"},
		{"%.1a", []interface{}{1.90625}, "0x1.ep+0"},
		{"%.1a", []interface{}{-1.96875}, "-0x2.0p+0"},
		{"%.13a", []interface{}{0.1}, "0x1.999999999999ap-4"},
		{"%.15a", []interface{}{1.0}, "0x1.000000000000000p+0"},
		{"%.*a", []interface{}{int32(-1), 0.1}, "0x1.999999999999ap-4"},
		{"%#a", []interface{}{1.0}, "0x1.p+0"},
		{"%#.0a", []interface{}{1.0}, "0x1.p+0"},
		{"%+a", []interface{}{1.0}, "+0x1p+0"},
		{"% a", []interface{}{1.0}, " 0x1p+0"},
		{"%+ a", []interface{}{1.0}, "+0x1p+0"},
		{"%25a", []interface{}{0.1}, "     0x1.999999999999ap-4"},
		{"%-25a|", []interface{}{0.1}, "0x1.999999999999ap-4     |"},
		{"%025a", []interface{}{-0.1}, "-0x00001.999999999999ap-4"},
		{"%-025a|", []interface{}{-0.1}, "-0x1.999999999999ap-4    |"},
		{"%*a|", []interface{}{int32(-12), 1.0}, "0x1p+0      |"},
		{"%*a", []interface{}{int32(12), 1.0}, "      0x1p+0"},
		{"%3a", []interface{}{1.0}, "0x1p+0"},
		{"%a", []interface{}{math.Inf(1)}, "inf"},
		{"%A", []interface{}{math.Inf(-1)}, "-INF"},
		{"%+a", []interface{}{math.Inf(1)}, "+inf"},
		{"%010a", []interface{}{math.Inf(1)}, "       inf"},
		{"%-6a|", []interface{}{math.Inf(1)}, "inf   |"},
		{"%a", []interface{}{math.NaN()}, "nan"},
		{"%A", []interface{}{math.NaN()}, "NAN"},
		{"%a", []interface{}{negNaN}, "-nan"},
		{"x%ay%Az", []interface{}{1.0, 2.0}, "x0x1p+0y0X1P+1z"},
	} {
		if g := pf(test.fmt, test.args...); g != test.want {
			t.Errorf("%s %v: got %q, want %q", test.fmt, test.args, g, test.want)
		}
	}
}

// Infinities and NaNs for %e, %f and %g as musl prints them, and a negative
// precision from '*', which C takes as if it were missing. Both paths run it.
func TestSnprintfNonFinite(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	// Not a Go array: the stack can move while snprintf runs.
	const outSize = 128
	out := Xmalloc(tls, outSize)
	defer Xfree(tls, out)
	pf := func(f string, args ...interface{}) string {
		copy(formatString[:], f+"\x00")
		n := Xsnprintf(tls, out, outSize, uintptr(unsafe.Pointer(&formatString[0])), VaList(uintptr(unsafe.Pointer(&valist[0])), args...))
		if n < 0 || n >= outSize {
			t.Fatalf("%s %v: snprintf returned %d", f, args, n)
		}
		return string(unsafe.Slice((*byte)(unsafe.Pointer(out)), n))
	}
	inf := math.Inf(1)
	negNaN := math.Float64frombits(0xfff8000000000000)
	for _, test := range []struct {
		fmt  string
		args []interface{}
		want string
	}{
		{"%.14g", []interface{}{inf}, "inf"},
		{"%.14g", []interface{}{-inf}, "-inf"},
		{"%.14g", []interface{}{math.NaN()}, "nan"},
		{"%.14g", []interface{}{negNaN}, "-nan"},
		{"%f", []interface{}{inf}, "inf"},
		{"%f", []interface{}{-inf}, "-inf"},
		{"%F", []interface{}{-inf}, "-INF"},
		{"%F", []interface{}{math.NaN()}, "NAN"},
		{"%e", []interface{}{inf}, "inf"},
		{"%e", []interface{}{-inf}, "-inf"},
		{"%E", []interface{}{math.NaN()}, "NAN"},
		{"%g", []interface{}{-inf}, "-inf"},
		{"%G", []interface{}{inf}, "INF"},
		{"%+f", []interface{}{inf}, "+inf"},
		{"% e", []interface{}{inf}, " inf"},
		{"%+g", []interface{}{math.NaN()}, "+nan"},
		{"%#g", []interface{}{inf}, "inf"},
		{"%5.1f", []interface{}{-inf}, " -inf"},
		{"%-6g|", []interface{}{math.NaN()}, "nan   |"},
		{"%010f", []interface{}{-inf}, "      -inf"},
		{"%-010e|", []interface{}{inf}, "inf       |"},
		{"%*g|", []interface{}{int32(-5), inf}, "inf  |"},
		{"%*g|", []interface{}{int32(5), inf}, "  inf|"},
		{"%2f", []interface{}{-inf}, "-inf"},
		{"%.*f", []interface{}{int32(-1), 1.5}, "1.500000"},
		{"%.*e", []interface{}{int32(-3), 1.5}, "1.500000e+00"},
		{"%.*g", []interface{}{int32(-1), 0.1}, "0.1"},
		{"%.14g", []interface{}{0.1}, "0.1"},
		{"%.14g", []interface{}{-1e15}, "-1e+15"},
		{"%.14g", []interface{}{math.Copysign(0, -1)}, "-0"},
		{"x%fy%Gz", []interface{}{-inf, math.NaN()}, "x-infyNANz"},
	} {
		if g := pf(test.fmt, test.args...); g != test.want {
			t.Errorf("%s %v: got %q, want %q", test.fmt, test.args, g, test.want)
		}
	}
}

// Integer conversions, %c and %s as musl prints them, including the flags,
// widths and precisions ISO C requires. Both paths run it.
func TestSnprintfIntegers(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	// Not a Go array: the stack can move while snprintf runs.
	const outSize = 128
	out := Xmalloc(tls, outSize)
	defer Xfree(tls, out)
	pf := func(f string, args ...interface{}) string {
		copy(formatString[:], f+"\x00")
		n := Xsnprintf(tls, out, outSize, uintptr(unsafe.Pointer(&formatString[0])), VaList(uintptr(unsafe.Pointer(&valist[0])), args...))
		if n < 0 || n >= outSize {
			t.Fatalf("%s %v: snprintf returned %d", f, args, n)
		}
		return string(unsafe.Slice((*byte)(unsafe.Pointer(out)), n))
	}
	alo, err := CString("alo")
	if err != nil {
		t.Fatal(err)
	}
	defer Xfree(tls, alo)
	utf8, err := CString("h\xc3\xa9llo")
	if err != nil {
		t.Fatal(err)
	}
	defer Xfree(tls, utf8)
	for _, test := range []struct {
		fmt  string
		args []interface{}
		want string
	}{
		// Lua's strings.lua.
		{"%#12llo", []interface{}{int64(10)}, "         012"},
		{"%#10llx", []interface{}{int64(100)}, "      0x64"},
		{"%#-17llX", []interface{}{int64(100)}, "0X64             "},
		{"%013lli", []interface{}{int64(-100)}, "-000000000100"},
		{"%2.5lld", []interface{}{int64(-100)}, "-00100"},
		{"%.llu", []interface{}{int64(0)}, ""},
		{"%-16c", []interface{}{int32(97)}, "a               "},
		{"%1c%-c%-1c%c", []interface{}{int32('a'), int32('b'), int32('c'), int32('d')}, "abcd"},
		{"%.0s", []interface{}{alo}, ""},
		{"%.s", []interface{}{alo}, ""},
		// Lua's files.lua.
		{"%2.2lld", []interface{}{int64(5)}, "05"},

		{"%.3d", []interface{}{int32(7)}, "007"},
		{"%5.3d", []interface{}{int32(-7)}, " -007"},
		{"%-6.3d|", []interface{}{int32(7)}, "007   |"},
		{"%08.3d", []interface{}{int32(7)}, "     007"},
		{"%08d", []interface{}{int32(-7)}, "-0000007"},
		{"%+.3d", []interface{}{int32(7)}, "+007"},
		{"% d", []interface{}{int32(7)}, " 7"},
		{"%+ d", []interface{}{int32(7)}, "+7"},
		{"%.0d", []interface{}{int32(0)}, ""},
		{"%5.0d|", []interface{}{int32(0)}, "     |"},
		{"%+.0d", []interface{}{int32(0)}, "+"},
		{"%d", []interface{}{int32(0)}, "0"},
		{"%.*d", []interface{}{int32(-1), int32(0)}, "0"},
		{"%.*d", []interface{}{int32(4), int32(42)}, "0042"},
		{"%*d|", []interface{}{int32(-5), int32(42)}, "42   |"},
		{"%lld", []interface{}{int64(math.MinInt64)}, "-9223372036854775808"},
		{"%.20lld", []interface{}{int64(math.MinInt64)}, "-09223372036854775808"},
		{"%hd", []interface{}{int32(65535)}, "-1"},
		{"%hhd", []interface{}{int32(255)}, "-1"},
		{"%+u", []interface{}{int32(5)}, "5"},
		{"% u", []interface{}{int32(5)}, "5"},
		{"%.4u", []interface{}{int32(5)}, "0005"},
		{"%llu", []interface{}{int64(-1)}, "18446744073709551615"},
		{"%hu", []interface{}{int32(-1)}, "65535"},
		{"%hhu", []interface{}{int32(-1)}, "255"},
		{"%o", []interface{}{int32(8)}, "10"},
		{"%#o", []interface{}{int32(8)}, "010"},
		{"%#o", []interface{}{int32(0)}, "0"},
		{"%#.0o", []interface{}{int32(0)}, "0"},
		{"%#.3o", []interface{}{int32(8)}, "010"},
		{"%#.5o", []interface{}{int32(8)}, "00010"},
		{"%.0o", []interface{}{int32(0)}, ""},
		{"%+ o", []interface{}{int32(8)}, "10"},
		{"%x", []interface{}{int32(255)}, "ff"},
		{"%X", []interface{}{int32(255)}, "FF"},
		{"%#x", []interface{}{int32(0)}, "0"},
		{"%#.0x|", []interface{}{int32(0)}, "|"},
		{"%#5.0x|", []interface{}{int32(0)}, "     |"},
		{"%#.4x", []interface{}{int32(255)}, "0x00ff"},
		{"%#08x", []interface{}{int32(255)}, "0x0000ff"},
		{"%#-8X|", []interface{}{int32(255)}, "0XFF    |"},
		{"%+ x", []interface{}{int32(255)}, "ff"},
		{"%llx", []interface{}{int64(-1)}, "ffffffffffffffff"},
		{"%c", []interface{}{int32('x')}, "x"},
		{"%3c|", []interface{}{int32('x')}, "  x|"},
		{"%*c|", []interface{}{int32(-3), int32('x')}, "x  |"},
		{"%s", []interface{}{alo}, "alo"},
		{"%5s|", []interface{}{alo}, "  alo|"},
		{"%-5s|", []interface{}{alo}, "alo  |"},
		{"%.2s", []interface{}{alo}, "al"},
		{"%5.2s|", []interface{}{alo}, "   al|"},
		{"%.*s", []interface{}{int32(-1), alo}, "alo"},
		{"%.*s", []interface{}{int32(1), alo}, "a"},
		// Bytes, not runes.
		{"%8s|", []interface{}{utf8}, "  h\xc3\xa9llo|"},
		{"%.2s|", []interface{}{utf8}, "h\xc3|"},
		{"%s", []interface{}{uintptr(0)}, "(null)"},
		{"%8s|", []interface{}{uintptr(0)}, "  (null)|"},
		{"%.3s", []interface{}{uintptr(0)}, "(nu"},
	} {
		if g := pf(test.fmt, test.args...); g != test.want {
			t.Errorf("%s %v: got %q, want %q", test.fmt, test.args, g, test.want)
		}
	}
}

// fwrite returns the number of complete items written and sets the stream's
// error flag when it cannot write. Both paths run it.
func TestFwriteError(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	cstr := func(s string) uintptr {
		p, err := CString(s)
		if err != nil {
			t.Fatal(err)
		}

		return p
	}
	fn := filepath.Join(t.TempDir(), "ro.txt")
	path := cstr(fn)
	defer Xfree(tls, path)
	data := cstr("abcdefg")
	defer Xfree(tls, data)
	w := cstr("w")
	defer Xfree(tls, w)
	r := cstr("r")
	defer Xfree(tls, r)

	f := Xfopen(tls, path, w)
	if f == 0 {
		t.Fatalf("fopen %q, \"w\" failed", fn)
	}

	if g, e := Xfwrite(tls, data, 2, 3, f), 3; int(g) != e {
		t.Errorf("fwrite 2 x 3: got %v, want %v", g, e)
	}
	if g := Xfwrite(tls, data, 0, 3, f); g != 0 {
		t.Errorf("fwrite 0 x 3: got %v, want 0", g)
	}
	if g := Xfwrite(tls, data, 3, 0, f); g != 0 {
		t.Errorf("fwrite 3 x 0: got %v, want 0", g)
	}
	if Xferror(tls, f) != 0 {
		t.Errorf("ferror set after good writes")
	}
	Xfclose(tls, f)
	if b, err := os.ReadFile(fn); err != nil || string(b) != "abcdef" {
		t.Fatalf("file content %q, %v, want \"abcdef\"", b, err)
	}

	if f = Xfopen(tls, path, r); f == 0 {
		t.Fatalf("fopen %q, \"r\" failed", fn)
	}

	defer Xfclose(tls, f)
	errnop := (*int32)(unsafe.Pointer(X__errno_location(tls)))
	*errnop = 0
	// Lua's files.lua writes to a stream opened "r" and wants an error.
	if g := Xfwrite(tls, data, 1, 4, f); g != 0 {
		t.Errorf("fwrite to a stream opened \"r\": got %v, want 0", g)
	}
	if Xferror(tls, f) == 0 {
		t.Errorf("fwrite to a stream opened \"r\": ferror not set")
	}
	switch goos {
	case "linux", "windows":
		// musl fails before write(2) and leaves errno alone; C does not
		// require it.
	default:
		// The BSD libcs and illumos set EBADF.
		if *errnop != errno.EBADF {
			t.Errorf("fwrite to a stream opened \"r\": errno %v, want EBADF (%v)", *errnop, errno.EBADF)
		}
	}
}
