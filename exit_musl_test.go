// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux && (amd64 || arm64 || loong64 || ppc64le || s390x || riscv64 || 386 || arm)

package libc // import "modernc.org/libc"

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"
	"unsafe"
)

// TestXexitOrder checks that exit runs the atexit handlers, newest first and
// including one a handler registers, then the AtExit functions, and only then
// flushes stdio. The child's stdout is a pipe, so it is fully buffered and
// whatever is written after the flush is lost.
func TestXexitOrder(t *testing.T) {
	if os.Getenv("LIBC_TEST_XEXIT_ORDER") != "" {
		xexitOrderChild()
		panic("unreachable")
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)

	defer cancel()

	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestXexitOrder$")
	cmd.Env = append(os.Environ(), "LIBC_TEST_XEXIT_ORDER=1")
	out, err := cmd.Output()
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 42 {
		t.Errorf("child: %v, expected exit status 42", err)
	}
	if g, e := string(out), "main\nsecond\nfirst\nnested\ngo\n"; g != e {
		t.Errorf("child output %q, expected %q", g, e)
	}
}

func xexitOrderChild() {
	tls := NewTLS()
	put := func(tls *TLS, s string) {
		Xfputs(tls, mustCString(s), uintptr(unsafe.Pointer(&X__stdout_FILE)))
	}
	fp := func(f *func(*TLS)) uintptr { return *(*uintptr)(unsafe.Pointer(f)) }
	nested := func(tls *TLS) { put(tls, "nested\n") }
	first := func(tls *TLS) {
		put(tls, "first\n")
		Xatexit(tls, fp(&nested))
	}
	second := func(tls *TLS) { put(tls, "second\n") }
	Xatexit(tls, fp(&first))
	Xatexit(tls, fp(&second))
	AtExit(func() { put(tls, "go\n") })
	put(tls, "main\n")
	Xexit(tls, 42)
}
