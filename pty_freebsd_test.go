// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package libc // import "modernc.org/libc"

import (
	"fmt"
	"testing"

	"golang.org/x/sys/unix"
)

// testPty opens a pseudo terminal and returns its master and the end that
// takes TIOCSETA: FreeBSD accepts only TIOCGETA on the master, so the slave.
// /dev/ptmx exists only with the pty(4) compatibility module.
func testPty(t *testing.T, tls *TLS) (m, end int) {
	r, _, e := unix.Syscall(unix.SYS_POSIX_OPENPT, unix.O_RDWR|unix.O_NOCTTY, 0, 0)
	if e != 0 {
		t.Fatalf("posix_openpt: %v", e)
	}

	m = int(r)
	t.Cleanup(func() { unix.Close(m) })
	n, err := unix.IoctlGetInt(m, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}

	if end, err = unix.Open(fmt.Sprintf("/dev/pts/%d", n), unix.O_RDWR|unix.O_NOCTTY, 0); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { unix.Close(end) })
	return m, end
}
