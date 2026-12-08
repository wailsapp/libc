// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package libc // import "modernc.org/libc"

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unsafe"
)

type getoptTestOption struct {
	name   string
	hasArg int32
	flag   bool
	val    int32
}

type getoptTestCase struct {
	optstring string
	args      []string
	long      []getoptTestOption
	useLong   bool
	longOnly  bool
}

// getoptTestImpl is one implementation of getopt, getopt_long and
// getopt_long_only with its variables.
type getoptTestImpl struct {
	optarg         *uintptr
	optind         *int32
	opterr         *int32
	optopt         *int32
	getopt         func(t *TLS, argc int32, argv, optstring uintptr) int32
	getoptLong     func(t *TLS, argc int32, argv, optstring, longopts, idx uintptr) int32
	getoptLongOnly func(t *TLS, argc int32, argv, optstring, longopts, idx uintptr) int32
}

// getoptTestCore returns an implementation using the port in getopt.go with
// its own variables. msg is its error reporter.
func getoptTestCore(msg func(t *TLS, a uintptr, b string, c uintptr, l int)) getoptTestImpl {
	var optarg uintptr
	var optind, opterr, optopt, optreset, optpos int32 = 1, 1, 0, 0, 0
	v := &getoptVars{&optarg, &optind, &opterr, &optopt, &optreset, &optpos, msg}
	return getoptTestImpl{
		optarg: &optarg,
		optind: &optind,
		opterr: &opterr,
		optopt: &optopt,
		getopt: v.getopt,
		getoptLong: func(t *TLS, argc int32, argv, optstring, longopts, idx uintptr) int32 {
			return v.getoptLong(t, argc, argv, optstring, longopts, idx, false)
		},
		getoptLongOnly: func(t *TLS, argc int32, argv, optstring, longopts, idx uintptr) int32 {
			return v.getoptLong(t, argc, argv, optstring, longopts, idx, true)
		},
	}
}

var getoptTestLong = []getoptTestOption{
	{"help", 0, false, 'h'},
	{"file", 1, false, 'f'},
	{"opt", 2, false, 'o'},
	{"flag", 0, true, 7},
	{"verbose", 0, false, 'v'},
	{"version", 0, false, 'V'},
	{"x", 1, false, 'X'},
}

// getoptTestTinyemu is the shape of TinyEMU's temu.c command line.
var getoptTestTinyemu = []getoptTestOption{
	{"help", 0, false, 'h'},
	{"ctrlc", 0, false, 0},
	{"rw", 0, false, 0},
	{"ro", 0, false, 0},
	{"append", 1, false, 0},
	{"no-accel", 0, false, 0},
	{"build-preload", 1, false, 0},
}

var getoptTestCases = []getoptTestCase{
	{optstring: "ab:c::", args: []string{"-a", "-b", "x", "-cfoo", "-c", "rest"}},
	{optstring: "ab:c::", args: []string{"-abfoo", "-ac", "-ca"}},
	{optstring: "ab:c::", args: []string{"-b"}},
	{optstring: "ab:c::", args: []string{"-a", "-b"}},
	{optstring: "ab:c::", args: []string{"-z", "-a"}},
	{optstring: "ab:c::", args: []string{"--", "-a"}},
	{optstring: "ab:c::", args: []string{"-", "-a"}},
	{optstring: "ab:c::", args: []string{"nonopt", "-a"}},
	{optstring: "ab:c::", args: []string{"-a", "--x"}},
	{optstring: ":ab:", args: []string{"-a", "-b"}},
	{optstring: ":ab:", args: []string{"-q"}},
	{optstring: "-ab", args: []string{"x", "-a", "y", "-b"}},
	{optstring: "+ab", args: []string{"-a", "x", "-b"}},
	{optstring: "a:", args: []string{"-:", "-a:"}},
	{optstring: "", args: []string{"-a"}},
	{optstring: "ab", args: []string{}},

	{optstring: "hf:o::v", useLong: true, args: []string{"--help", "--file=x", "--file", "y", "--opt", "--opt=z", "--flag", "--verb", "--x", "1"}},
	{optstring: "hf:o::v", useLong: true, args: []string{"--ver", "--nope", "--help=x", "--file"}},
	{optstring: ":hf:", useLong: true, args: []string{"--file", "--help=x", "--nope"}},
	{optstring: "hf:", useLong: true, args: []string{"a", "-h", "b", "--file", "x", "c", "-fy", "--", "d", "-h"}},
	{optstring: "+hf:", useLong: true, args: []string{"-h", "a", "-h"}},
	{optstring: "-hf:", useLong: true, args: []string{"a", "-h", "b"}},
	{optstring: "hv", useLong: true, args: []string{"a", "-hv", "b", "-v"}},
	{optstring: "hv", useLong: true, args: []string{"-help", "--", "-h"}},
	{optstring: "hv", useLong: true, args: []string{"--", "--help"}},
	{optstring: "hv", useLong: true, args: []string{"--help", "a", "b"}},

	{optstring: "hf:v", longOnly: true, args: []string{"-help", "-file", "x", "-f", "y", "-v", "-ver", "-h", "-x=2", "--x", "3"}},
	{optstring: "hf:v", longOnly: true, args: []string{"-hv", "-fx", "-flag", "-verbose", "-nope", "--nope", "-opt=1"}},
	{optstring: "h", longOnly: true, args: []string{"-ctrlc", "-rw", "-append", "console=hvc0", "-build-preload", "f", "cfg", "-no-accel", "-r"}, long: getoptTestTinyemu},
	{optstring: "h", longOnly: true, args: []string{"-r", "-ro", "--ro", "-a", "x"}, long: getoptTestTinyemu},
}

