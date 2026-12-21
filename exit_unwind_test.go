// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build (linux && (amd64 || arm64 || loong64 || ppc64le || s390x || riscv64 || 386 || arm)) || darwin || freebsd || illumos || netbsd || openbsd

package libc // import "modernc.org/libc"

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// unwound calls f and returns the ExitError it panicked with, or nil if it
// returned.
func unwound(f func()) (r *ExitError) {
	defer func() {
		switch x := recover().(type) {
		case nil:
		case ExitError:
			r = &x
		default:
			panic(x)
		}
	}()

	f()
	return nil
}

// exitUnwindTLS returns a TLS with SetExitUnwind on, closed at the end of the
// test.
func exitUnwindTLS(t *testing.T) *TLS {
	tls := NewTLS()
	t.Cleanup(tls.Close)
	tls.SetExitUnwind(true)
	return tls
}

// processExitHandlers returns the number of atexit handlers registered with the
// process.
func processExitHandlers() int {
	atExitHandlersMu.Lock()

	defer atExitHandlersMu.Unlock()

	return len(atExitHandlers)
}

// exitHooks reports whether the translated _Exit, quick_exit and at_quick_exit
// of this target call the SetExitUnwind hooks added by the overlays in
// internal/overlay/musl/src/exit. A linux target gets them when its
// ccgo_linux_*.go is regenerated. The hand-written ports always have them. Until then those functions work as without SetExitUnwind, so
// _Exit and quick_exit would end the test. The probe registers a handler that
// does nothing, with the process if the hooks are missing.
var exitHooks = sync.OnceValue(func() bool {
	tls := NewTLS()

	defer tls.Close()

	tls.SetExitUnwind(true)
	Xat_quick_exit(tls, cFunc(func(*TLS) {}))
	return len(tls.atQuickExit) == 1
})

// skipWithoutExitHooks skips t if exitHooks reports false.
func skipWithoutExitHooks(t *testing.T) {
	t.Helper()
	if !exitHooks() {
		t.Skipf("the translated _Exit, quick_exit and at_quick_exit of linux/%s do not call the SetExitUnwind hooks yet, see internal/overlay/musl/src/exit", runtime.GOARCH)
	}
}

func expectExit(t *testing.T, g *ExitError, e ExitError) {
	t.Helper()
	if g == nil || *g != e {
		t.Fatalf("got %v, expected %v", g, e)
	}
}

// TestExitUnwind checks exit under SetExitUnwind: the handlers registered with
// the TLS run newest first, including one a handler registers, a handler that
// calls exit goes on with the rest, the streams are flushed and stay usable,
// and the process handlers do not run.
func TestExitUnwind(t *testing.T) {
	tls := exitUnwindTLS(t)
	var fds [2]int
	if err := unix.Pipe(fds[:]); err != nil {
		t.Fatal(err)
	}

	for _, fd := range fds {
		unix.CloseOnExec(fd)
		if err := unix.SetNonblock(fd, true); err != nil {
			t.Fatal(err)
		}
	}

	defer unix.Close(fds[0])

	f := Xfdopen(tls, int32(fds[1]), mustCString("w"))
	if f == 0 {
		unix.Close(fds[1])
		t.Fatal("fdopen failed")
	}

	defer Xfclose(tls, f)

	read := func() string {
		b := make([]byte, 100)
		n, err := unix.Read(fds[0], b)
		if err != nil {
			t.Fatal(err)
		}

		return string(b[:n])
	}
	var got []string
	nested := cFunc(func(tls *TLS) { got = append(got, "nested") })
	n := processExitHandlers()
	for _, v := range []struct {
		name string
		f    func(*TLS)
	}{
		{"first", func(tls *TLS) {
			got = append(got, "first")
			Xatexit(tls, nested)
		}},
		{"second", func(tls *TLS) {
			got = append(got, "second")
			Xexit(tls, 7)
		}},
		{"third", func(tls *TLS) { got = append(got, "third") }},
	} {
		if rc := Xatexit(tls, cFunc(v.f)); rc != 0 {
			t.Fatalf("atexit: %d", rc)
		}
	}
	if g := processExitHandlers(); g != n {
		t.Fatalf("%d process handlers, expected %d", g, n)
	}

	Xfputs(tls, mustCString("hello"), f)
	expectExit(t, unwound(func() { Xexit(tls, 3) }), ExitError{Status: 7})
	if e := []string{"third", "second", "first", "nested"}; !slices.Equal(got, e) {
		t.Errorf("handlers ran %v, expected %v", got, e)
	}

	if g, e := read(), "hello"; g != e {
		t.Errorf("read %q after exit, expected %q", g, e)
	}

	// No handlers are left and the stream still works.
	got = nil
	Xfputs(tls, mustCString("again"), f)
	expectExit(t, unwound(func() { Xexit(tls, 0) }), ExitError{})
	if len(got) != 0 {
		t.Errorf("handlers ran again: %v", got)
	}

	if g, e := read(), "again"; g != e {
		t.Errorf("read %q after the second exit, expected %q", g, e)
	}
}

