// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package libc // import "modernc.org/libc"

import (
	"testing"
)

// TestSignbitdNetBSD checks __signbitd, which signbit of NetBSD's <math.h>
// calls for a double.
func TestSignbitdNetBSD(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	for _, v := range signbitTests {
		if g := X__signbitd(tls, v.x); g != v.e {
			t.Errorf("__signbitd(%v) = %v, want %v", v.x, g, v.e)
		}
	}
}
