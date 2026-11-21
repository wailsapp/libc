// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package libc // import "modernc.org/libc"

import (
	"testing"
)

// FD_SET calls __darwin_check_fd_set_overflow when its address is not zero,
// so it must be a function on both darwin targets, never a variable.
func TestDarwinCheckFdSetOverflow(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	if g := X__darwin_check_fd_set_overflow(tls, 3, 0, 0); g != 1 {
		t.Fatalf("__darwin_check_fd_set_overflow(3, NULL, 0) = %v, want 1", g)
	}
}
