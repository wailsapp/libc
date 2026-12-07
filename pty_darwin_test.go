// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package libc // import "modernc.org/libc"

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
)

// testPty opens a pseudo terminal and returns its master and the end that
// takes TIOCSETA: darwin rejects terminal ioctls on the master, so the slave.
func testPty(t *testing.T, tls *TLS) (m, end int) {
	m, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pseudo terminal: %v", err)
	}

	t.Cleanup(func() { unix.Close(m) })
	if Xgrantpt(tls, int32(m)) != 0 || Xunlockpt(tls, int32(m)) != 0 {
		t.Fatalf("grantpt/unlockpt: errno %v", *(*int32)(unsafe.Pointer(tls.errnop)))
	}

	name, err := ptsname(int32(m))
	if err != nil {
		t.Fatal(err)
	}

	if end, err = unix.Open(name, unix.O_RDWR|unix.O_NOCTTY, 0); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { unix.Close(end) })
	return m, end
}
