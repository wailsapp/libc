// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux && (amd64 || arm64)

package libc // import "modernc.org/libc"

import (
	"math/rand"
	"os"
	"slices"
	"strconv"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
)

// TestTLSAllocAsm runs the same random sequence of allocations and frees
// through the assembly TLSAlloc/TLSFree on one TLS and through
// (*TLS).Alloc/Free on another and checks that both end up in the same state.
func TestTLSAllocAsm(t *testing.T) {
	a := NewTLS()
	defer a.Close()
	b := NewTLS()
	defer b.Close()

	sizes := func(tls *TLS) (r []Tsize_t) {
		for _, v := range tls.stack {
			r = append(r, v.sz)
		}
		return r
	}
	check := func(i int, op string) {
		t.Helper()
		if a.sp != b.sp || len(a.stack) != len(b.stack) {
			t.Fatalf("%d %s: sp %d/%d, len(stack) %d/%d", i, op, a.sp, b.sp, len(a.stack), len(b.stack))
		}

		if sa, sb := sizes(a), sizes(b); !slices.Equal(sa, sb) {
			t.Fatalf("%d %s: slot sizes\n%v\n%v", i, op, sa, sb)
		}
	}
	alloc := func(i, n int) {
		t.Helper()
		// TLSAlloc must reuse the slot exactly when Alloc does.
		var reuse uintptr
		if a.sp < len(a.stack) && a.stack[a.sp].sz >= Tsize_t(n) {
			reuse = a.stack[a.sp].p
		}
		pa := TLSAlloc(a, n)
		pb := b.Alloc(n)
		op := "alloc " + strconv.Itoa(n)
		check(i, op)
		if pa != a.stack[a.sp-1].p || pb != b.stack[b.sp-1].p {
			t.Fatalf("%d %s: returned %#x/%#x, slots %#x/%#x", i, op, pa, pb, a.stack[a.sp-1].p, b.stack[b.sp-1].p)
		}

		if reuse != 0 && pa != reuse {
			t.Fatalf("%d %s: returned %#x, expected the slot %#x", i, op, pa, reuse)
		}

		if n != 0 {
			*(*byte)(unsafe.Pointer(pa + uintptr(n-1))) = 1
		}
	}
	free := func(i, n int) {
		t.Helper()
		TLSFree(a, n)
		b.Free(n)
		check(i, "free")
	}

	rng := rand.New(rand.NewSource(42))
	var depth []int
	for i := 0; i < 100000; i++ {
		if len(depth) != 0 && (len(depth) > 50 || rng.Intn(2) == 0) {
			free(i, depth[len(depth)-1])
			depth = depth[:len(depth)-1]
			continue
		}

		var n int
		switch rng.Intn(6) {
		case 0:
			n = 0
		case 1:
			n = rng.Intn(64)
		case 2:
			n = rng.Intn(1 << 16)
		case 3, 4:
			// The exact slot size or one byte more. Repeated growth would
			// eventually exhaust memory, so stop growing big slots.
			if a.sp < len(a.stack) {
				n = int(a.stack[a.sp].sz)
				if n < 1<<16 {
					n += rng.Intn(2)
				}
				break
			}

			n = rng.Intn(256)
		default:
			n = 8 << rng.Intn(10)
		}
		alloc(i, n)
		depth = append(depth, n)
	}
	for len(depth) != 0 {
		free(-1, depth[len(depth)-1])
		depth = depth[:len(depth)-1]
	}
	if a.sp != 0 {
		t.Fatalf("sp %d", a.sp)
	}
}

// TestTLSFreeAsmSignals checks that TLSFree delivers a pending signal like
// (*TLS).Free does, after popping the stack.
func TestTLSFreeAsmSignals(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	var calls, sp int
	tls.pendingSignals = make(chan os.Signal, 1)
	tls.sigHandlers[int32(unix.SIGUSR1)] = cFunc(func(tls *TLS, sig int32) {
		calls++
		sp = tls.sp
	})

	TLSAlloc(tls, 16)
	TLSAlloc(tls, 16)
	TLSFree(tls, 16) // checkSignals is false: the fast path must not look at the channel
	tls.pendingSignals <- unix.SIGUSR1
	TLSFree(tls, 16)
	if calls != 0 || len(tls.pendingSignals) != 1 || tls.sp != 0 {
		t.Fatalf("calls %d, pending %d, sp %d", calls, len(tls.pendingSignals), tls.sp)
	}

	tls.checkSignals = true
	TLSAlloc(tls, 16)
	TLSAlloc(tls, 16)
	TLSFree(tls, 16)
	if calls != 1 || sp != 1 || len(tls.pendingSignals) != 0 || tls.sp != 1 {
		t.Fatalf("calls %d, sp in handler %d, pending %d, sp %d", calls, sp, len(tls.pendingSignals), tls.sp)
	}

	TLSFree(tls, 16)
	if calls != 1 || tls.sp != 0 {
		t.Fatalf("calls %d, sp %d", calls, tls.sp)
	}
}

func BenchmarkTLSAllocFree(b *testing.B) {
	tls := NewTLS()
	defer tls.Close()

	TLSAlloc(tls, 64) // Create the slot.
	TLSFree(tls, 64)
	b.Run("asm", func(b *testing.B) {
		for range b.N {
			TLSAlloc(tls, 64)
			TLSFree(tls, 64)
		}
	})
	b.Run("go", func(b *testing.B) {
		for range b.N {
			tls.Alloc(64)
			tls.Free(64)
		}
	})
}
