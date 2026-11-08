// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package libc // import "modernc.org/libc"

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"
	"unsafe"

	"modernc.org/libc/internal/abi0test"
)

// The tests pass the Y functions the ABI0 entry addresses of the functions in
// internal/abi0test, as C compiled at run time would pass its function
// pointers, and check that libc calls them later.

// TestABI0Exit checks the atexit and at_quick_exit handlers. They call
// exit_group(42), so they run in a child, whose exit status tells whether
// the handler ran.
func TestABI0Exit(t *testing.T) {
	if s := os.Getenv("LIBC_TEST_ABI0_EXIT"); s != "" {
		tls := NewTLS()
		switch s {
		case "atexit":
			Yatexit(tls, abi0test.Exit42)
			Xexit(tls, 3)
		case "at_quick_exit":
			Yat_quick_exit(tls, abi0test.Exit42)
			Xquick_exit(tls, 3)
		}
		panic("unreachable")
	}

	for _, v := range []string{"atexit", "at_quick_exit"} {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestABI0Exit$")
		cmd.Env = append(os.Environ(), "LIBC_TEST_ABI0_EXIT="+v)
		out, err := cmd.CombinedOutput()
		cancel()
		var ee *exec.ExitError
		if !errors.As(err, &ee) || ee.ExitCode() != 42 {
			t.Errorf("%s: %v, expected exit status 42\n%s", v, err, out)
		}
	}
}

func TestABI0Signal(t *testing.T) {
	tls := NewTLS()

	defer tls.Close()

	abi0test.Got = 0
	if g := Ysignal(tls, SIGUSR1, abi0test.StoreI); g != SIG_DFL {
		t.Fatalf("old handler %#x, expected SIG_DFL", g)
	}

	defer Xsignal(tls, SIGUSR1, SIG_DFL)

	Xraise(tls, SIGUSR1)
	if g, e := abi0test.Got, int64(SIGUSR1); g != e {
		t.Errorf("handler got %d, expected %d", g, e)
	}

	h := tls.sigHandlers[SIGUSR1]
	if g := Ysignal(tls, SIGUSR1, abi0test.StoreI); g != abi0test.StoreI {
		t.Errorf("old handler %#x, expected %#x", g, abi0test.StoreI)
	}

	if g := tls.sigHandlers[SIGUSR1]; g != h {
		t.Errorf("the same handler became %#x, then %#x", h, g)
	}

	if g := Ysignal(tls, SIGUSR1, SIG_IGN); g != abi0test.StoreI {
		t.Errorf("old handler %#x, expected %#x", g, abi0test.StoreI)
	}

	if g := Ysignal(tls, SIGUSR1, SIG_DFL); g != SIG_IGN {
		t.Errorf("old handler %#x, expected SIG_IGN", g)
	}
}

func TestABI0Sigaction(t *testing.T) {
	tls := NewTLS()

	defer tls.Close()

	n := int(unsafe.Sizeof(Tsigaction{}))
	sa := tls.Alloc(n)

	defer tls.Free(n)

	old := tls.Alloc(n)

	defer tls.Free(n)

	defer Xsignal(tls, SIGUSR2, SIG_DFL)

	p := (*Tsigaction)(unsafe.Pointer(sa))
	*p = Tsigaction{Fsa_flags: SA_SIGINFO}
	p.F__sa_handler.Fsa_handler = abi0test.StoreIPP
	if rc := Ysigaction(tls, SIGUSR2, sa, 0); rc != 0 {
		t.Fatalf("sigaction: %d", rc)
	}

	if g := p.F__sa_handler.Fsa_handler; g != abi0test.StoreIPP {
		t.Errorf("sigaction changed the caller's handler to %#x", g)
	}

	abi0test.Got, abi0test.N = 0, 0
	Xraise(tls, SIGUSR2)
	if g, e := abi0test.Got, int64(SIGUSR2); g != e || abi0test.N == 0 {
		t.Errorf("handler got %d and info %#x, expected %d and info", g, abi0test.N, e)
	}

	// Install a plain handler, reading the old one into the same struct.
	*p = Tsigaction{}
	p.F__sa_handler.Fsa_handler = abi0test.StoreI
	if rc := Ysigaction(tls, SIGUSR2, sa, sa); rc != 0 {
		t.Fatalf("sigaction: %d", rc)
	}

	if g, e := p.F__sa_handler.Fsa_handler, abi0test.StoreIPP; g != e || p.Fsa_flags&SA_SIGINFO == 0 {
		t.Errorf("old handler %#x, flags %#x, expected %#x, SA_SIGINFO", g, p.Fsa_flags, e)
	}

	abi0test.Got = 0
	Xraise(tls, SIGUSR2)
	if g, e := abi0test.Got, int64(SIGUSR2); g != e {
		t.Errorf("handler got %d, expected %d", g, e)
	}

	*(*Tsigaction)(unsafe.Pointer(sa)) = Tsigaction{}
	if rc := Ysigaction(tls, SIGUSR2, sa, old); rc != 0 {
		t.Fatalf("sigaction: %d", rc)
	}

	if g, e := (*Tsigaction)(unsafe.Pointer(old)).F__sa_handler.Fsa_handler, abi0test.StoreI; g != e {
		t.Errorf("old handler %#x, expected %#x", g, e)
	}
}

