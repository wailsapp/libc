// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !libc.membrk && !libc.memgrind && linux && (amd64 || arm64 || loong64 || ppc64le || s390x || riscv64 || 386 || arm)

package libc // import "modernc.org/libc"

import (
	"math"
	"math/rand"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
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

		e := tcacheBinBytes / int(size)
		if e < tcacheMinSlots {
			e = tcacheMinSlots
		}
		if g := int(tcacheClasses.max[i]); g != e || g < 2 {
			t.Fatalf("bin %d of %d bytes: max %d, want %d", i, size, g, e)
		}
	}
	t.Logf("%d bins", bins)
}

// depotHold keeps trims from changing the depot until t ends.
func depotHold(t *testing.T) {
	depotTrimMu.Lock()
	t.Cleanup(depotTrimMu.Unlock)
}

// depotCheck fails t unless the lists of every bin of the depot are within
// capacity, their counts match their lengths, their slots all have the bin's
// size, no bin's low mark exceeds its number of lists, and depotBytes and,
// under memory.counters, depotSlots count all slots. It returns the slots. It
// takes no locks, so that a failure leaves none held: nothing else may use the
// depot meanwhile, and the caller holds depotTrimMu.
func depotCheck(t *testing.T) (r map[uintptr]struct{}) {
	t.Helper()
	r = map[uintptr]struct{}{}
	var bytes int64
	for i := range depot {
		if g, e := depot[i].low, len(depot[i].lists); g < 0 || g > e {
			t.Fatalf("depot bin %d: low %d, %d lists", i, g, e)
		}

		for _, l := range depot[i].lists {
			n := 0
			for p := l.head; p != 0; p = *(*uintptr)(unsafe.Pointer(p)) {
				if g, e := memory.UintptrUsableSize(p), int(tcacheClasses.size[i]); g != e {
					t.Fatalf("depot bin %d: slot %#x of %d bytes, want %d", i, p, g, e)
				}

				if _, ok := r[p]; ok {
					t.Fatalf("depot bin %d: slot %#x twice", i, p)
				}

				r[p] = struct{}{}
				n++
			}
			switch {
			case n != l.n:
				t.Fatalf("depot bin %d: n=%d, %d slots", i, l.n, n)
			case n == 0 || n > int(tcacheClasses.max[i]):
				t.Fatalf("depot bin %d: list of %d slots", i, n)
			}
			bytes += int64(n) * int64(tcacheClasses.size[i])
		}
	}
	if g := depotBytes.Load(); g != bytes || g > depotMaxBytes {
		t.Fatalf("depotBytes=%d, %d bytes in the depot, limit %d", g, bytes, depotMaxBytes)
	}

	if g, e := depotSlots.Load(), int64(len(r)); memCounters && g != e {
		t.Fatalf("depotSlots=%d, %d slots in the depot", g, e)
	}
	return r
}

// TestDepot checks that the slots a TLS frees go to the depot when its bins
// overflow and when it closes, that another TLS and callers with no TLS get
// them from there, and that the depot stays within depotMaxBytes.
func TestDepot(t *testing.T) {
	depotHold(t)
	depotDrain()
	defer depotDrain()

	for i, size := range tcacheClasses.size {
		if size == 0 {
			continue
		}

		// Three bins' worth: freeing them overflows the bin and Close
		// flushes the rest. A TLS mallocs and frees memory of its own,
		// so the depot can hold more slots than the ones freed here.
		tls := NewTLS()
		tls2 := NewTLS()
		freed := map[uintptr]struct{}{}
		var ps []uintptr
		for j := 0; j < 3*int(tcacheClasses.max[i]); j++ {
			p := Xmalloc(tls, Tsize_t(size))
			if p == 0 {
				t.Fatalf("bin %d: OOM", i)
			}

			ps = append(ps, p)
		}
		for _, p := range ps {
			Xfree(tls, p)
			freed[p] = struct{}{}
		}
		tcacheCheck(t, tls)
		tls.Close()
		got := depotCheck(t)
		for p := range freed {
			if _, ok := got[p]; !ok {
				t.Fatalf("bin %d: freed slot %#x is not in the depot", i, p)
			}
		}

		// Callers with no TLS, which take single slots, and then
		// another TLS, which takes lists, get slots from the depot.
		for j := range ps {
			var p uintptr
			switch {
			case j >= len(ps)/3*2:
				p = Xmalloc(tls2, Tsize_t(size))
			case j%2 == 0:
				p = Xmalloc(nil, Tsize_t(size))
			default:
				p = Xcalloc(nil, 1, Tsize_t(size))
				for k := uintptr(0); k < uintptr(size); k++ {
					if *(*byte)(unsafe.Pointer(p + k)) != 0 {
						t.Fatalf("bin %d: calloc: byte %d not zero", i, k)
					}
				}
			}
			if _, ok := got[p]; !ok {
				t.Fatalf("bin %d: block %d, %#x, did not come from the depot", i, j, p)
			}

			delete(got, p)
			ps[j] = p
		}
		tcacheCheck(t, tls2)
		depotCheck(t)

		// With no TLS, free puts single slots into the depot and malloc
		// takes them out, last in first out.
		for _, p := range ps {
			Xfree(nil, p)
		}
		got = depotCheck(t)
		for _, p := range ps {
			if _, ok := got[p]; !ok {
				t.Fatalf("bin %d: freed slot %#x is not in the depot", i, p)
			}
		}

		for j := len(ps) - 1; j >= 0; j-- {
			if p := Xmalloc(nil, Tsize_t(size)); p != ps[j] {
				t.Fatalf("bin %d: malloc returned %#x, want %#x", i, p, ps[j])
			}
		}
		for _, p := range ps {
			Xfree(tls2, p)
		}
		tls2.Close()
		depotCheck(t)
		depotDrain()
		if n := len(depotCheck(t)); n != 0 {
			t.Fatalf("bin %d: %d slots in the depot after depotDrain", i, n)
		}
	}

	// Free more than depotMaxBytes: the depot fills up and the rest goes to
	// the allocator.
	tls := NewTLS()
	var ps []uintptr
	for n := 0; n <= depotMaxBytes+depotMaxBytes/4; n += tcacheMaxSize {
		p := Xmalloc(tls, tcacheMaxSize)
		if p == 0 {
			t.Fatal("OOM")
		}

		ps = append(ps, p)
	}
	for j, p := range ps {
		if j%2 == 0 {
			Xfree(tls, p)
		} else {
			Xfree(nil, p)
		}
	}
	tls.Close()
	if g, e := len(depotCheck(t)), depotMaxBytes/tcacheMaxSize; g != e {
		t.Fatalf("%d slots in the full depot, want %d", g, e)
	}
}

