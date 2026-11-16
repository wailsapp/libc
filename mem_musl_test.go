// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !libc.membrk && !libc.memgrind && linux && (amd64 || arm64 || loong64 || ppc64le || s390x || riscv64 || 386 || arm)

package libc // import "modernc.org/libc"

import (
	"math"
	"math/rand"
	"sync"
	"testing"
	"unsafe"

	"modernc.org/memory"
)

// tcacheCheck fails t unless every bin of tls is within its capacity and its
// count matches the length of its list, whose slots all have the bin's size.
func tcacheCheck(t *testing.T, tls *TLS) {
	t.Helper()
	for i := range tls.tcache {
		b := &tls.tcache[i]
		n := 0
		for p := b.head; p != 0; p = *(*uintptr)(unsafe.Pointer(p)) {
			if g, e := memory.UintptrUsableSize(p), int(tcacheClasses.size[i]); g != e {
				t.Fatalf("bin %d: slot %#x of %d bytes, want %d", i, p, g, e)
			}
			n++
		}
		switch {
		case n != b.n:
			t.Fatalf("bin %d: n=%d, %d slots", i, b.n, n)
		case n > int(tcacheClasses.max[i]):
			t.Fatalf("bin %d: %d slots", i, n)
		}
	}
}

// TestTcacheClasses checks that the bins match the size classes of
// modernc.org/memory: for every n up to tcacheMaxSize, the slot size of the bin
// of n is memory.UsableSizeFor(n) and the usable size of the blocks the
// allocator and malloc return for n, and that a slot of that size, when freed,
// goes back to the same bin.
func TestTcacheClasses(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	for n := 1; n <= tcacheMaxSize; n++ {
		i := tcacheClasses.bin[(n-1)/int(mallocAlign)]
		size := int(tcacheClasses.size[i])
		allocatorMu.Lock()
		p, err := allocator.UintptrMalloc(n)
		us := memory.UintptrUsableSize(p)
		allocator.UintptrFree(p)
		allocatorMu.Unlock()
		if err != nil {
			t.Fatal(err)
		}

		q := Xmalloc(tls, Tsize_t(n))
		mus := int(UsableSize(q))
		Xfree(tls, q)
		if size < n || size != memory.UsableSizeFor(n) || size != us || size != mus {
			t.Fatalf("n=%d: bin %d of %d bytes, UsableSizeFor %d, allocator block %d, malloc block %d bytes", n, i, size, memory.UsableSizeFor(n), us, mus)
		}
	}
	bins := 0
	for i, size := range tcacheClasses.size {
		if size == 0 {
			if tcacheClasses.max[i] != 0 {
				t.Fatalf("unused bin %d: max %d", i, tcacheClasses.max[i])
			}
			continue
		}

		bins++
		if g := int(tcacheClasses.bin[(size-1)/uint32(mallocAlign)]); g != i {
			t.Fatalf("bin %d: a slot of %d bytes goes back to bin %d", i, size, g)
		}

		if g, e := int(tcacheClasses.max[i]), tcacheBinBytes/int(size); g != e || g < 2 {
			t.Fatalf("bin %d of %d bytes: max %d, want %d", i, size, g, e)
		}
	}
	t.Logf("%d bins", bins)
}

