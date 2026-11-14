// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package libc // import "modernc.org/libc"

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"modernc.org/libc/stdio"
)

// The functions libquickjs needs on OpenBSD only. The ones NetBSD needs as
// well are tested in libquickjs_bsd_test.go.

func TestSignbitOpenBSD(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	for _, v := range []struct {
		x float64
		e int32
	}{{0, 0}, {math.Copysign(0, -1), 1}, {1, 0}, {-1, 1}, {math.Inf(-1), 1}, {math.NaN(), 0}, {-math.NaN(), 1}} {
		if g := X__signbit(tls, v.x); g != v.e {
			t.Errorf("__signbit(%v) = %d, want %d", v.x, g, v.e)
		}
	}
}

// TestFeofOpenBSD checks that reading past the end sets the end-of-file
// indicator and that clearerr clears it.
func TestFeofOpenBSD(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	fn := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(fn, []byte("ab"), 0o600); err != nil {
		t.Fatal(err)
	}

	f := Xfopen(tls, mustCString(fn), mustCString("r"))
	if f == 0 {
		t.Fatal("fopen failed")
	}

	defer Xfclose(tls, f)

	for _, c := range "ab" {
		if g := Xfgetc(tls, f); g != int32(c) {
			t.Fatalf("fgetc = %d, want %d", g, c)
		}

		if Xfeof(tls, f) != 0 {
			t.Fatal("feof before the end")
		}
	}
	if g := Xfgetc(tls, f); g != stdio.EOF {
		t.Fatalf("fgetc at the end = %d, want EOF", g)
	}

	if Xfeof(tls, f) == 0 || Xferror(tls, f) != 0 {
		t.Fatalf("at the end: feof %d, ferror %d, want 1, 0", Xfeof(tls, f), Xferror(tls, f))
	}

	Xclearerr(tls, f)
	if Xfeof(tls, f) != 0 {
		t.Fatal("feof after clearerr")
	}

	if g := Xfread(tls, cAlloc(t, tls, 4), 1, 4, f); g != 0 || Xfeof(tls, f) == 0 {
		t.Fatalf("fread at the end = %d, feof %d, want 0, 1", g, Xfeof(tls, f))
	}

	Xclearerr(tls, f)
	if Xfeof(tls, f) != 0 {
		t.Fatal("feof after clearerr")
	}
}