// getoptTrace runs c with impl and returns what each call reported and the
// final argv.
func getoptTrace(tls *TLS, impl getoptTestImpl, c getoptTestCase) (r []string) {
	args := append([]string{"prog"}, c.args...)
	argv := make([]uintptr, len(args)+1)
	for i, s := range args {
		argv[i], _ = CString(s)
	}
	optstring, _ := CString(c.optstring)
	defer func() {
		for _, p := range argv {
			Xfree(tls, p)
		}
		Xfree(tls, optstring)
	}()

	long := c.long
	if long == nil {
		long = getoptTestLong
	}
	opts := make([]getoptOption, len(long)+1)
	flags := make([]int32, len(long))
	for i, o := range long {
		opts[i] = getoptOption{hasArg: o.hasArg, val: o.val}
		opts[i].name, _ = CString(o.name)
		if o.flag {
			opts[i].flag = uintptr(unsafe.Pointer(&flags[i]))
		}
	}
	defer func() {
		for _, o := range opts {
			Xfree(tls, o.name)
		}
	}()

	pidx := Xmalloc(tls, 4)
	defer Xfree(tls, pidx)
	idx := (*int32)(unsafe.Pointer(pidx))
	pargv := uintptr(unsafe.Pointer(&argv[0]))
	argc := int32(len(args))
	*impl.optind = 0
	*impl.opterr = 0
	*impl.optopt = 0
	*impl.optarg = 0
	for n := 0; n < 100; n++ {
		*idx = -1
		for i := range flags {
			flags[i] = -1
		}
		var ret int32
		switch {
		case c.longOnly:
			ret = impl.getoptLongOnly(tls, argc, pargv, optstring, uintptr(unsafe.Pointer(&opts[0])), pidx)
		case c.useLong:
			ret = impl.getoptLong(tls, argc, pargv, optstring, uintptr(unsafe.Pointer(&opts[0])), pidx)
		default:
			ret = impl.getopt(tls, argc, pargv, optstring)
		}
		s := fmt.Sprintf("ret=%d optind=%d optopt=%d", ret, *impl.optind, *impl.optopt)
		if ret != -1 {
			arg := "<nil>"
			if p := *impl.optarg; p != 0 {
				arg = fmt.Sprintf("%q", GoString(p))
			}
			s += fmt.Sprintf(" optarg=%s idx=%d flags=%v", arg, *idx, flags)
		}
		r = append(r, s)
		if ret == -1 {
			break
		}
	}
	var a []string
	for _, p := range argv[:len(args)] {
		a = append(a, GoString(p))
	}
	r = append(r, "argv="+strings.Join(a, " "))
	runtime.KeepAlive(argv)
	runtime.KeepAlive(opts)
	runtime.KeepAlive(flags)
	return r
}

// testGetoptSame checks that two implementations agree on every case.
func testGetoptSame(t *testing.T, a, b getoptTestImpl) {
	tls := NewTLS()
	defer tls.Close()

	for i, c := range getoptTestCases {
		g, e := getoptTrace(tls, a, c), getoptTrace(tls, b, c)
		if !slices.Equal(g, e) {
			t.Errorf("case %d %+v:\ngot  %s\nwant %s", i, c, strings.Join(g, "\n     "), strings.Join(e, "\n     "))
		}
	}
}

