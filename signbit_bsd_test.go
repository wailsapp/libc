// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build freebsd || netbsd || openbsd

package libc // import "modernc.org/libc"

import (
	"math"
	"testing"
)

// TestSignbitBSD checks __signbitf and __signbitl, which signbit of <math.h>
// calls for a float and a long double.
func TestSignbitBSD(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	for _, v := range signbitfTests {
		if g := X__signbitf(tls, math.Float32frombits(v.x)); g != v.e {
			t.Errorf("__signbitf(%#x) = %v, want %v", v.x, g, v.e)
		}
	}
	for _, v := range signbitTests {
		if g := X__signbitl(tls, v.x); g != v.e {
			t.Errorf("__signbitl(%v) = %v, want %v", v.x, g, v.e)
		}
	}
}
