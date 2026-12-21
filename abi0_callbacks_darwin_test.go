// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build arm64

package libc // import "modernc.org/libc"

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
	"modernc.org/libc/internal/abi0test"
	"modernc.org/libc/pthread"
	"modernc.org/libc/signal"
)

// The darwin versions of the tests in abi0_callbacks_linux_test.go.

// The signal handler values abi0Handler and abi0Entry leave alone.
var abi0TestSentinels = []uintptr{signal.SIG_DFL, signal.SIG_IGN, ^uintptr(0)}

// TestABI0Exit checks the atexit handler. It calls exit(42), so it runs in a
// child, whose exit status tells whether the handler ran.
func TestABI0Exit(t *testing.T) {
	if os.Getenv("LIBC_TEST_ABI0_EXIT") == "atexit" {
		tls := NewTLS()
		Yatexit(tls, abi0test.Exit42)
		Xexit(tls, 3)
		panic("unreachable")
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)

	defer cancel()

	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestABI0Exit$")
	cmd.Env = append(os.Environ(), "LIBC_TEST_ABI0_EXIT=atexit")
	out, err := cmd.CombinedOutput()
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 42 {
		t.Errorf("atexit: %v, expected exit status 42\n%s", err, out)
	}
}

// TestABI0Signal checks signal. darwin delivers the signal to the handler
// through os/signal, on another goroutine, so the test waits for it.
func TestABI0Signal(t *testing.T) {
	tls := NewTLS()

	defer tls.Close()

	sig := int32(unix.SIGUSR1)
	abi0test.Got = 0
	if g := Ysignal(tls, sig, abi0test.StoreI); g != signal.SIG_DFL {
		t.Fatalf("old handler %#x, expected SIG_DFL", g)
	}

	defer Xsignal(tls, sig, signal.SIG_DFL)

	Xraise(tls, sig)
	for deadline := time.Now().Add(time.Minute); abi0test.Got != int64(sig); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("handler got %d, expected %d", abi0test.Got, sig)
		}
	}

	handler := func() uintptr {
		signalsMu.Lock()

		defer signalsMu.Unlock()

		return signals[sig]
	}
	h := handler()
	if g := Ysignal(tls, sig, abi0test.StoreI); g != abi0test.StoreI {
		t.Errorf("old handler %#x, expected %#x", g, abi0test.StoreI)
	}

	if g := handler(); g != h {
		t.Errorf("the same handler became %#x, then %#x", h, g)
	}

	if g := Ysignal(tls, sig, signal.SIG_IGN); g != abi0test.StoreI {
		t.Errorf("old handler %#x, expected %#x", g, abi0test.StoreI)
	}

	if g := Ysignal(tls, sig, signal.SIG_DFL); g != signal.SIG_IGN {
		t.Errorf("old handler %#x, expected SIG_IGN", g)
	}
}

// TestABI0Sigaction checks that sigaction passes its arguments and result
// through and leaves the caller's struct alone. darwin's sigaction installs the
// handler in the kernel as is, so the test sets only SIG_IGN and SIG_DFL.
func TestABI0Sigaction(t *testing.T) {
	tls := NewTLS()

	defer tls.Close()

	n := int(unsafe.Sizeof(signal.Sigaction{}))
	act := tls.Alloc(n)

	defer tls.Free(n)

	sig := int32(unix.SIGUSR2)
	p := (*signal.Sigaction)(unsafe.Pointer(act))
	for _, h := range []uintptr{signal.SIG_IGN, signal.SIG_DFL} {
		*p = signal.Sigaction{}
		p.F__sigaction_u.F__sa_handler = h
		if rc := Ysigaction(tls, sig, act, 0); rc != 0 {
			t.Fatalf("sigaction(%#x): %d", h, rc)
		}

		if g := p.F__sigaction_u.F__sa_handler; g != h {
			t.Errorf("sigaction changed the caller's handler from %#x to %#x", h, g)
		}
	}
	if rc := Ysigaction(tls, -1, act, 0); rc != -1 {
		t.Errorf("sigaction(-1): %d, expected -1", rc)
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

	if rc := Xpthread_join(tls, *(*pthread.Pthread_t)(unsafe.Pointer(thread)), retval); rc != 0 {
		t.Fatalf("pthread_join: %d", rc)
	}

	if g, e := *(*uintptr)(unsafe.Pointer(retval)), uintptr(42); g != e {
		t.Errorf("retval %d, expected %d", g, e)
	}
}

// TestABI0PthreadKey checks that pthread_key_create keeps the destructor as a
// func value made from its ABI0 entry. darwin's pthread_exit does not call
// destructors yet, and its pthread_key_delete fails for a key the thread has no
// value for, so the test runs no thread and deletes no key.
func TestABI0PthreadKey(t *testing.T) {
	tls := NewTLS()

	defer tls.Close()

	key := tls.Alloc(8)

	defer tls.Free(8)

	if rc := Ypthread_key_create(tls, key, abi0test.StoreP); rc != 0 {
		t.Fatalf("pthread_key_create: %d", rc)
	}

	k := *(*pthread.Pthread_key_t)(unsafe.Pointer(key))
	threadsKeysMu.Lock()
	d := threadKeyDestructors[k]
	threadsKeysMu.Unlock()
	if len(d) != 1 || d[0] == abi0test.StoreP || abi0Entry(d[0]) != abi0test.StoreP {
		t.Errorf("destructors %#x, expected one func value with the ABI0 entry %#x", d, abi0test.StoreP)
	}
}

// TestABI0Funopen writes to a stream that funopen made of ABI0 functions,
// asks it for its position and closes it.
func TestABI0Funopen(t *testing.T) {
	tls := NewTLS()

	defer tls.Close()

	abi0test.Got, abi0test.N = 0, 0
	f := Yfunopen(tls, 555, 0, abi0test.WriteI, abi0test.Seek64, abi0test.Close)
	if f == 0 {
		t.Fatal("funopen failed")
	}

	Xfputs(tls, mustCString("hello"), f)
	if g, e := abi0test.N, int64(5); g != e {
		t.Errorf("wrote %d bytes, expected %d", g, e)
	}

	// Seek64 returns off+whence: 0+SEEK_CUR.
	if g, e := Xftell(tls, f), long(1); g != e {
		t.Errorf("ftell %d, expected %d", g, e)
	}

	abi0test.Got = 0
	if rc := Xfclose(tls, f); rc != 0 {
		t.Errorf("fclose: %d", rc)
	}

	if g, e := abi0test.Got, int64(555); g != e {
		t.Errorf("close got cookie %d, expected %d", g, e)
	}
}
