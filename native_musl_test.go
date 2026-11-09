// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux && (amd64 || arm64 || loong64 || ppc64le || s390x || riscv64 || 386 || arm)

package libc // import "modernc.org/libc"

import (
	"bytes"
	"fmt"
	"math"
	"math/rand"
	"os"
	"strconv"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
)

func TestNativeMuslEquivalence(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	const bufSize = 4096
	p := Xmalloc(tls, bufSize)
	q := Xmalloc(tls, bufSize)
	scratch := Xmalloc(tls, bufSize)
	defer Xfree(tls, p)
	defer Xfree(tls, q)
	defer Xfree(tls, scratch)
	pb := unsafe.Slice((*byte)(unsafe.Pointer(p)), bufSize)
	qb := unsafe.Slice((*byte)(unsafe.Pointer(q)), bufSize)
	sb := unsafe.Slice((*byte)(unsafe.Pointer(scratch)), bufSize)

	sign := func(x int32) int32 {
		switch {
		case x < 0:
			return -1
		case x > 0:
			return 1
		}
		return 0
	}

	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 10000; i++ {
		rng.Read(pb)
		n := Tsize_t(rng.Intn(200))
		off := uintptr(rng.Intn(16))
		off2 := uintptr(rng.Intn(16))

		// memcpy
		copy(qb, pb)
		copy(sb, pb)
		Xmemcpy(tls, q+off, q+256+off2, n)
		___musl_memcpy(tls, scratch+off, scratch+256+off2, n)
		if !bytes.Equal(qb, sb) {
			t.Fatalf("memcpy mismatch: n=%d off=%d off2=%d", n, off, off2)
		}

		// memmove, including overlap
		delta := uintptr(rng.Intn(64))
		copy(qb, pb)
		copy(sb, pb)
		Xmemmove(tls, q+128+off, q+128+off+delta, n)
		___musl_memmove(tls, scratch+128+off, scratch+128+off+delta, n)
		if !bytes.Equal(qb, sb) {
			t.Fatalf("memmove fwd mismatch: n=%d off=%d delta=%d", n, off, delta)
		}
		copy(qb, pb)
		copy(sb, pb)
		Xmemmove(tls, q+128+off+delta, q+128+off, n)
		___musl_memmove(tls, scratch+128+off+delta, scratch+128+off, n)
		if !bytes.Equal(qb, sb) {
			t.Fatalf("memmove bwd mismatch: n=%d off=%d delta=%d", n, off, delta)
		}

		// memset, with sizes large enough to reach the doubling path
		nbig := Tsize_t(rng.Intn(bufSize - 16))
		c := int32(rng.Intn(256))
		copy(qb, pb)
		copy(sb, pb)
		Xmemset(tls, q+off, c, nbig)
		___musl_memset(tls, scratch+off, c, nbig)
		if !bytes.Equal(qb, sb) {
			t.Fatalf("memset mismatch: n=%d off=%d c=%d", nbig, off, c)
		}

		// memcmp: mostly-equal buffers with an occasional planted difference
		copy(qb, pb)
		if rng.Intn(2) == 0 && nbig > 0 {
			qb[off+uintptr(rng.Intn(int(nbig)))] ^= byte(1 + rng.Intn(255))
		}
		want := ___musl_memcmp(tls, p+off, q+off, nbig)
		if got := Xmemcmp(tls, p+off, q+off, nbig); sign(got) != sign(want) {
			t.Fatalf("memcmp sign mismatch: n=%d off=%d got=%d want=%d", nbig, off, got, want)
		}

		// strcspn
		sLen := rng.Intn(100)
		for j := 0; j < sLen; j++ {
			qb[uintptr(j)+off] = byte(1 + rng.Intn(255))
		}
		qb[uintptr(sLen)+off] = 0
		cLen := rng.Intn(5)
		for j := 0; j < cLen; j++ {
			qb[256+uintptr(j)] = byte(1 + rng.Intn(255))
		}
		qb[256+uintptr(cLen)] = 0
		if got, want := Xstrcspn(tls, q+off, q+256), ___musl_strcspn(tls, q+off, q+256); got != want {
			t.Fatalf("strcspn mismatch: got=%d want=%d", got, want)
		}
	}

	// qsort: a total order on the whole element, so that both sorts agree
	// on the result whatever their stability.
	for _, width := range []int{1, 4, 12, 64} {
		for _, nel := range []int{0, 1, 2, 10, 60} {
			rng.Read(pb[:nel*width])
			copy(qb, pb)
			copy(sb, pb)
			cmp := qsortFuncPtr(qsortCmpBytes(width))
			Xqsort(tls, q, Tsize_t(nel), Tsize_t(width), cmp)
			___musl_qsort(tls, scratch, Tsize_t(nel), Tsize_t(width), cmp)
			if !bytes.Equal(qb[:nel*width], sb[:nel*width]) {
				t.Fatalf("qsort mismatch: width=%d nel=%d", width, nel)
			}
		}
	}

	for _, x := range []float64{0, math.Copysign(0, -1), 1.5, -1.5, math.Inf(1), math.Inf(-1), math.MaxFloat64, -math.SmallestNonzeroFloat64} {
		if got, want := Xfabs(tls, x), ___musl_fabs(tls, x); got != want {
			t.Fatalf("fabs(%g): got=%g want=%g", x, got, want)
		}
	}
	if got := Xfabs(tls, math.NaN()); !math.IsNaN(got) {
		t.Fatalf("fabs(NaN) = %g", got)
	}
}

