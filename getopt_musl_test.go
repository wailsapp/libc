// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux && (amd64 || arm64 || loong64 || ppc64le || s390x || riscv64 || 386 || arm)

package libc // import "modernc.org/libc"

import (
	"testing"
	"unsafe"
)

// TestGetoptMusl checks that the port in getopt.go, which the hand-written
// ports use, does what musl's getopt, getopt_long and getopt_long_only do.
func TestGetoptMusl(t *testing.T) {
	musl := getoptTestImpl{
		optarg:         &Xoptarg,
		optind:         &Xoptind,
		opterr:         &Xopterr,
		optopt:         &Xoptopt,
		getopt:         Xgetopt,
		getoptLong:     Xgetopt_long,
		getoptLongOnly: Xgetopt_long_only,
	}
	defer func() { Xoptind, Xopterr = 1, 1 }()

	testGetoptSame(t, getoptTestCore(nil), musl)
}

// inetAtonMusl32 are the inputs musl accepts when unsigned long has 32 bits,
// unlike inetAtonTests. Its strtoul returns ULONG_MAX for a part that does not
// fit, and that is 255.255.255.255 there.
var inetAtonMusl32 = map[string][4]byte{
	"4294967296":           {255, 255, 255, 255},
	"99999999999999999999": {255, 255, 255, 255},
}

// TestInetAtonMusl checks inetAtonTests against musl's inet_aton.
func TestInetAtonMusl(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	for _, v := range inetAtonTests {
		p, err := CString(v.s)
		if err != nil {
			t.Fatal(err)
		}

		wantOk, wantA := v.ok, v.a
		if a, ok := inetAtonMusl32[v.s]; ok && unsafe.Sizeof(ulong(0)) == 4 {
			wantOk, wantA = true, a
		}

		q := Xmalloc(tls, 4)
		ok := Xinet_aton(tls, p, q) != 0
		a := *(*[4]byte)(unsafe.Pointer(q))
		Xfree(tls, p)
		Xfree(tls, q)
		if ok != wantOk || ok && a != wantA {
			t.Errorf("%q: musl %v %v, test wants %v %v", v.s, a, ok, wantA, wantOk)
		}
	}
}
