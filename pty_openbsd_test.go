// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package libc // import "modernc.org/libc"

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
)

// testPty opens a pseudo terminal and returns its master and its slave, the
// end to set. OpenBSD has no /dev/ptmx: the PTMGET ioctl of /dev/ptm opens
// both ends.
func testPty(t *testing.T, tls *TLS) (m, end int) {
	// struct ptmget of <sys/tty.h>.
	type ptmget struct {
		cfd, sfd int32
		cn, sn   [16]byte
	}
	const PTMGET = 0x40287401 // _IOR('t', 1, struct ptmget)

	fd, err := unix.Open("/dev/ptm", unix.O_RDWR, 0)
	if err != nil {
		t.Skipf("no pseudo terminal: %v", err)
	}

	defer unix.Close(fd)
	// x/sys/unix exports no ioctl taking any pointer and OpenBSD has no
	// syscall(2), so the termios buffer of IoctlGetTermios receives the
	// smaller struct ptmget.
	if unsafe.Sizeof(unix.Termios{}) < unsafe.Sizeof(ptmget{}) {
		t.Fatal("struct termios is smaller than struct ptmget")
	}

	buf, err := unix.IoctlGetTermios(fd, PTMGET)
	if err != nil {
		t.Fatalf("PTMGET: %v", err)
	}

	pg := (*ptmget)(unsafe.Pointer(buf))
	m, end = int(pg.cfd), int(pg.sfd)
	t.Cleanup(func() { unix.Close(m); unix.Close(end) })
	return m, end
}