// depotFill puts k lists of half a bin of slots of bin i, fresh from the
// allocator, into the depot and returns their heads in the order it put them.
func depotFill(t *testing.T, i, k int) (r []uintptr) {
	t.Helper()
	size := int(tcacheClasses.size[i])
	n := int(tcacheClasses.max[i]) / 2
	for ; k != 0; k-- {
		var head, tail uintptr
		allocatorMu.Lock()
		for j := 0; j < n; j++ {
			p, err := allocator.UintptrMalloc(size)
			if err != nil {
				allocatorMu.Unlock()
				t.Fatal(err)
			}

			if tail == 0 {
				head = p
			} else {
				*(*uintptr)(unsafe.Pointer(tail)) = p
			}
			tail = p
		}
		allocatorMu.Unlock()
		if !depotPut(i, head, tail, n) {
			t.Fatalf("bin %d: depot full", i)
		}

		r = append(r, head)
	}
	return r
}

// depotHeads returns the heads of the lists of bin i of the depot, oldest
// first.
func depotHeads(i int) (r []uintptr) {
	for _, l := range depot[i].lists {
		r = append(r, l.head)
	}
	return r
}

// TestDepotTrim checks that a trim frees, in each bin, as many lists as the bin
// held at the least since the last trim, oldest first, so that lists in use
// stay and lists no one takes are freed by the second trim, and that MemStat
// counts the slots in the depot as free, before and after a trim.
func TestDepotTrim(t *testing.T) {
	depotHold(t)
	depotDrain()
	defer depotDrain()

	base := MemStat().Allocs
	stat := func(when string) {
		t.Helper()
		if g := MemStat().Allocs; g != base {
			t.Fatalf("%s: MemStat().Allocs=%d, want %d", when, g, base)
		}
	}
	a, b := tcacheBinFor(1), tcacheBinFor(tcacheMaxSize)
	ha := depotFill(t, a, 5)
	hb := depotFill(t, b, 3)
	depotCheck(t)
	stat("filled")

	// A drained depot has its low marks at zero, so the first trim frees
	// nothing and sets them.
	depotTrim()
	depotCheck(t)
	if g, e := depotHeads(a), ha; !slices.Equal(g, e) {
		t.Fatalf("bin %d after the first trim: %#x, want %#x", a, g, e)
	}

	if g, e := depotHeads(b), hb; !slices.Equal(g, e) {
		t.Fatalf("bin %d after the first trim: %#x, want %#x", b, g, e)
	}

	stat("first trim")

	// Take two lists of a out and put them back. The three below them are
	// unused all interval, as are all of b.
	l1, l2 := depotGet(a), depotGet(a)
	depotPut(a, l2.head, depotTail(l2), l2.n)
	depotPut(a, l1.head, depotTail(l1), l1.n)
	depotTrim()
	depotCheck(t)
	if g, e := depotHeads(a), []uintptr{ha[3], ha[4]}; !slices.Equal(g, e) {
		t.Fatalf("bin %d after the second trim: %#x, want %#x", a, g, e)
	}

	if g := depotHeads(b); len(g) != 0 {
		t.Fatalf("bin %d after the second trim: %#x, want none", b, g)
	}

	stat("second trim")

	// Nothing used a since.
	depotTrim()
	if g := len(depotCheck(t)); g != 0 {
		t.Fatalf("%d slots in the depot after the third trim", g)
	}

	stat("third trim")
}