// TestGetoptMessages checks the error messages of the port in getopt.go,
// which musl writes to stderr.
func TestGetoptMessages(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	var msgs []string
	impl := getoptTestCore(func(t *TLS, a uintptr, b string, c uintptr, l int) {
		msgs = append(msgs, GoString(a)+b+string(unsafe.Slice((*byte)(unsafe.Pointer(c)), l)))
	})
	for _, v := range []struct {
		c    getoptTestCase
		want []string
	}{
		{getoptTestCase{optstring: "ab:", args: []string{"-z", "-b"}}, []string{"prog: unrecognized option: z", "prog: option requires an argument: b"}},
		{getoptTestCase{optstring: ":ab:", args: []string{"-z", "-b"}}, nil},
		{getoptTestCase{optstring: "hf:", useLong: true, args: []string{"--ver", "--nope", "--help=x", "--file"}}, []string{"prog: option is ambiguous: ver", "prog: unrecognized option: nope", "prog: option does not take an argument: help", "prog: option requires an argument: file"}},
		{getoptTestCase{optstring: "h", longOnly: true, args: []string{"-r", "-nope"}, long: getoptTestTinyemu}, []string{"prog: unrecognized option: r", "prog: unrecognized option: n", "prog: unrecognized option: o", "prog: unrecognized option: p", "prog: unrecognized option: e"}},
	} {
		msgs = nil
		args := append([]string{"prog"}, v.c.args...)
		argv := make([]uintptr, len(args)+1)
		for i, s := range args {
			argv[i], _ = CString(s)
		}
		optstring, _ := CString(v.c.optstring)
		long := v.c.long
		if long == nil {
			long = getoptTestLong
		}
		opts := make([]getoptOption, len(long)+1)
		for i, o := range long {
			opts[i] = getoptOption{hasArg: o.hasArg, val: o.val}
			opts[i].name, _ = CString(o.name)
		}
		*impl.optind = 0
		*impl.opterr = 1
		for {
			var ret int32
			switch {
			case v.c.longOnly:
				ret = impl.getoptLongOnly(tls, int32(len(args)), uintptr(unsafe.Pointer(&argv[0])), optstring, uintptr(unsafe.Pointer(&opts[0])), 0)
			case v.c.useLong:
				ret = impl.getoptLong(tls, int32(len(args)), uintptr(unsafe.Pointer(&argv[0])), optstring, uintptr(unsafe.Pointer(&opts[0])), 0)
			default:
				ret = impl.getopt(tls, int32(len(args)), uintptr(unsafe.Pointer(&argv[0])), optstring)
			}
			if ret == -1 {
				break
			}
		}
		if !slices.Equal(msgs, v.want) {
			t.Errorf("%+v: got %q, want %q", v.c, msgs, v.want)
		}
		for _, p := range argv {
			Xfree(tls, p)
		}
		for _, o := range opts {
			Xfree(tls, o.name)
		}
		Xfree(tls, optstring)
		runtime.KeepAlive(argv)
		runtime.KeepAlive(opts)
	}
}

// inetAtonTests are verified against musl's inet_aton on linux, see
// TestInetAtonMusl. Where the size of unsigned long matters, they follow musl
// with a 64-bit long: a part that overflows it is rejected.
var inetAtonTests = []struct {
	s  string
	ok bool
	a  [4]byte
}{
	{"1.2.3.4", true, [4]byte{1, 2, 3, 4}},
	{"0.0.0.0", true, [4]byte{}},
	{"255.255.255.255", true, [4]byte{255, 255, 255, 255}},
	{"256.1.1.1", false, [4]byte{}},
	{"1.2.3.256", false, [4]byte{}},
	{"127.1", true, [4]byte{127, 0, 0, 1}},
	{"10.1.258", true, [4]byte{10, 1, 1, 2}},
	{"16909060", true, [4]byte{1, 2, 3, 4}},
	{"4294967295", true, [4]byte{255, 255, 255, 255}},
	{"4294967296", false, [4]byte{}},
	{"0x7f.1", true, [4]byte{127, 0, 0, 1}},
	{"0X7F.0.0.01", true, [4]byte{127, 0, 0, 1}},
	{"010.0.0.1", true, [4]byte{8, 0, 0, 1}},
	{"08.0.0.1", false, [4]byte{}},
	{"0x", false, [4]byte{}},
	{"0xg", false, [4]byte{}},
	{"1.2.3.4.5", false, [4]byte{}},
	{"1.2.3.", false, [4]byte{}},
	{"1..2", false, [4]byte{}},
	{"", false, [4]byte{}},
	{".1", false, [4]byte{}},
	{" 1.2.3.4", false, [4]byte{}},
	{"+1.2.3.4", false, [4]byte{}},
	{"1.2.3.4 ", false, [4]byte{}},
	{"1.2.3.4x", false, [4]byte{}},
	{"a.b.c.d", false, [4]byte{}},
	{"1.16777215", true, [4]byte{1, 255, 255, 255}},
	{"1.16777216", false, [4]byte{}},
	{"1.2.65535", true, [4]byte{1, 2, 255, 255}},
	{"1.2.65536", false, [4]byte{}},
	{"99999999999999999999", false, [4]byte{}},
}

func TestInetAton(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	for _, v := range inetAtonTests {
		p, err := CString(v.s)
		if err != nil {
			t.Fatal(err)
		}

		a, ok := inetAton(p)
		Xfree(tls, p)
		if ok != v.ok || ok && a != v.a {
			t.Errorf("%q: got %v %v, want %v %v", v.s, a, ok, v.a, v.ok)
		}
	}
}
