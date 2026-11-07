// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !libc.membrk && linux && (amd64 || arm64 || loong64 || ppc64le || s390x || riscv64 || 386 || arm)

package libc // import "modernc.org/libc"

import (
	"math/rand"
	"strconv"
	"testing"
	"unsafe"
)

type allocaTestBlock struct {
	p, n uintptr
	fill byte
}

// TestAllocaRegions runs random nested alloca regions. Every block must be
// aligned, to 16 bytes from the bump region and as malloc aligns otherwise. It
// must not overlap any other live block and must keep its contents until its
// region exits. With the bump region, entering a region again at the same
// position must hand out the same memory.
func TestAllocaRegions(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	rng := rand.New(rand.NewSource(42))
	var live []allocaTestBlock
	size := func() Tsize_t {
		switch rng.Intn(8) {
		case 0:
			return 0
		case 1:
			return Tsize_t(rng.Intn(2*allocaAlign + 1))
		case 2:
			return allocaMaxBump - Tsize_t(rng.Intn(2))
		case 3:
			return allocaMaxBump + 1 + Tsize_t(rng.Intn(1000))
		default:
			return Tsize_t(rng.Intn(4096))
		}
	}
	check := func(b allocaTestBlock) {
		for i := uintptr(0); i < b.n; i++ {
			if g := *(*byte)(unsafe.Pointer(b.p + i)); g != b.fill {
				t.Fatalf("block %#x+%d: got %#02x, expected %#02x", b.p, i, g, b.fill)
			}
		}
	}
	alloc := func() {
		n := size()
		p := Xalloca(tls, n)
		align := uintptr(allocaAlign)
		if !allocaBump || n > allocaMaxBump {
			align = 2 * unsafe.Sizeof(uintptr(0)) // malloc'd
		}
		if p == 0 || p%align != 0 {
			t.Fatalf("alloca(%d): %#x, not %d aligned", n, p, align)
		}

		b := allocaTestBlock{p, uintptr(n), byte(rng.Intn(256))}
		end := b.p + atLeast1(b.n)
		for _, v := range live {
			if b.p < v.p+atLeast1(v.n) && v.p < end {
				t.Fatalf("alloca(%d): %#x-%#x overlaps %#x-%#x", n, b.p, end, v.p, v.p+v.n)
			}
		}
		for i := uintptr(0); i < b.n; i++ {
			*(*byte)(unsafe.Pointer(b.p + i)) = b.fill
		}
		live = append(live, b)
	}
	var region func(depth int)
	region = func(depth int) {
		tls.AllocaEntry()
		defer tls.AllocaExit()

		mark := len(live)
		var first []uintptr
		// Allocate the same sizes twice, in a nested region, so that the
		// second pass must reuse the first one's memory.
		state := rng.Int63()
		for pass := 0; pass < 2; pass++ {
			func() {
				tls.AllocaEntry()
				defer tls.AllocaExit()

				r := rng
				rng = rand.New(rand.NewSource(state))
				defer func() { rng = r }()

				m := len(live)
				for i := rng.Intn(20); i > 0; i-- {
					alloc()
				}
				if depth < 6 && rng.Intn(3) != 0 {
					region(depth + 1)
				}
				var got []uintptr
				for _, v := range live[m:] {
					check(v)
					if v.n <= allocaMaxBump {
						got = append(got, v.p)
					}
				}
				if pass == 0 {
					first = got
				} else if allocaBump && !equalUintptrs(first, got) {
					t.Fatalf("depth %d: memory not reused\n%#x\n%#x", depth, first, got)
				}
				live = live[:m]
			}()
		}
		for i := rng.Intn(5); i > 0; i-- {
			alloc()
		}
		for _, v := range live[mark:] {
			check(v)
		}
		live = live[:mark]
	}
	for i := 0; i < 200; i++ {
		region(0)
		// Back at the start of the first chunk, if any.
		var p uintptr
		next := 0
		if len(tls.allocaChunks) != 0 {
			p, next = tls.allocaChunks[0].p, 1
		}
		if len(tls.allocaStack) != 0 || len(tls.allocas) != 0 || tls.allocaP != p || tls.allocaNext != next {
			t.Fatalf("after region: allocaStack %d, allocas %d, allocaP %#x, allocaNext %d", len(tls.allocaStack), len(tls.allocas), tls.allocaP, tls.allocaNext)
		}
	}
	if allocaBump && len(tls.allocaChunks) < 2 {
		t.Fatalf("the test did not cross chunks: %d chunk(s)", len(tls.allocaChunks))
	}
}

func atLeast1(n uintptr) uintptr {
	if n == 0 {
		return 1
	}

	return n
}