// TestTcache checks the sizes, uniqueness, contents and alignment of blocks
// malloc, calloc and realloc return for every size up to twice the largest
// cached one, freed through the same TLS, another TLS or none, and the bins
// after each step.
func TestTcache(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	tls2 := NewTLS()
	defer tls2.Close()

	const max = 2 * tcacheMaxSize
	type block struct {
		p, n uintptr
		b    byte
	}
	var live []block
	seen := map[uintptr]struct{}{}
	fill := func(blk block) {
		for i := uintptr(0); i < blk.n; i++ {
			*(*byte)(unsafe.Pointer(blk.p + i)) = blk.b
		}
	}
	check := func(blk block) {
		for i := uintptr(0); i < blk.n; i++ {
			if g := *(*byte)(unsafe.Pointer(blk.p + i)); g != blk.b {
				t.Fatalf("block %#x of %d bytes: byte %d is %#x, want %#x", blk.p, blk.n, i, g, blk.b)
			}
		}
	}
	add := func(p, n uintptr) {
		switch {
		case p == 0:
			t.Fatalf("n=%d: OOM", n)
		case p%mallocAlign != 0:
			t.Fatalf("n=%d: %#x misaligned", n, p)
		case uintptr(UsableSize(p)) < n:
			t.Fatalf("n=%d: %#x has %d bytes", n, p, UsableSize(p))
		}
		if _, ok := seen[p]; ok {
			t.Fatalf("n=%d: %#x is live", n, p)
		}
		seen[p] = struct{}{}
		blk := block{p, n, byte(len(live)*7 + 1)}
		fill(blk)
		live = append(live, blk)
	}
	rng := rand.New(rand.NewSource(42))
	for round := 0; round < 4; round++ {
		for n := uintptr(0); n <= max; n++ {
			switch rng.Intn(3) {
			case 0:
				add(Xmalloc(tls, Tsize_t(n)), n)
			case 1:
				p := Xcalloc(tls, 1, Tsize_t(n))
				for i := uintptr(0); i < n; i++ {
					if *(*byte)(unsafe.Pointer(p + i)) != 0 {
						t.Fatalf("calloc(%d): byte %d not zero", n, i)
					}
				}
				add(p, n)
			case 2:
				// malloc(0) through nil and a TLS must both give
				// unique blocks.
				add(Xmalloc(nil, Tsize_t(n)), n)
			}
		}
		tcacheCheck(t, tls)
		for _, blk := range live {
			check(blk)
		}
		// Grow and shrink some blocks with realloc.
		for i := range live {
			if rng.Intn(4) != 0 {
				continue
			}

			blk := &live[i]
			n := uintptr(rng.Intn(max + 1))
			p := Xrealloc(tls, blk.p, Tsize_t(n))
			if n == 0 {
				// realloc(p, 0) frees p.
				delete(seen, blk.p)
				blk.p, blk.n = 0, 0
				continue
			}

			check(block{p, min(blk.n, n), blk.b})
			delete(seen, blk.p)
			if _, ok := seen[p]; ok {
				t.Fatalf("realloc(%#x, %d): %#x is live", blk.p, n, p)
			}
			seen[p] = struct{}{}
			blk.p, blk.n = p, n
			fill(*blk)
		}
		// Free in random order through tls, tls2 or no TLS.
		rng.Shuffle(len(live), func(i, j int) { live[i], live[j] = live[j], live[i] })
		for i, blk := range live {
			if blk.p == 0 {
				continue
			}

			check(blk)
			delete(seen, blk.p)
			switch i % 3 {
			case 0:
				Xfree(tls, blk.p)
			case 1:
				Xfree(tls2, blk.p)
			case 2:
				Xfree(nil, blk.p)
			}
		}
		live = live[:0]
		tcacheCheck(t, tls)
		tcacheCheck(t, tls2)
	}
	tls2.tcacheFlushAll()
	for i := range tls2.tcache {
		if b := &tls2.tcache[i]; b.head != 0 || b.n != 0 {
			t.Fatalf("bin %d not empty after tcacheFlushAll: %+v", i, *b)
		}
	}
}

// TestReallocEdges checks that realloc returns the block itself when it fits,
// that realloc(NULL, 0) returns a unique block as malloc(0) does, and that a
// request too large to serve fails with ENOMEM and leaves the block alone.
func TestReallocEdges(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	for _, tls := range []*TLS{tls, nil} {
		p := Xrealloc(tls, 0, 0)
		q := Xrealloc(tls, 0, 0)
		if p == 0 || q == 0 || p == q {
			t.Fatalf("tls=%v: realloc(NULL, 0) returned %#x and %#x", tls, p, q)
		}

		Xfree(tls, p)
		Xfree(tls, q)
	}

	const n = 100
	p := Xmalloc(tls, n)
	for i := uintptr(0); i < n; i++ {
		*(*byte)(unsafe.Pointer(p + i)) = byte(i)
	}
	if q := Xrealloc(tls, p, Tsize_t(UsableSize(p))); q != p {
		t.Fatalf("realloc to the usable size moved %#x to %#x", p, q)
	}

	errno := (*int32)(unsafe.Pointer(X__errno_location(tls)))
	for _, size := range []Tsize_t{math.MaxInt + 1, math.MaxUint} {
		*errno = 0
		if q := Xrealloc(tls, p, size); q != 0 {
			t.Fatalf("realloc(%#x, %#x) returned %#x", p, size, q)
		}

		if *errno != ENOMEM {
			t.Fatalf("realloc(%#x, %#x): errno %d, want ENOMEM", p, size, *errno)
		}
	}
	for i := uintptr(0); i < n; i++ {
		if g := *(*byte)(unsafe.Pointer(p + i)); g != byte(i) {
			t.Fatalf("after failed reallocs: byte %d is %#x, want %#x", i, g, byte(i))
		}
	}
	Xfree(tls, p)
}

