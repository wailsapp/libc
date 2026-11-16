// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package libc // import "modernc.org/libc"

import (
	"math"
	"testing"
	"unsafe"
)

// TestDiv checks that div and ldiv truncate toward zero, as C99 requires.
func TestDiv(t *testing.T) {
	tls := NewTLS()

	defer tls.Close()

	for _, c := range []struct{ num, den, quot, rem int32 }{
		{7, 2, 3, 1},
		{-7, 2, -3, -1},
		{7, -2, -3, 1},
		{-7, -2, 3, -1},
		{0, 5, 0, 0},
		{math.MaxInt32, 1, math.MaxInt32, 0},
		{math.MinInt32, 2, math.MinInt32 / 2, 0},
	} {
		if g, e := Xdiv(tls, c.num, c.den), (Tdiv_t{Fquot: c.quot, Frem: c.rem}); g != e {
			t.Errorf("div(%d, %d): %+v, expected %+v", c.num, c.den, g, e)
		}
	}

	type ldivCase struct{ num, den, quot, rem int64 }
	cases := []ldivCase{
		{7, 2, 3, 1},
		{-7, 2, -3, -1},
		{7, -2, -3, 1},
		{-7, -2, 3, -1},
		{-2000000000, 3, -666666666, -2},
	}
	if unsafe.Sizeof(long(0)) == 8 {
		cases = append(cases, ldivCase{-(1<<40 + 4), 3, -366503875926, -2})
	}
	for _, c := range cases {
		if g, e := Xldiv(tls, long(c.num), long(c.den)), (Tldiv_t{Fquot: long(c.quot), Frem: long(c.rem)}); g != e {
			t.Errorf("ldiv(%d, %d): %+v, expected %+v", c.num, c.den, g, e)
		}
	}
}