// TestNativeMuslSqrt checks that the native sqrt and sqrtf return the bits the
// translated musl originals return, NaNs and their payloads included.
func TestNativeMuslSqrt(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	check := func(x float64) {
		t.Helper()
		if g, e := math.Float64bits(Xsqrt(tls, x)), math.Float64bits(___musl_sqrt(tls, x)); g != e {
			t.Fatalf("sqrt(%#016x): got %#016x, expected %#016x", math.Float64bits(x), g, e)
		}
	}
	checkf := func(x float32) {
		t.Helper()
		if g, e := math.Float32bits(Xsqrtf(tls, x)), math.Float32bits(___musl_sqrtf(tls, x)); g != e {
			t.Fatalf("sqrtf(%#08x): got %#08x, expected %#08x", math.Float32bits(x), g, e)
		}
	}
	for _, v := range []uint64{
		0, 1 << 63, // ±0
		0x7ff0000000000000, 0xfff0000000000000, // ±Inf
		0x7ff8000000000000, 0xfff8000000000000, 0x7ff8000000000123, 0xfffc000000000456, // quiet NaNs
		0x7ff0000000000001, 0xfff0000000000001, 0x7ff4000000000000, // signaling NaNs
		0x7fffffffffffffff, 0xffffffffffffffff,
		1, 0x000fffffffffffff, 0x8000000000000001, // subnormals
		0x0010000000000000, 0x7fefffffffffffff, // the extreme normals
		0x3ff0000000000000, 0xbff0000000000000, 0x4000000000000000, 0x4010000000000000, // 1, -1, 2, 4
	} {
		check(math.Float64frombits(v))
	}
	for _, v := range []uint32{
		0, 1 << 31, 0x7f800000, 0xff800000,
		0x7fc00000, 0xffc00000, 0x7fc00123, 0xffe00456,
		0x7f800001, 0xff800001, 0x7fa00000,
		0x7fffffff, 0xffffffff,
		1, 0x007fffff, 0x80000001,
		0x00800000, 0x7f7fffff,
		0x3f800000, 0xbf800000, 0x40000000, 0x40800000,
	} {
		checkf(math.Float32frombits(v))
	}

	rng := rand.New(rand.NewSource(1))
	n := 1000000
	if testing.Short() {
		n = 100000
	}
	for range n {
		u := rng.Uint64()
		check(math.Float64frombits(u))                       // anything, mostly normals of either sign
		check(math.Float64frombits(u & (1<<52 - 1)))         // a subnormal
		check(math.Float64frombits(u&(1<<52-1) | 0x7ff<<52)) // Inf or a NaN with a random payload
		k := float64(u >> 38)                                // squares are exact, their neighbours round
		check(k * k)
		check(math.Nextafter(k*k, 0))
		check(math.Nextafter(k*k, math.Inf(1)))

		w := uint32(u)
		checkf(math.Float32frombits(w))
		checkf(math.Float32frombits(w & (1<<23 - 1)))
		checkf(math.Float32frombits(w&(1<<23-1) | 0xff<<23))
		kf := float32(w >> 20)
		checkf(kf * kf)
		checkf(math.Nextafter32(kf*kf, 0))
		checkf(math.Nextafter32(kf*kf, float32(math.Inf(1))))
	}
}