func TestABI0Pthread(t *testing.T) {
	tls := NewTLS()

	defer tls.Close()

	thread := tls.Alloc(8)

	defer tls.Free(8)

	retval := tls.Alloc(8)

	defer tls.Free(8)

	if rc := Ypthread_create(tls, thread, 0, abi0test.Entry, 41); rc != 0 {
		t.Fatalf("pthread_create: %d", rc)
	}

	if rc := Xpthread_join(tls, *(*Tpthread_t)(unsafe.Pointer(thread)), retval); rc != 0 {
		t.Fatalf("pthread_join: %d", rc)
	}

	if g, e := *(*uintptr)(unsafe.Pointer(retval)), uintptr(42); g != e {
		t.Errorf("retval %d, expected %d", g, e)
	}
}

func TestABI0PthreadKey(t *testing.T) {
	tls := NewTLS()

	defer tls.Close()

	key := tls.Alloc(8)

	defer tls.Free(8)

	thread := tls.Alloc(8)

	defer tls.Free(8)

	if rc := Ypthread_key_create(tls, key, abi0test.StoreP); rc != 0 {
		t.Fatalf("pthread_key_create: %d", rc)
	}

	k := *(*Tpthread_key_t)(unsafe.Pointer(key))

	defer Xpthread_key_delete(tls, k)

	start := func(tls *TLS, arg uintptr) uintptr {
		Xpthread_setspecific(tls, k, 1234)
		return 0
	}
	abi0test.Got = 0
	if rc := Xpthread_create(tls, thread, 0, *(*uintptr)(unsafe.Pointer(&start)), 0); rc != 0 {
		t.Fatalf("pthread_create: %d", rc)
	}

	if rc := Xpthread_join(tls, *(*Tpthread_t)(unsafe.Pointer(thread)), 0); rc != 0 {
		t.Fatalf("pthread_join: %d", rc)
	}

	if g, e := abi0test.Got, int64(1234); g != e {
		t.Errorf("destructor got %d, expected %d", g, e)
	}
}

func TestABI0CleanupPush(t *testing.T) {
	tls := NewTLS()

	defer tls.Close()

	abi0test.Got = 0
	Y_pthread_cleanup_push(tls, 0, abi0test.StoreP, 77)
	X_pthread_cleanup_pop(tls, 0, 1)
	if g, e := abi0test.Got, int64(77); g != e {
		t.Errorf("cleanup handler got %d, expected %d", g, e)
	}
}

func TestABI0Fopencookie(t *testing.T) {
	tls := NewTLS()

	defer tls.Close()

	abi0test.Got, abi0test.N = 0, 0
	f := Yfopencookie(tls, 555, mustCString("w"), Tcookie_io_functions_t{
		Fwrite:  abi0test.Write,
		Fseek:   abi0test.Seek,
		Fclose1: abi0test.Close,
	})
	if f == 0 {
		t.Fatal("fopencookie failed")
	}

	Xfputs(tls, mustCString("hello"), f)
	if rc := Xfclose(tls, f); rc != 0 {
		t.Errorf("fclose: %d", rc)
	}

	if g, e := abi0test.N, int64(5); g != e {
		t.Errorf("wrote %d bytes, expected %d", g, e)
	}

	if g, e := abi0test.Got, int64(555); g != e {
		t.Errorf("close got cookie %d, expected %d", g, e)
	}
}

func TestABI0Callback(t *testing.T) {
	if rc := Ypthread_atfork(NewTLS(), abi0test.Exit42, 0, abi0test.Exit42); rc != 0 {
		t.Errorf("pthread_atfork: %d", rc)
	}

	a, b := abi0Callback(abi0test.StoreP, abi0SigP), abi0Callback(abi0test.StoreP, abi0SigP)
	if a == 0 || a != b {
		t.Errorf("one address, two func values: %#x and %#x", a, b)
	}

	if g, e := abi0Entry(a), abi0test.StoreP; g != e {
		t.Errorf("entry %#x, expected %#x", g, e)
	}

	if g := abi0Callback(abi0test.StoreP, abi0SigI); g == a {
		t.Errorf("two signatures, one func value %#x", g)
	}

	if g := abi0Callback(0, abi0SigV); g != 0 {
		t.Errorf("NULL became %#x", g)
	}

	for _, v := range []uintptr{SIG_DFL, SIG_IGN, SIG_ERR} {
		if g := abi0Handler(v, abi0SigI); g != v {
			t.Errorf("sentinel %#x became %#x", v, g)
		}

		if g := abi0Entry(v); g != v {
			t.Errorf("sentinel %#x became %#x", v, g)
		}
	}
}
