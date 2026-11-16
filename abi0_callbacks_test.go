// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build (linux && (amd64 || arm64)) || (darwin && arm64)

package libc // import "modernc.org/libc"

import (
	"testing"

	"modernc.org/libc/internal/abi0test"
)

// TestABI0Callback checks that abi0Callback makes one func value per address
// and signature, that abi0Entry maps it back and that neither converts NULL or
// the signal handler sentinels.
func TestABI0Callback(t *testing.T) {
	if rc := Ypthread_atfork(NewTLS(), abi0test.Exit42, 0, abi0test.Exit42); rc != 0 {
		t.Errorf("pthread_atfork: %d", rc)
	}

	a, b := abi0Callback(abi0test.StoreP, abi0SigP), abi0Callback(abi0test.StoreP, abi0SigP)
	if a == 0 || a != b {
		t.Errorf("one address, two func values: %#x and %#x", a, b)
	}

	if g, e := abi0Entry(a), abi0test.StoreP; g != e {
		t.Errorf("entry %#x, expected %#x", g, e)
	}

	if g := abi0Callback(abi0test.StoreP, abi0SigI); g == a {
		t.Errorf("two signatures, one func value %#x", g)
	}

	if g := abi0Callback(0, abi0SigV); g != 0 {
		t.Errorf("NULL became %#x", g)
	}

	for _, v := range abi0TestSentinels {
		if g := abi0Handler(v, abi0SigI); g != v {
			t.Errorf("sentinel %#x became %#x", v, g)
		}

		if g := abi0Entry(v); g != v {
			t.Errorf("sentinel %#x became %#x", v, g)
		}
	}
}