// TestNativeMuslFma checks that the native fma returns the bits the translated
// musl original returns, NaNs, signed zeros, overflow, cancellation and
// subnormal results included. Both return x*y + z for NaN operands. When two
// NaNs meet in the multiplication or in the addition, IEEE 754 leaves open
// which payload survives, and in both versions it depends on the operand order
// the Go compiler picks, which differs between them on some targets. There
// both results need only be NaNs.
func TestNativeMuslFma(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	check := func(x, y, z float64) {
		t.Helper()
		g, e := Xfma(tls, x, y, z), ___musl_fma(tls, x, y, z)
		if (math.IsNaN(x) && math.IsNaN(y) || math.IsNaN(float64(x*y)) && math.IsNaN(z)) && math.IsNaN(g) && math.IsNaN(e) {
			return
		}

		if g, e := math.Float64bits(g), math.Float64bits(e); g != e {
			t.Fatalf("fma(%#016x, %#016x, %#016x): got %#016x, expected %#016x",
				math.Float64bits(x), math.Float64bits(y), math.Float64bits(z), g, e)
		}
	}
	var special []float64
	for _, v := range []uint64{
		0, 1 << 63, // ±0
		0x7ff0000000000000, 0xfff0000000000000, // ±Inf
		0x7ff8000000000000, 0xfff8000000000123, 0x7ff0000000000001, // NaNs, one signaling
		1, 0x800fffffffffffff, // subnormals
		0x0010000000000000, 0x7fefffffffffffff, 0xffefffffffffffff, // extreme normals
		0x3ff0000000000000, 0xbff0000000000000, 0x3ff0000000000001, 0x3fefffffffffffff, // ±1 and its neighbours
		0x5fe0000000000000, 0x2000000000000000, // 2^511, 2^-511
	} {
		special = append(special, math.Float64frombits(v))
	}
	for _, x := range special {
		for _, y := range special {
			for _, z := range special {
				check(x, y, z)
			}
		}
	}

	rng := rand.New(rand.NewSource(1))
	// num returns a random double with an exponent in [lo, hi] and either sign.
	num := func(lo, hi int) float64 {
		return math.Ldexp(1+rng.Float64(), lo+rng.Intn(hi-lo+1)) * float64(1-2*rng.Intn(2))
	}
	n := 300000
	if testing.Short() {
		n = 30000
	}
	for range n {
		check(math.Float64frombits(rng.Uint64()), math.Float64frombits(rng.Uint64()), math.Float64frombits(rng.Uint64()))

		x, y := num(-60, 60), num(-60, 60)
		p := float64(x * y)
		check(x, y, num(-130, 130))
		check(x, y, -p)                    // the rounding error of the product, exactly
		check(x, y, -p*(1+0x1p-52))        // cancellation leaving a few bits
		check(x, y, math.Nextafter(-p, 0)) // cancellation, the other side
		check(x, y, math.Ldexp(p, -54))    // half an ulp of the product, ties
		check(x, y, math.Ldexp(p, -53-rng.Intn(20)))
		check(num(500, 520), num(500, 520), num(1000, 1023))       // overflow
		check(num(-540, -520), num(-540, -520), num(-1074, -1022)) // subnormal results
		check(num(-540, -520), num(-540, -520), 0)                 // underflow, signed zero
		check(num(-540, -520), num(-540, -520), math.Copysign(0, -1))
	}
}

