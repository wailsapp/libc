// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build unix

package libc // import "modernc.org/libc"

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"unsafe"
)

// TestSystem checks that system returns a wait status and runs the command in
// the C environment.
func TestSystem(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	if r := Xsystem(tls, 0); r == 0 {
		t.Fatal("system(NULL) = 0, want nonzero")
	}

	for _, c := range []struct {
		cmd  string
		exit int            // when sig is 0
		sig  syscall.Signal // when nonzero
	}{
		{"true", 0, 0},
		{"exit 3", 3, 0},
		{"kill -KILL $$", 0, syscall.SIGKILL}, // OpenBSD's sh catches SIGTERM and exits with 143
	} {
		ws := syscall.WaitStatus(Xsystem(tls, mustCString(c.cmd)))
		switch {
		case c.sig != 0:
			if !ws.Signaled() || ws.Signal() != c.sig {
				t.Errorf("system(%q) = %#x, want killed by %v", c.cmd, uint32(ws), c.sig)
			}
		case !ws.Exited() || ws.ExitStatus() != c.exit:
			t.Errorf("system(%q) = %#x, want exit status %d", c.cmd, uint32(ws), c.exit)
		}
	}

	Xsetenv(tls, mustCString("LIBC_TEST_SYSTEM"), mustCString("42"), 1)
	if r := Xsystem(tls, mustCString(`test "$LIBC_TEST_SYSTEM" = 42`)); r != 0 {
		t.Errorf("the command does not see setenv: %#x", r)
	}
}

// TestPopen checks popen and pclose in both modes.
func TestPopen(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	f := Xpopen(tls, mustCString("echo hello; exit 5"), mustCString("r"))
	if f == 0 {
		t.Fatal("popen(r) failed")
	}

	buf := Xmalloc(tls, 100)
	defer Xfree(tls, buf)

	n := Xfread(tls, buf, 1, 100, f)
	if g, e := string(unsafe.Slice((*byte)(unsafe.Pointer(buf)), n)), "hello\n"; g != e {
		t.Errorf("read %q, want %q", g, e)
	}
	if ws := syscall.WaitStatus(Xpclose(tls, f)); !ws.Exited() || ws.ExitStatus() != 5 {
		t.Errorf("pclose = %#x, want exit status 5", uint32(ws))
	}

	const s = "written through popen\n"
	fn := filepath.Join(t.TempDir(), "out")
	if f = Xpopen(tls, mustCString("cat > "+fn), mustCString("w")); f == 0 {
		t.Fatal("popen(w) failed")
	}

	Xfputs(tls, mustCString(s), f)
	if r := Xpclose(tls, f); r != 0 {
		t.Errorf("pclose = %#x, want 0", r)
	}
	if b, err := os.ReadFile(fn); err != nil || string(b) != s {
		t.Errorf("the command wrote %q, %v, want %q", b, err, s)
	}

	if f = Xpopen(tls, mustCString("true"), mustCString("x")); f != 0 {
		t.Error("popen with mode x succeeded")
	}
}
