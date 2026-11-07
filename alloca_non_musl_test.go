// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !libc.membrk && !(linux && (amd64 || arm64 || loong64 || ppc64le || s390x || riscv64 || 386 || arm))

package libc // import "modernc.org/libc"

import (
	"testing"
)

// allocaRegion enters an alloca region, as the generated code does on entry to
// a function that calls alloca, and returns its exit.
func allocaRegion(tls *TLS) func() {
	return tls.FreeAlloca()
}

// allocaBenchRegion is a function that calls alloca, as generated for this
// path.
func allocaBenchRegion(tls *TLS, n Tsize_t) {
	defer tls.FreeAlloca()()

	Xalloca(tls, n)
}

// TestFreeAllocaAllocs checks that a function calling alloca allocates no Go
// memory once its TLS has a bump region chunk.
func TestFreeAllocaAllocs(t *testing.T) {
	if !allocaBump {
		t.Skip("no bump region")
	}

	tls := NewTLS()
	defer tls.Close()

	allocaBenchRegion(tls, 100)
	if n := testing.AllocsPerRun(1000, func() { allocaBenchRegion(tls, 100) }); n != 0 {
		t.Fatalf("%v allocations per region", n)
	}
}
