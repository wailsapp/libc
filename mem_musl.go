// Copyright 2023 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !libc.membrk && !libc.memgrind && linux && (amd64 || arm64 || loong64 || ppc64le || s390x || riscv64 || 386 || arm)

package libc // import "modernc.org/libc"

import (
	"math"
	mbits "math/bits"
	"unsafe"

	"modernc.org/memory"
)

const (
	// allocaBump selects the alloca(3) bump region, see allocaChunk.
	allocaBump = true
	isMemBrk   = false
)

// Each TLS caches free slots of up to tcacheMaxSize bytes, so that most mallocs
// and frees of small blocks take no lock. A slot freed through a TLS goes to
// its cache, whichever TLS allocated it. The cache has a bin for each size
// class of modernc.org/memory up to tcacheMaxSize, see tcacheClasses. A bin of
// slots of size s holds at most tcacheBinBytes/s of them. When it is empty,
// malloc takes half that many from the allocator at once, and when it is full,
// free gives back half. Close gives back all. Slots in caches count as
// allocated in MemStat.
//
// A TLS is not safe for concurrent use, so its cache needs no lock. Callers
// with no TLS of their own pass nil and use the allocator directly.
const (
	tcacheBinBytes = 4 << 10
	tcacheBins     = len(TLS{}.tcache)
	tcacheMaxSize  = 1 << 10
	mallocAlign    = 2 * unsafe.Sizeof(uintptr(0)) // as in modernc.org/memory
)

// tcacheClasses maps requests to bins. A request for 0 < n <= tcacheMaxSize
// bytes goes to bin i = bin[(n-1)/mallocAlign], which caches slots of size[i]
// bytes, at most max[i] of them. The sizes come from memory.UsableSizeFor, so
// size[i] is the size class modernc.org/memory serves the request from, and
// a slot whose usable size is size[i] goes back to bin i when freed.
//
// tcacheClasses is a variable with an initializer, not one filled by init, so
// that it is ready before any variable initializer of this package that calls
// malloc runs.
var tcacheClasses = newTcacheClasses()

type tcacheClassTable struct {
	bin  [tcacheMaxSize / mallocAlign]uint8
	size [tcacheBins]uint32
	max  [tcacheBins]uint32
}

func newTcacheClasses() (t tcacheClassTable) {
	n := 0
	for i := range t.bin {
		rq := (i + 1) * int(mallocAlign)
		s := memory.UsableSizeFor(rq)
		if s < rq || s > tcacheMaxSize {
			panic("internal error: unexpected size class")
		}

		if n == 0 || s != int(t.size[n-1]) {
			if n == tcacheBins {
				panic("internal error: more size classes than tcache bins")
			}

			t.size[n] = uint32(s)
			t.max[n] = uint32(tcacheBinBytes / s)
			n++
		}
		t.bin[i] = uint8(n - 1)
	}
	return t
}

// The masks in tcacheMalloc, tcacheRefill and tcacheFree are no-ops on valid
// indexes and spare the bounds checks.
const (
	tcacheBinMask   = tcacheBins - 1
	tcacheQuantMask = uintptr(len(tcacheClassTable{}.bin) - 1)
)

// tcacheMalloc returns a slot for 0 < n <= tcacheMaxSize bytes, or zero with
// errno set to ENOMEM.
func (tls *TLS) tcacheMalloc(n Tsize_t) (r uintptr) {
	i := int(tcacheClasses.bin[(uintptr(n)-1)/mallocAlign&tcacheQuantMask]) & tcacheBinMask
	b := &tls.tcache[i]
	if r = b.head; r != 0 {
		b.head = *(*uintptr)(unsafe.Pointer(r))
		b.n--
		return r
	}

	if r = tls.tcacheRefill(b, i); r == 0 {
		tls.setErrno(ENOMEM)
	}
	return r
}