// depotTail returns the last slot of l.
func depotTail(l tcacheBin) (r uintptr) {
	r = l.head
	for j := 1; j < l.n; j++ {
		r = *(*uintptr)(unsafe.Pointer(r))
	}
	return r
}

// TestDepotTrimTimer checks that MemTrim empties the depot at once, and that
// the scheduled trims, with no other call into libc, leave a depot no one uses
// as it is after one interval and empty after two, and then schedule no more.
func TestDepotTrimTimer(t *testing.T) {
	tls := NewTLS()
	var ps []uintptr
	for n := 1; n <= tcacheMaxSize; n += 7 {
		ps = append(ps, Xmalloc(tls, Tsize_t(n)))
	}
	for _, p := range ps {
		Xfree(tls, p)
	}
	tls.Close()
	if depotBytes.Load() == 0 {
		t.Fatal("the depot is empty")
	}

	if err := MemTrim(); err != nil {
		t.Fatal(err)
	}

	if g := depotBytes.Load(); g != 0 {
		t.Fatalf("depotBytes=%d after MemTrim", g)
	}

	// The bubble below must schedule the trims itself, on its fake clock,
	// so let a trim scheduled earlier run first. With the depot empty, it
	// schedules no other.
	for deadline := time.Now().Add(3 * depotTrimInterval); depotTrimArmed.Load(); {
		if time.Now().After(deadline) {
			t.Fatal("a trim stays scheduled for an empty depot")
		}

		time.Sleep(depotTrimInterval / 10)
	}
	synctest.Test(t, func(t *testing.T) {
		depotFill(t, tcacheBinFor(1), 3)
		filled := depotBytes.Load()

		// MemTrim left the low marks at zero, so the first trim only
		// sets them.
		time.Sleep(depotTrimInterval + depotTrimInterval/2)
		if g := depotBytes.Load(); g != filled {
			t.Fatalf("depotBytes=%d after one interval, want %d", g, filled)
		}

		time.Sleep(depotTrimInterval)
		if g := depotBytes.Load(); g != 0 {
			t.Fatalf("depotBytes=%d after two intervals", g)
		}

		// A trim still scheduled when the bubble ends would never run,
		// and none would be scheduled after it.
		synctest.Wait()
		if depotTrimArmed.Load() {
			t.Fatal("a trim is scheduled for an empty depot")
		}
	})
}

// TestTcache checks the sizes, uniqueness, contents and alignment of blocks
// malloc, calloc and realloc return for sizes up to twice the largest cached
// one, freed through the same TLS, another TLS or none, and the bins and the
// depot after each step. To bound the memory it needs, it tries every size up
// to 2 KiB but above that only the slot sizes, the sizes one more and about one
// in 32 of the others.
func TestTcache(t *testing.T) {
	depotHold(t)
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
	// edge reports whether n is a slot size up to tcacheMaxSize or one more.
	edge := func(n uintptr) bool {
		return n <= tcacheMaxSize+1 && (memory.UsableSizeFor(int(n)) == int(n) || memory.UsableSizeFor(int(n)-1) == int(n)-1)
	}
	rng := rand.New(rand.NewSource(42))
	for round := 0; round < 4; round++ {
		for n := uintptr(0); n <= max; n++ {
			if n > 2<<10 && !edge(n) && rng.Intn(32) != 0 {
				continue
			}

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
		depotCheck(t)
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
		depotCheck(t)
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
// The goroutines replace their TLS now and then and malloc and free some blocks
// with no TLS, so that slots also pass through the depot, while another trims
// the depot and now and then drains it.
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
	done := make(chan struct{})
	trimmed := make(chan struct{})
	go func() {
		defer close(trimmed)

		for i := 0; ; i++ {
			select {
			case <-done:
				return
			default:
			}
			depotTrimMu.Lock()
			if i%16 == 15 {
				depotDrain()
			} else {
				depotTrim()
			}
			depotTrimMu.Unlock()
			time.Sleep(100 * time.Microsecond)
		}
	}()
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()

			tls := NewTLS()
			defer func() { tls.Close() }()

			rng := rand.New(rand.NewSource(int64(w)))
			out := chans[(w+1)%workers]
			in := chans[w]
			for i := 0; i < n; i++ {
				if i%500 == 499 {
					tls.Close()
					tls = NewTLS()
				}
				use := tls
				if rng.Intn(4) == 0 {
					use = nil
				}
				sz := int(unsafe.Sizeof(uintptr(0))) + rng.Intn(tcacheMaxSize+64)
				p := Xmalloc(use, Tsize_t(sz))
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
				Xfree(use, q)
			}
		}(w)
	}
	wg.Wait()
	close(done)
	<-trimmed
	depotHold(t)
	depotCheck(t)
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