func equalUintptrs(a, b []uintptr) bool {
	if len(a) != len(b) {
		return false
	}

	for i, v := range a {
		if b[i] != v {
			return false
		}
	}
	return true
}

// TestAllocaZero checks that alloca(0) returns distinct pointers, as malloc(0)
// does.
func TestAllocaZero(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	tls.AllocaEntry()
	defer tls.AllocaExit()

	seen := map[uintptr]bool{}
	for i := 0; i < 3*allocaChunkSize/allocaAlign; i++ {
		p := Xalloca(tls, 0)
		if p == 0 || seen[p] {
			t.Fatalf("%d: alloca(0) = %#x", i, p)
		}

		seen[p] = true
	}
}

// TestAllocaLongjmp checks that a longjmp out of nested alloca regions, which
// panics through their deferred AllocaExit calls, returns the bump region and
// the malloc'd blocks to the state of the setjmp's region.
func TestAllocaLongjmp(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	tls.AllocaEntry()
	defer tls.AllocaExit()

	Xalloca(tls, 100)
	Xalloca(tls, allocaMaxBump+1)
	type state struct {
		stack, allocas, next int
		p, end               uintptr
	}
	get := func() state {
		return state{len(tls.allocaStack), len(tls.allocas), tls.allocaNext, tls.allocaP, tls.allocaEnd}
	}
	before := get()
	jb := Xmalloc(tls, 8)
	defer Xfree(tls, jb)

	var f func(int)
	f = func(depth int) {
		tls.AllocaEntry()
		defer tls.AllocaExit()

		Xalloca(tls, allocaMaxBump)     // 4 per chunk: crosses chunks
		Xalloca(tls, allocaMaxBump+100) // malloc'd
		if depth == 10 {
			tls.Longjmp(jb, 42)
		}

		f(depth + 1)
	}
	func() {
		tls.PushJumpBuffer(jb)
		defer func() {
			e := recover()
			if v, ok := e.(LongjmpRetval); !ok || v.JumpBuffer != jb || v.Val != 42 {
				panic(e)
			}
		}()

		f(0)
	}()
	if after := get(); after != before {
		t.Fatalf("after longjmp %+v, before %+v", after, before)
	}
}

// TestAllocaCloseChunks checks that Close frees the chunks of the bump region.
func TestAllocaCloseChunks(t *testing.T) {
	if !allocaBump {
		t.Skip("no bump region")
	}

	NewTLS().Close() // allocations the first TLS of a process makes and keeps
	aux := NewTLS()

	defer aux.Close()

	if err := trimAllocator(); err != nil { // so that everything freed below is retained for reuse
		t.Fatal(err)
	}

	tls := NewTLS()
	tls.AllocaEntry()
	for i := 0; i < 10; i++ {
		Xalloca(tls, allocaMaxBump)
	}
	var blocks []uintptr
	for _, v := range tls.allocaChunks {
		blocks = append(blocks, v.mem)
	}
	if len(blocks) < 3 {
		t.Fatalf("%d chunks", len(blocks))
	}

	tls.Close() // without AllocaExit
	got := map[uintptr]bool{}
	var again []uintptr
	for i := 0; i < len(blocks)+2; i++ {
		p := Xmalloc(aux, allocaChunkSize+allocaAlign-1)
		if p == 0 {
			t.Fatal("out of memory")
		}

		again = append(again, p)
		got[p] = true
	}
	for _, p := range again {
		Xfree(aux, p)
	}
	for i, p := range blocks {
		if !got[p] {
			t.Errorf("chunk %d at %#x was not freed by Close", i, p)
		}
	}
}

// TestAllocaDebugMalloc checks that the libc.memgrind build malloc's every
// alloca, so that the audit sees it.
func TestAllocaDebugMalloc(t *testing.T) {
	if allocaBump {
		t.Skip("bump region")
	}

	tls := NewTLS()
	defer tls.Close()

	tls.AllocaEntry()
	Xalloca(tls, 1)
	Xalloca(tls, 0)
	if len(tls.allocas) != 2 || len(tls.allocaChunks) != 0 {
		t.Fatalf("allocas %d, chunks %d", len(tls.allocas), len(tls.allocaChunks))
	}

	tls.AllocaExit()
	if len(tls.allocas) != 0 {
		t.Fatalf("allocas %d", len(tls.allocas))
	}
}

func BenchmarkAlloca(b *testing.B) {
	tls := NewTLS()
	defer tls.Close()

	f := func(n Tsize_t) {
		tls.AllocaEntry()
		defer tls.AllocaExit()

		Xalloca(tls, n)
	}
	for _, n := range []Tsize_t{256, 4096} {
		b.Run(strconv.Itoa(int(n)), func(b *testing.B) {
			for range b.N {
				f(n)
			}
		})
	}
}