// tcacheRefill returns a new slot for bin i and puts up to half the capacity
// of b, which is bin i and empty, more into b. It returns zero if the
// allocator is out of memory.
func (tls *TLS) tcacheRefill(b *tcacheBin, i int) (r uintptr) {
	allocatorMu.Lock()

	defer allocatorMu.Unlock()

	size := int(tcacheClasses.size[i&tcacheBinMask])
	r, err := allocator.UintptrMalloc(size)
	if err != nil {
		return 0
	}

	// Link the slots in the order the allocator hands them out, which is
	// the order they then come out of b.
	var tail uintptr
	for n := int(tcacheClasses.max[i&tcacheBinMask]) / 2; b.n < n; b.n++ {
		p, err := allocator.UintptrMalloc(size)
		if err != nil {
			break
		}

		if tail == 0 {
			b.head = p
		} else {
			*(*uintptr)(unsafe.Pointer(tail)) = p
		}
		tail = p
	}
	if tail != 0 {
		*(*uintptr)(unsafe.Pointer(tail)) = 0
	}
	return r
}

// tcacheFree puts p, a slot of us bytes, into the cache of tls if us is the
// slot size of a bin and reports whether it did. Every usable size up to
// tcacheMaxSize is one, the check guards the cache against a
// modernc.org/memory for which that does not hold.
func (tls *TLS) tcacheFree(p uintptr, us int) bool {
	if us > tcacheMaxSize {
		return false
	}

	i := int(tcacheClasses.bin[uintptr(us-1)/mallocAlign&tcacheQuantMask]) & tcacheBinMask
	if int(tcacheClasses.size[i]) != us {
		return false
	}

	b := &tls.tcache[i]
	if b.n == int(tcacheClasses.max[i]) {
		tls.tcacheFlush(b, b.n/2)
	}
	*(*uintptr)(unsafe.Pointer(p)) = b.head
	b.head = p
	b.n++
	return true
}

// tcacheFlush gives n slots from b back to the allocator.
func (tls *TLS) tcacheFlush(b *tcacheBin, n int) {
	allocatorMu.Lock()

	defer allocatorMu.Unlock()

	for ; n != 0; n-- {
		p := b.head
		b.head = *(*uintptr)(unsafe.Pointer(p))
		b.n--
		allocator.UintptrFree(p)
	}
}

// tcacheFlushAll gives every slot in the cache of tls back to the allocator.
func (tls *TLS) tcacheFlushAll() {
	for i := range tls.tcache {
		if b := &tls.tcache[i]; b.n != 0 {
			tls.tcacheFlush(b, b.n)
		}
	}
}

func Xmalloc(tls *TLS, n Tsize_t) (r uintptr) {
	if __ccgo_strace {
		trc("tls=%v n=%v, (%v:)", tls, n, origin(2))
		defer func() { trc("-> %v", r) }()
	}
	if n == 0 {
		// malloc(0) should return unique pointers
		// (often expected and gnulib replaces malloc if malloc(0) returns 0)
		n = 1
	}
	if n <= tcacheMaxSize && tls != nil {
		return tls.tcacheMalloc(n)
	}

	if n > math.MaxInt {
		tls.setErrno(ENOMEM)
		return 0
	}

	allocatorMu.Lock()

	defer allocatorMu.Unlock()

	var err error
	if r, err = allocator.UintptrMalloc(int(n)); err != nil {
		r = 0
		tls.setErrno(ENOMEM)
	}
	return r
}