// TestExitUnwindAbort checks that abort under SetExitUnwind panics instead of
// raising SIGABRT and runs no handlers.
func TestExitUnwindAbort(t *testing.T) {
	tls := exitUnwindTLS(t)
	Xatexit(tls, cFunc(func(tls *TLS) { t.Error("atexit handler ran") }))
	expectExit(t, unwound(func() { Xabort(tls) }), ExitError{Status: 134, Abort: true})
}

// TestExitUnwindQuick checks _Exit, _exit and quick_exit under SetExitUnwind.
func TestExitUnwindQuick(t *testing.T) {
	skipWithoutExitHooks(t)
	tls := exitUnwindTLS(t)
	var got []string
	Xatexit(tls, cFunc(func(tls *TLS) { t.Error("atexit handler ran") }))
	for _, v := range []string{"first", "second"} {
		if rc := Xat_quick_exit(tls, cFunc(func(tls *TLS) { got = append(got, v) })); rc != 0 {
			t.Fatalf("at_quick_exit: %d", rc)
		}
	}
	expectExit(t, unwound(func() { X_Exit(tls, 5) }), ExitError{Status: 5})
	expectExit(t, unwound(func() { X_exit(tls, 6) }), ExitError{Status: 6})
	if len(got) != 0 {
		t.Fatalf("at_quick_exit handlers ran: %v", got)
	}

	expectExit(t, unwound(func() { Xquick_exit(tls, 9) }), ExitError{Status: 9})
	if e := []string{"second", "first"}; !slices.Equal(got, e) {
		t.Errorf("handlers ran %v, expected %v", got, e)
	}
}

// TestExitUnwindConcurrent checks that programs on two TLSs run only their own
// handlers.
func TestExitUnwindConcurrent(t *testing.T) {
	skipWithoutExitHooks(t)
	const n = 100
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()

			tls := NewTLS()

			defer tls.Close()

			tls.SetExitUnwind(true)
			var got, e []int
			for j := 0; j < n; j++ {
				Xatexit(tls, cFunc(func(tls *TLS) { got = append(got, i) }))
				Xat_quick_exit(tls, cFunc(func(tls *TLS) { got = append(got, -i) }))
				e = append(e, i)
			}
			if g := unwound(func() { Xexit(tls, int32(i)) }); g == nil || *g != (ExitError{Status: int32(i)}) {
				errs[i] = fmt.Errorf("exit: got %v", g)
				return
			}

			if !slices.Equal(got, e) {
				errs[i] = fmt.Errorf("atexit handlers ran %v, expected %v", got, e)
				return
			}

			// A nonzero status, so that a quick_exit that really exits fails
			// the test instead of ending it with status 0.
			got = nil
			if g := unwound(func() { Xquick_exit(tls, int32(100+i)) }); g == nil || *g != (ExitError{Status: int32(100 + i)}) {
				errs[i] = fmt.Errorf("quick_exit: got %v", g)
				return
			}

			for j := range e {
				e[j] = -i
			}
			if !slices.Equal(got, e) {
				errs[i] = fmt.Errorf("at_quick_exit handlers ran %v, expected %v", got, e)
			}
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("TLS %d: %v", i, err)
		}
	}
}