// TestNativeMuslStrcspnShort checks strcspn against the translated musl original
// for reject sets of up to four bytes, the one and two byte ones taking the
// word-at-a-time path. Small alphabets make matches likely at every offset,
// alignment and position in a word, and produce sets with repeated bytes.
func TestNativeMuslStrcspnShort(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	const bufSize = 512
	s := Xmalloc(tls, bufSize)
	c := Xmalloc(tls, 8)
	defer Xfree(tls, s)
	defer Xfree(tls, c)
	sb := unsafe.Slice((*byte)(unsafe.Pointer(s)), bufSize)
	cb := unsafe.Slice((*byte)(unsafe.Pointer(c)), 8)
	rng := rand.New(rand.NewSource(1))
	for _, alphabet := range []string{"ab", "abc\x80\xff", "aA", "\x01\x7f\x80\xfe\xff"} {
		for range 20000 {
			off := rng.Intn(16)
			n := rng.Intn(100)
			for i := range n {
				sb[off+i] = alphabet[rng.Intn(len(alphabet))]
				if rng.Intn(4) == 0 {
					sb[off+i] = byte(1 + rng.Intn(255))
				}
			}
			sb[off+n] = 0
			nc := rng.Intn(5)
			for i := range nc {
				cb[i] = alphabet[rng.Intn(len(alphabet))]
			}
			cb[nc] = 0
			if g, e := Xstrcspn(tls, s+uintptr(off), c), ___musl_strcspn(tls, s+uintptr(off), c); g != e {
				t.Fatalf("strcspn(%q, %q): got %d, expected %d", sb[off:off+n], cb[:nc], g, e)
			}
		}
	}
}

// TestNativeMuslStrcspnGuardPage checks that strcspn with one and two byte
// reject sets does not read past the page holding the terminating NUL: the
// NUL is the last byte before a PROT_NONE guard page.
func TestNativeMuslStrcspnGuardPage(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	pg := os.Getpagesize()
	mem, err := unix.Mmap(-1, 0, 2*pg, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_ANON|unix.MAP_PRIVATE)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Munmap(mem)
	if err := unix.Mprotect(mem[pg:], unix.PROT_NONE); err != nil {
		t.Fatal(err)
	}

	for i := 0; i < pg-1; i++ {
		mem[i] = 'x'
	}
	mem[pg-1] = 0
	c := Xmalloc(tls, 3)
	defer Xfree(tls, c)
	end := uintptr(unsafe.Pointer(&mem[0])) + uintptr(pg)
	for _, set := range []string{"y", "yz", "\x80"} {
		copy(unsafe.Slice((*byte)(unsafe.Pointer(c)), 3), set+"\x00")
		for n := 0; n < 70; n++ {
			if g := Xstrcspn(tls, end-uintptr(n)-1, c); g != Tsize_t(n) {
				t.Fatalf("strcspn(%d x's, %q): got %d", n, set, g)
			}
		}
	}
}

func TestNativeMuslSignalChecks(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	tls.pendingSignals = make(chan os.Signal, 1)
	tls.checkSignals = true
	tls.sigHandlers[int32(unix.SIGUSR1)] = SIG_IGN
	check := func(name string, f func()) {
		t.Helper()
		tls.pendingSignals <- unix.SIGUSR1
		f()
		if got := len(tls.pendingSignals); got != 0 {
			t.Errorf("%s left %d pending signal(s)", name, got)
		}
	}

	check("fabs", func() { Xfabs(tls, -1) })

	s := Xmalloc(tls, 4)
	c := Xmalloc(tls, 2)
	defer Xfree(tls, s)
	defer Xfree(tls, c)
	copy(unsafe.Slice((*byte)(unsafe.Pointer(s)), 4), "abc\x00")
	copy(unsafe.Slice((*byte)(unsafe.Pointer(c)), 2), "x\x00")
	check("strcspn", func() { Xstrcspn(tls, s, c) })
	c3 := Xmalloc(tls, 4)
	defer Xfree(tls, c3)
	copy(unsafe.Slice((*byte)(unsafe.Pointer(c3)), 4), "xyz\x00")
	check("strcspn, three bytes", func() { Xstrcspn(tls, s, c3) })
}

