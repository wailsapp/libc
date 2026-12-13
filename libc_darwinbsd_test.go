// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build darwin || freebsd || netbsd || openbsd

package libc // import "modernc.org/libc"

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
	"modernc.org/libc/errno"
	"modernc.org/libc/signal"
	"modernc.org/libc/sys/types"
	"modernc.org/libc/termios"
)

// TestSeekdir reads a directory larger than one buffer of the DIR, then goes
// back and forth with seekdir and rewinddir.
func TestSeekdir(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	dir := t.TempDir()
	const n = 300
	for i := range n {
		writeTemp(t, dir, fmt.Sprintf("%s-%03d", strings.Repeat("x", 40), i), "")
	}
	d := Xopendir(tls, cstr(t, tls, dir))
	if d == 0 {
		t.Fatalf("opendir: errno %v", *(*int32)(unsafe.Pointer(tls.errnop)))
	}

	defer Xclosedir(tls, d)

	readAll := func() (names []string, locs []long) {
		for {
			loc := Xtelldir(tls, d)
			de := Xreaddir(tls, d)
			if de == 0 {
				return names, locs
			}

			names = append(names, GoString(de+unsafe.Offsetof(unix.Dirent{}.Name)))
			locs = append(locs, loc)
		}
	}
	names, locs := readAll()
	if g, e := len(names), n+2; g != e {
		t.Fatalf("readdir returned %v entries, want %v", g, e)
	}

	for _, i := range []int{len(names) - 1, 0, n / 2, 3, n / 2, len(names) - 2, 1, n / 3} {
		Xseekdir(tls, d, locs[i])
		if g, e := Xtelldir(tls, d), locs[i]; g != e {
			t.Fatalf("seekdir to entry %v: telldir %v, want %v", i, g, e)
		}

		de := Xreaddir(tls, d)
		if de == 0 {
			t.Fatalf("seekdir to entry %v: readdir returned NULL", i)
		}

		if g, e := GoString(de+unsafe.Offsetof(unix.Dirent{}.Name)), names[i]; g != e {
			t.Fatalf("seekdir to entry %v: readdir returned %q, want %q", i, g, e)
		}
	}

	// Past the end.
	Xseekdir(tls, d, long(len(names)))
	if de := Xreaddir(tls, d); de != 0 {
		t.Fatalf("seekdir past the last entry: readdir returned %q", GoString(de+unsafe.Offsetof(unix.Dirent{}.Name)))
	}

	// rewinddir after the end, then everything again.
	Xrewinddir(tls, d)
	names2, locs2 := readAll()
	if !slices.Equal(names, names2) || !slices.Equal(locs, locs2) {
		t.Fatalf("after rewinddir: %v entries, want the %v before", len(names2), len(names))
	}
}

// TestAbortPorts checks that abort kills the process by a signal and writes
// nothing, as SQLite's writecrash.test needs: Tcl's exec reports "child
// killed: ..." only when the child's stderr stayed empty. The signal is
// SIGABRT, except on openbsd, where Xabort cannot reset SIGABRT and sends
// SIGKILL.
func TestAbortPorts(t *testing.T) {
	if os.Getenv("LIBC_TEST_ABORT") != "" {
		unix.Setrlimit(unix.RLIMIT_CORE, &unix.Rlimit{}) // No core file.
		Xabort(NewTLS())
		return
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestAbortPorts$")
	cmd.Env = append(os.Environ(), "LIBC_TEST_ABORT=1")
	out, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil {
		t.Fatal(err)
	}

	want := syscall.SIGABRT
	if runtime.GOOS == "openbsd" {
		want = syscall.SIGKILL
	}
	if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); !ok || !ws.Signaled() || ws.Signal() != want {
		t.Fatalf("%v, want killed by %v\n%s", cmd.ProcessState, want, out)
	}

	if len(out) != 0 {
		t.Fatalf("the child wrote %q, want nothing", out)
	}
}