func Xcalloc(tls *TLS, m Tsize_t, n Tsize_t) (r uintptr) {
	if __ccgo_strace {
		trc("tls=%v m=%v n=%v, (%v:)", tls, m, n, origin(2))
		defer func() { trc("-> %v", r) }()
	}
	hi, rq := mbits.Mul(uint(m), uint(n))
	if hi != 0 || rq > math.MaxInt {
		tls.setErrno(ENOMEM)
		return 0
	}

	if rq == 0 {
		rq = 1
	}
	if rq <= tcacheMaxSize && tls != nil {
		if r = tls.tcacheMalloc(Tsize_t(rq)); r != 0 {
			clear((*RawMem)(unsafe.Pointer(r))[:rq:rq])
		}
		return r
	}

	allocatorMu.Lock()

	defer allocatorMu.Unlock()

	var err error
	if r, err = allocator.UintptrCalloc(int(rq)); err != nil {
		r = 0
		tls.setErrno(ENOMEM)
	}
	return r
}

func Xrealloc(tls *TLS, p uintptr, n Tsize_t) (r uintptr) {
	if __ccgo_strace {
		trc("tls=%v p=%v n=%v, (%v:)", tls, p, n, origin(2))
		defer func() { trc("-> %v", r) }()
	}
	// This is what memory.UintptrRealloc does, but through Xmalloc and
	// Xfree, so that it takes no lock when the block already fits and uses
	// the cache of tls when it does not.
	switch {
	case p == 0:
		return Xmalloc(tls, n)
	case n == 0:
		Xfree(tls, p)
		return 0
	}

	// The slot of a live block does not change size, so its usable size
	// can be read without the lock, as Xfree does.
	us := memory.UintptrUsableSize(p)
	if uint64(us) >= uint64(n) {
		return p
	}

	if r = Xmalloc(tls, n); r == 0 {
		return 0
	}

	copy((*RawMem)(unsafe.Pointer(r))[:us:us], (*RawMem)(unsafe.Pointer(p))[:us:us])
	Xfree(tls, p)
	return r
}

func Xfree(tls *TLS, p uintptr) {
	if __ccgo_strace {
		trc("tls=%v p=%v, (%v:)", tls, p, origin(2))
	}
	if p == 0 || tls != nil && tls.tcacheFree(p, memory.UintptrUsableSize(p)) {
		return
	}

	allocatorMu.Lock()

	defer allocatorMu.Unlock()

	allocator.UintptrFree(p)
}

func Xmalloc_usable_size(tls *TLS, p uintptr) (r Tsize_t) {
	if __ccgo_strace {
		trc("tls=%v p=%v, (%v:)", tls, p, origin(2))
		defer func() { trc("-> %v", r) }()
	}
	// The slot of a live block does not change size, so this needs no
	// lock.
	return Tsize_t(memory.UintptrUsableSize(p))
}

func MemAudit() (r []*MemAuditError) {
	return nil
}

func UsableSize(p uintptr) Tsize_t {
	return Tsize_t(memory.UintptrUsableSize(p))
}

type MemAllocatorStat struct {
	Allocs int
	Bytes  int
	Mmaps  int
}

// MemStat returns the global memory allocator statistics.
// should be compiled with the memory.counters build tag for the data to be available.
func MemStat() MemAllocatorStat {
	allocatorMu.Lock()
	defer allocatorMu.Unlock()

	return MemAllocatorStat{
		Allocs: allocator.Allocs,
		Bytes:  allocator.Bytes,
		Mmaps:  allocator.Mmaps,
	}
}

// MemAuditStart locks the memory allocator, initializes and enables memory
// auditing. Finaly it unlocks the memory allocator.
//
// Some memory handling errors, like double free or freeing of unallocated
// memory, will panic when memory auditing is enabled.
//
// This memory auditing functionality has to be enabled using the libc.memgrind
// build tag.
//
// It is intended only for debug/test builds. It slows down memory allocation
// routines and it has additional memory costs.
func MemAuditStart() {}

// MemAuditReport locks the memory allocator, reports memory leaks, if any.
// Finally it disables memory auditing and unlocks the memory allocator.
//
// This memory auditing functionality has to be enabled using the libc.memgrind
// build tag.
//
// It is intended only for debug/test builds. It slows down memory allocation
// routines and it has additional memory costs.
func MemAuditReport() error { return nil }