var benchSizes = []int{8, 32, 512, 4096, 65536}

func benchBufs(b *testing.B, tls *TLS, size int) (p, q uintptr) {
	p = Xmalloc(tls, Tsize_t(size))
	q = Xmalloc(tls, Tsize_t(size))
	rng := rand.New(rand.NewSource(1))
	rng.Read(unsafe.Slice((*byte)(unsafe.Pointer(p)), size))
	b.Cleanup(func() {
		Xfree(tls, p)
		Xfree(tls, q)
	})
	return p, q
}

func BenchmarkXmemcpy(b *testing.B) {
	tls := NewTLS()
	defer tls.Close()
	for _, impl := range []struct {
		name string
		f    func(*TLS, uintptr, uintptr, Tsize_t) uintptr
	}{
		{"native", Xmemcpy},
		{"musl", ___musl_memcpy},
	} {
		b.Run(impl.name, func(b *testing.B) {
			for _, size := range benchSizes {
				b.Run(fmtSize(size), func(b *testing.B) {
					p, q := benchBufs(b, tls, size)
					b.SetBytes(int64(size))
					for i := 0; i < b.N; i++ {
						impl.f(tls, q, p, Tsize_t(size))
					}
				})
			}
		})
	}
}

func BenchmarkXmemset(b *testing.B) {
	tls := NewTLS()
	defer tls.Close()
	for _, impl := range []struct {
		name string
		f    func(*TLS, uintptr, int32, Tsize_t) uintptr
	}{
		{"native", Xmemset},
		{"musl", ___musl_memset},
	} {
		b.Run(impl.name, func(b *testing.B) {
			for _, c := range []int32{0, 'x'} {
				name := "zero"
				if c != 0 {
					name = "nonzero"
				}
				b.Run(name, func(b *testing.B) {
					for _, size := range benchSizes {
						b.Run(fmtSize(size), func(b *testing.B) {
							p, _ := benchBufs(b, tls, size)
							b.SetBytes(int64(size))
							for i := 0; i < b.N; i++ {
								impl.f(tls, p, c, Tsize_t(size))
							}
						})
					}
				})
			}
		})
	}
}

func BenchmarkXmemcmp(b *testing.B) {
	tls := NewTLS()
	defer tls.Close()
	for _, impl := range []struct {
		name string
		f    func(*TLS, uintptr, uintptr, Tsize_t) int32
	}{
		{"native", Xmemcmp},
		{"musl", ___musl_memcmp},
	} {
		b.Run(impl.name, func(b *testing.B) {
			for _, scenario := range []string{"eq", "diffmid"} {
				b.Run(scenario, func(b *testing.B) {
					for _, size := range benchSizes {
						b.Run(fmtSize(size), func(b *testing.B) {
							p, q := benchBufs(b, tls, size)
							Xmemcpy(tls, q, p, Tsize_t(size))
							if scenario == "diffmid" {
								qb := unsafe.Slice((*byte)(unsafe.Pointer(q)), size)
								qb[size/2] ^= 0xff
							}
							b.SetBytes(int64(size))
							var sink int32
							for i := 0; i < b.N; i++ {
								sink += impl.f(tls, p, q, Tsize_t(size))
							}
							_ = sink
						})
					}
				})
			}
		})
	}
}

func BenchmarkXfabs(b *testing.B) {
	tls := NewTLS()
	defer tls.Close()
	for _, impl := range []struct {
		name string
		f    func(*TLS, float64) float64
	}{
		{"native", Xfabs},
		{"musl", ___musl_fabs},
	} {
		b.Run(impl.name, func(b *testing.B) {
			var sink float64
			for i := 0; i < b.N; i++ {
				sink += impl.f(tls, -1.5)
			}
			_ = sink
		})
	}
}