// TestSigactionPorts installs C handlers for SIGWINCH, whose default action is
// to ignore it, and raises it.
func TestSigactionPorts(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	const (
		flagsOff = unsafe.Offsetof(signal.Sigaction{}.Fsa_flags)
		maskOff  = unsafe.Offsetof(signal.Sigaction{}.Fsa_mask)
	)
	sz := types.Size_t(unsafe.Sizeof(signal.Sigaction{}))
	act := Xcalloc(tls, 1, sz)
	old := Xcalloc(tls, 1, sz)
	defer Xfree(tls, act)
	defer Xfree(tls, old)

	// The handler is the first member of struct sigaction, under different
	// names.
	handlerOf := func(p uintptr) *uintptr { return (*uintptr)(unsafe.Pointer(p)) }
	flagsOf := func(p uintptr) *int32 { return (*int32)(unsafe.Pointer(p + flagsOff)) }
	maskOf := func(p uintptr) *byte { return (*byte)(unsafe.Pointer(p + maskOff)) }
	errnoOf := func() int32 { return *(*int32)(unsafe.Pointer(tls.errnop)) }

	signum := int32(unix.SIGWINCH)
	defer Xsignal(tls, signum, signal.SIG_DFL)

	got := make(chan int32, 10)
	gotInfo := make(chan [2]int32, 10)
	h1 := cFunc(func(tls *TLS, sig int32) { got <- sig })
	h2 := cFunc(func(tls *TLS, sig int32, info, ctx uintptr) {
		signo := int32(-1)
		if info != 0 {
			signo = *(*int32)(unsafe.Pointer(info))
		}
		gotInfo <- [2]int32{sig, signo}
	})
	raise := func() {
		if err := unix.Kill(os.Getpid(), unix.SIGWINCH); err != nil {
			t.Fatal(err)
		}
	}

	*handlerOf(act) = h1
	*flagsOf(act) = 0
	*maskOf(act) = 0x5a
	if r := Xsigaction(tls, signum, act, 0); r != 0 {
		t.Fatalf("sigaction: %v, errno %v", r, errnoOf())
	}

	raise()
	select {
	case sig := <-got:
		if sig != signum {
			t.Fatalf("handler got signal %v, want %v", sig, signum)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the handler did not run")
	}

	if r := Xsigaction(tls, signum, 0, old); r != 0 {
		t.Fatalf("sigaction query: %v, errno %v", r, errnoOf())
	}

	if g, f, m := *handlerOf(old), *flagsOf(old), *maskOf(old); g != h1 || f != 0 || m != 0x5a {
		t.Fatalf("oldact: handler %#x flags %#x mask %#x, want %#x 0 0x5a", g, f, m, h1)
	}

	// A siginfo handler, reset to SIG_DFL when it runs.
	*handlerOf(act) = h2
	*flagsOf(act) = signal.SA_SIGINFO | signal.SA_RESETHAND
	*maskOf(act) = 0
	if r := Xsigaction(tls, signum, act, old); r != 0 {
		t.Fatalf("sigaction SA_SIGINFO: %v, errno %v", r, errnoOf())
	}

	if g := *handlerOf(old); g != h1 {
		t.Fatalf("oldact: handler %#x, want %#x", g, h1)
	}

	raise()
	select {
	case v := <-gotInfo:
		if v != [2]int32{signum, signum} {
			t.Fatalf("siginfo handler got signal %v, si_signo %v, want %v", v[0], v[1], signum)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the siginfo handler did not run")
	}

	if r := Xsigaction(tls, signum, 0, old); r != 0 {
		t.Fatalf("sigaction query: %v, errno %v", r, errnoOf())
	}

	if g, f := *handlerOf(old), *flagsOf(old); g != signal.SIG_DFL || f != 0 {
		t.Fatalf("after SA_RESETHAND: handler %#x flags %#x, want SIG_DFL 0", g, f)
	}

	raise()
	select {
	case v := <-gotInfo:
		t.Fatalf("the reset handler ran: %v", v)
	case sig := <-got:
		t.Fatalf("the first handler ran: %v", sig)
	case <-time.After(200 * time.Millisecond):
	}

	// act and oldact may be the same.
	*handlerOf(act) = h1
	*flagsOf(act) = 0
	if r := Xsigaction(tls, signum, act, act); r != 0 {
		t.Fatalf("sigaction act == oldact: %v, errno %v", r, errnoOf())
	}

	if g := *handlerOf(act); g != signal.SIG_DFL {
		t.Fatalf("act == oldact: old handler %#x, want SIG_DFL", g)
	}

	if r := Xsigaction(tls, signum, 0, old); r != 0 || *handlerOf(old) != h1 {
		t.Fatalf("act == oldact: handler %#x, want %#x", *handlerOf(old), h1)
	}

	for _, v := range []struct {
		sig int32
		act uintptr
	}{
		{0, 0},
		{-1, act},
		{int32(unix.SIGKILL), act},
		{int32(unix.SIGSTOP), act},
		{signal.NSIG, act},
	} {
		if r, e := Xsigaction(tls, v.sig, v.act, 0), errnoOf(); r != -1 || e != errno.EINVAL {
			t.Fatalf("sigaction(%v, %#x): %v, errno %v, want -1 EINVAL", v.sig, v.act, r, e)
		}
	}
	if r := Xsigaction(tls, int32(unix.SIGKILL), 0, old); r != 0 {
		t.Fatalf("sigaction query SIGKILL: %v, errno %v", r, errnoOf())
	}
}

// TestTcattrPorts checks tcgetattr and tcsetattr on a file, which is not a
// terminal, and on a pseudo terminal.
func TestTcattrPorts(t *testing.T) {
	if g, w := unsafe.Sizeof(termios.Termios{}), unsafe.Sizeof(unix.Termios{}); g != w {
		t.Fatalf("struct termios: %v bytes, x/sys/unix has %v", g, w)
	}

	tls := NewTLS()
	defer tls.Close()

	errnoOf := func() int32 { return *(*int32)(unsafe.Pointer(tls.errnop)) }
	p := Xcalloc(tls, 1, types.Size_t(unsafe.Sizeof(unix.Termios{})))
	defer Xfree(tls, p)
	tio := (*unix.Termios)(unsafe.Pointer(p))

	fd, err := unix.Open(writeTemp(t, t.TempDir(), "f", "x"), unix.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}

	defer unix.Close(fd)
	if r, e := Xtcgetattr(tls, int32(fd), p), errnoOf(); r != -1 || e != errno.ENOTTY {
		t.Fatalf("tcgetattr of a file: %v, errno %v, want -1 ENOTTY", r, e)
	}

	if r, e := Xtcsetattr(tls, int32(fd), 99, p), errnoOf(); r != -1 || e != errno.EINVAL {
		t.Fatalf("tcsetattr 99: %v, errno %v, want -1 EINVAL", r, e)
	}

	m, end := testPty(t, tls)
	// darwin rejects TIOCGETA on the master: tcgetattr must report what the
	// ioctl does.
	want, werr := unix.IoctlGetTermios(m, unix.TIOCGETA)
	r, e := Xtcgetattr(tls, int32(m), p), errnoOf()
	switch {
	case werr != nil:
		if r != -1 || e != int32(werr.(unix.Errno)) {
			t.Fatalf("tcgetattr of the master: %v, errno %v, want -1 and %v", r, e, werr)
		}
	case r != 0:
		t.Fatalf("tcgetattr of the master: %v, errno %v", r, e)
	case *tio != *want:
		t.Fatalf("tcgetattr: %+v, want %+v", *tio, *want)
	}

	// Set the attributes where the system allows it, see testPty.
	switch fd = end; {
	case fd != m:
		if r := Xtcgetattr(tls, int32(fd), p); r != 0 {
			t.Fatalf("tcgetattr of the slave: %v, errno %v", r, errnoOf())
		}
	case werr != nil:
		t.Fatalf("tcgetattr of the master: %v", werr)
	}

	orig := *tio
	for _, act := range []int32{termios.TCSANOW, termios.TCSADRAIN, termios.TCSAFLUSH} {
		*tio = orig
		tio.Lflag ^= unix.ECHO
		if r := Xtcsetattr(tls, int32(fd), act, p); r != 0 {
			t.Fatalf("tcsetattr %v: %v, errno %v", act, r, errnoOf())
		}

		got, err := unix.IoctlGetTermios(fd, unix.TIOCGETA)
		if err != nil {
			t.Fatal(err)
		}

		if got.Lflag != orig.Lflag^unix.ECHO {
			t.Fatalf("tcsetattr %v: c_lflag %#x, want %#x", act, got.Lflag, orig.Lflag^unix.ECHO)
		}

		*tio = orig
		if r := Xtcsetattr(tls, int32(fd), termios.TCSANOW, p); r != 0 {
			t.Fatalf("tcsetattr restore: %v, errno %v", r, errnoOf())
		}
	}

	// TCSASOFT keeps c_cflag.
	*tio = orig
	tio.Cflag ^= unix.CLOCAL
	tio.Lflag ^= unix.ECHO
	if r := Xtcsetattr(tls, int32(fd), termios.TCSANOW|termios.TCSASOFT, p); r != 0 {
		t.Fatalf("tcsetattr TCSASOFT: %v, errno %v", r, errnoOf())
	}

	got, err := unix.IoctlGetTermios(fd, unix.TIOCGETA)
	if err != nil {
		t.Fatal(err)
	}

	if got.Cflag != orig.Cflag || got.Lflag != orig.Lflag^unix.ECHO {
		t.Fatalf("tcsetattr TCSASOFT: c_cflag %#x c_lflag %#x, want %#x %#x", got.Cflag, got.Lflag, orig.Cflag, orig.Lflag^unix.ECHO)
	}
}
