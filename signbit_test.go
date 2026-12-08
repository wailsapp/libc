// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package libc // import "modernc.org/libc"

import (
	"math"
	"testing"
)

// signbitTests are doubles and whether their sign bit is set.
var signbitTests = []struct {
	x float64
	e int32
}{
	{0, 0},
	{math.Copysign(0, -1), 1},
	{1, 0},
	{-1, 1},
	{math.SmallestNonzeroFloat64, 0},
	{-math.SmallestNonzeroFloat64, 1},
	{-math.MaxFloat64, 1},
	{math.Inf(1), 0},
	{math.Inf(-1), 1},
	{math.Float64frombits(0x7ff8000000000000), 0},
	{math.Float64frombits(0xfff8000000000000), 1},
}

// signbitfTests are floats, as bits, and whether their sign bit is set.
var signbitfTests = []struct {
	x uint32
	e int32
}{
	{0, 0},
	{0x80000000, 1},
	{0x3f800000, 0}, // 1
	{0xbf800000, 1}, // -1
	{1, 0},          // the smallest denormal
	{0x80000001, 1},
	{0x7f800000, 0}, // +Inf
	{0xff800000, 1}, // -Inf
	{0x7fc00000, 0}, // NaN
	{0xffc00000, 1}, // -NaN
}

// TestBuiltinSignbit checks __builtin_signbit, which the illumos <math.h>
// uses for signbit.
func TestBuiltinSignbit(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	for _, v := range signbitTests {
		if g := X__builtin_signbit(tls, v.x); g != v.e {
			t.Errorf("__builtin_signbit(%v) = %v, want %v", v.x, g, v.e)
		}

		if g := X__builtin_signbitl(tls, v.x); g != v.e {
			t.Errorf("__builtin_signbitl(%v) = %v, want %v", v.x, g, v.e)
		}
	}
	// A float argument arrives promoted to double. The caller promotes it, as
	// ccgo's float64(f) does, before libc sees it. On riscv64 the conversion
	// (FCVT.D.S) gives the canonical NaN, which is positive, so the sign of a
	// NaN can be gone already.
	for _, v := range signbitfTests {
		x := float64(math.Float32frombits(v.x))
		if math.IsNaN(x) && math.Signbit(x) != (v.e != 0) {
			t.Logf("__builtin_signbitf(%#x): the float to double conversion lost the sign of the NaN, skipped", v.x)
			continue
		}

		if g := X__builtin_signbitf(tls, x); g != v.e {
			t.Errorf("__builtin_signbitf(%#x) = %v, want %v", v.x, g, v.e)
		}
	}
}