func BenchmarkXfma(b *testing.B) {
	tls := NewTLS()
	defer tls.Close()
	for _, impl := range []struct {
		name string
		f    func(*TLS, float64, float64, float64) float64
	}{
		{"native", Xfma},
		{"musl", ___musl_fma},
	} {
		b.Run(impl.name, func(b *testing.B) {
			var sink float64
			for i := 0; i < b.N; i++ {
				sink += impl.f(tls, float64(i), 1.0000001, 0.5)
			}
			_ = sink
		})
	}
}

func BenchmarkXsqrt(b *testing.B) {
	tls := NewTLS()
	defer tls.Close()
	for _, impl := range []struct {
		name string
		f    func(*TLS, float64) float64
	}{
		{"native", Xsqrt},
		{"musl", ___musl_sqrt},
	} {
		b.Run(impl.name, func(b *testing.B) {
			var sink float64
			for i := 0; i < b.N; i++ {
				sink += impl.f(tls, float64(i))
			}
			_ = sink
		})
	}
}

func BenchmarkXsqrtf(b *testing.B) {
	tls := NewTLS()
	defer tls.Close()
	for _, impl := range []struct {
		name string
		f    func(*TLS, float32) float32
	}{
		{"native", Xsqrtf},
		{"musl", ___musl_sqrtf},
	} {
		b.Run(impl.name, func(b *testing.B) {
			var sink float32
			for i := 0; i < b.N; i++ {
				sink += impl.f(tls, float32(i))
			}
			_ = sink
		})
	}
}

func BenchmarkXstrcspn(b *testing.B) {
	tls := NewTLS()
	defer tls.Close()
	// JSON-ish workload: a run of ordinary characters terminated by a
	// quote, scanned for the usual string-terminator set.
	s := Xmalloc(tls, 256)
	c := Xmalloc(tls, 8)
	defer Xfree(tls, s)
	defer Xfree(tls, c)
	sb := unsafe.Slice((*byte)(unsafe.Pointer(s)), 256)
	for i := range sb {
		sb[i] = 'a'
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(c)), 3), "\"\\\x00")
	for _, impl := range []struct {
		name string
		f    func(*TLS, uintptr, uintptr) Tsize_t
	}{
		{"native", Xstrcspn},
		{"musl", ___musl_strcspn},
	} {
		b.Run(impl.name, func(b *testing.B) {
			for _, size := range []int{7, 40, 200} {
				b.Run(fmtSize(size), func(b *testing.B) {
					sb[size] = '"'
					b.SetBytes(int64(size))
					var sink Tsize_t
					for i := 0; i < b.N; i++ {
						sink += impl.f(tls, s, c)
					}
					_ = sink
					sb[size] = 'a'
				})
			}
		})
	}
}

func BenchmarkXqsort(b *testing.B) {
	tls := NewTLS()
	defer tls.Close()
	for _, impl := range []struct {
		name string
		f    func(*TLS, uintptr, Tsize_t, Tsize_t, Tcmpfun)
	}{
		{"native", Xqsort},
		{"musl", ___musl_qsort},
	} {
		b.Run(impl.name, func(b *testing.B) {
			for _, width := range []int{4, 16, 64} {
				for _, nel := range []int{100, 10000} {
					b.Run(fmt.Sprintf("width%d/nel%d", width, nel), func(b *testing.B) {
						p, q := benchBufs(b, tls, nel*width)
						cmp := qsortFuncPtr(qsortCmpInt32)
						for i := 0; i < b.N; i++ {
							Xmemcpy(tls, q, p, Tsize_t(nel*width))
							impl.f(tls, q, Tsize_t(nel), Tsize_t(width), cmp)
						}
					})
				}
			}
		})
	}
}

func fmtSize(n int) string {
	switch {
	case n >= 1<<20 && n%(1<<20) == 0:
		return strconv.Itoa(n>>20) + "M"
	case n >= 1<<10 && n%(1<<10) == 0:
		return strconv.Itoa(n>>10) + "K"
	}
	return strconv.Itoa(n)
}