// TestTcacheCalloc checks that calloc zeroes a slot that comes from the cache.
func TestTcacheCalloc(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	for n := uintptr(1); n <= tcacheMaxSize; n++ {
		p := Xmalloc(tls, Tsize_t(n))
		for i := uintptr(0); i < uintptr(UsableSize(p)); i++ {
			*(*byte)(unsafe.Pointer(p + i)) = 0xff
		}
		Xfree(tls, p)
		q := Xcalloc(tls, Tsize_t(n), 1)
		if q != p {
			t.Fatalf("n=%d: calloc did not reuse the slot free put in the cache", n)
		}

		for i := uintptr(0); i < n; i++ {
			if *(*byte)(unsafe.Pointer(q + i)) != 0 {
				t.Fatalf("n=%d: byte %d not zero", n, i)
			}
		}
		Xfree(tls, q)
	}
}

// TestTcacheConcurrent runs goroutines with a TLS each that pass blocks to each
// other, so that most are freed into another TLS's cache than they came from.
func TestTcacheConcurrent(t *testing.T) {
	const (
		workers = 4
		blocks  = 20000
	)
	n := blocks
	if testing.Short() {
		n /= 10
	}
	chans := make([]chan uintptr, workers)
	for i := range chans {
		chans[i] = make(chan uintptr, 64)
	}
	var wg sync.WaitGroup
	var bad [workers]int
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()

			tls := NewTLS()
			defer tls.Close()

			rng := rand.New(rand.NewSource(int64(w)))
			out := chans[(w+1)%workers]
			in := chans[w]
			for i := 0; i < n; i++ {
				sz := int(unsafe.Sizeof(uintptr(0))) + rng.Intn(tcacheMaxSize+64)
				p := Xmalloc(tls, Tsize_t(sz))
				// The first word holds the size, the rest a pattern.
				*(*uintptr)(unsafe.Pointer(p)) = uintptr(sz)
				for j := unsafe.Sizeof(uintptr(0)); j < uintptr(sz); j++ {
					*(*byte)(unsafe.Pointer(p + j)) = byte(p>>4) ^ byte(j)
				}
				out <- p
				q := <-in
				sz = int(*(*uintptr)(unsafe.Pointer(q)))
				for j := unsafe.Sizeof(uintptr(0)); j < uintptr(sz); j++ {
					if *(*byte)(unsafe.Pointer(q + j)) != byte(q>>4)^byte(j) {
						// Keep going, the others wait for
						// this worker's blocks.
						bad[w]++
						break
					}
				}
				Xfree(tls, q)
			}
		}(w)
	}
	wg.Wait()
	for w, n := range bad {
		if n != 0 {
			t.Errorf("worker %d: %d corrupted blocks", w, n)
		}
	}
}

// treeNode is the node of the binarytrees benchmark: 24 bytes on 64-bit
// targets, which malloc serves from the 32-byte class.
type treeNode struct {
	left, right uintptr
	item        uintptr
}

func bottomUpTree(tls *TLS, depth int) uintptr {
	p := Xmalloc(tls, Tsize_t(unsafe.Sizeof(treeNode{})))
	if p == 0 {
		panic("OOM")
	}

	n := (*treeNode)(unsafe.Pointer(p))
	n.left, n.right = 0, 0
	if depth > 0 {
		n.left = bottomUpTree(tls, depth-1)
		n.right = bottomUpTree(tls, depth-1)
	}
	return p
}

func freeTree(tls *TLS, p uintptr) {
	n := (*treeNode)(unsafe.Pointer(p))
	if n.left != 0 {
		freeTree(tls, n.left)
		freeTree(tls, n.right)
	}
	Xfree(tls, p)
}

// BenchmarkMallocTree builds and frees complete binary trees of 2^15-1
// nodes, as binarytrees does. One op is one malloc and one free.
func BenchmarkMallocTree(b *testing.B) {
	tls := NewTLS()
	defer tls.Close()

	const depth = 14
	const nodes = 1<<(depth+1) - 1
	b.ResetTimer()
	for i := 0; i < b.N; i += nodes {
		freeTree(tls, bottomUpTree(tls, depth))
	}
}

// BenchmarkMallocFree is one malloc immediately followed by its free.
func BenchmarkMallocFree(b *testing.B) {
	tls := NewTLS()
	defer tls.Close()

	for i := 0; i < b.N; i++ {
		Xfree(tls, Xmalloc(tls, 24))
	}
}
