// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package libc // import "modernc.org/libc"

import (
	"testing"

	"golang.org/x/sys/unix"
)

// testPty opens a pseudo terminal and returns its master and the end that
// takes TIOCSETA: the master itself.
func testPty(t *testing.T, tls *TLS) (m, end int) {
	m, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pseudo terminal: %v", err)
	}

	t.Cleanup(func() { unix.Close(m) })
	return m, m
}
