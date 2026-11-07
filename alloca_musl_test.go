// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !libc.membrk && linux && (amd64 || arm64 || loong64 || ppc64le || s390x || riscv64 || 386 || arm)

package libc // import "modernc.org/libc"

// allocaRegion enters an alloca region, as the generated code does on entry to
// a function that calls alloca, and returns its exit.
func allocaRegion(tls *TLS) func() {
	tls.AllocaEntry()
	return tls.AllocaExit
}

// allocaBenchRegion is a function that calls alloca, as generated for this
// path.
func allocaBenchRegion(tls *TLS, n Tsize_t) {
	tls.AllocaEntry()
	defer tls.AllocaExit()

	Xalloca(tls, n)
}