// TestExitUnwindQsort checks that an exit in a qsort comparator reaches the
// caller.
func TestExitUnwindQsort(t *testing.T) {
	tls := exitUnwindTLS(t)
	a := []int32{3, 1, 2}
	cmp := cFunc(func(tls *TLS, a, b uintptr) int32 {
		Xexit(tls, 11)
		return 0
	})
	expectExit(t, unwound(func() {
		Xqsort(tls, uintptr(unsafe.Pointer(&a[0])), Tsize_t(len(a)), 4, cmp)
	}), ExitError{Status: 11})
}

// TestExitUnwindOff checks that atexit without SetExitUnwind registers with the
// process.
func TestExitUnwindOff(t *testing.T) {
	tls := NewTLS()

	defer tls.Close()

	n := processExitHandlers()
	Xatexit(tls, cFunc(func(tls *TLS) {}))
	atExitHandlersMu.Lock()
	g := len(atExitHandlers)
	atExitHandlers = atExitHandlers[:n]
	atExitHandlersMu.Unlock()
	if g != n+1 {
		t.Fatalf("%d process handlers, expected %d", g, n+1)
	}

	if len(tls.atExit) != 0 {
		t.Fatalf("%d TLS handlers, expected 0", len(tls.atExit))
	}
}

// TestExitUnwindPromote checks that PromoteExitHandlers moves the handlers to
// the process as if they were registered at the time of the call. The
// handlers run at the end of a child, whose output shows their order.
func TestExitUnwindPromote(t *testing.T) {
	if s := os.Getenv("LIBC_TEST_PROMOTE"); s != "" {
		exitUnwindPromoteChild(s)
		panic("unreachable")
	}

	q := []string{"error: PromoteExitHandlers: 1 at_quick_exit handlers dropped, the process has room for 32"}
	for i := 31; i >= 1; i-- {
		q = append(q, fmt.Sprintf("q%d", i))
	}
	q = append(q, "q0", "")
	for _, v := range []struct{ mode, out string }{
		{"exit", "later\npromoted b\npromoted a\nfirst\ngo\n"},
		{"quick", strings.Join(q, "\n")},
	} {
		if v.mode == "quick" && !exitHooks() {
			t.Logf("quick: skipped, the translated at_quick_exit of linux/%s does not call the SetExitUnwind hook yet", runtime.GOARCH)
			continue
		}

		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestExitUnwindPromote$")
		cmd.Env = append(os.Environ(), "LIBC_TEST_PROMOTE="+v.mode)
		out, err := cmd.Output()
		cancel()
		var ee *exec.ExitError
		if !errors.As(err, &ee) || ee.ExitCode() != 42 {
			t.Errorf("%s: %v, expected exit status 42", v.mode, err)
		}
		if g, e := string(out), v.out; g != e {
			t.Errorf("%s: output %q, expected %q", v.mode, g, e)
		}
	}
}

// exitUnwindPromoteChild registers handlers with the process, promotes others
// from a TLS under SetExitUnwind and exits. The handlers write to fd 1 directly,
// since quick_exit does not flush stdio.
func exitUnwindPromoteChild(mode string) {
	tls := NewTLS()
	write := func(s string) { unix.Write(1, []byte(s+"\n")) }
	say := func(s string) uintptr { return cFunc(func(*TLS) { write(s) }) }
	promote := func(tls *TLS) {
		if err := tls.PromoteExitHandlers(); err != nil {
			write("error: " + err.Error())
		}
	}
	ctor := NewTLS()
	ctor.SetExitUnwind(true)
	switch mode {
	case "exit":
		Xatexit(tls, say("first"))
		Xatexit(ctor, say("promoted a"))
		Xatexit(ctor, say("promoted b"))
		promote(ctor)
		promote(ctor) // nothing left
		ctor.Close()
		Xatexit(tls, say("later"))
		AtExit(func() { write("go") })
		Xexit(tls, 42)
	case "quick":
		Xat_quick_exit(tls, say("q0"))
		for i := 1; i <= 32; i++ { // the last one does not fit
			Xat_quick_exit(ctor, say(fmt.Sprintf("q%d", i)))
		}
		promote(ctor)
		ctor.Close()
		Xquick_exit(tls, 42)
	}
	os.Exit(1)
}
