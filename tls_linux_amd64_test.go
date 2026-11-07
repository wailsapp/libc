// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package libc // import "modernc.org/libc"

import (
	"bufio"
	"bytes"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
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
	tls.sigHandlers[int32(unix.SIGUSR1)] = __ccgo_fp(func(tls *TLS, sig int32) {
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

// TestTLSAllocaAsm checks that TLSAllocaEntry/Exit free what was alloca'd in
// between. It also keeps both linked in for TestTLSStubsSplittable.
func TestTLSAllocaAsm(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	const big = allocaMaxBump + 1 // malloc'd in every build
	check := func(stack, allocas int) {
		t.Helper()
		if len(tls.allocaStack) != stack || len(tls.allocas) != allocas {
			t.Fatalf("allocaStack %d, allocas %d, expected %d, %d", len(tls.allocaStack), len(tls.allocas), stack, allocas)
		}
	}
	TLSAllocaEntry(tls)
	Xalloca(tls, big)
	p := Xalloca(tls, 16)
	TLSAllocaEntry(tls)
	Xalloca(tls, big)
	Xalloca(tls, big)
	q := Xalloca(tls, 32)
	outer, inner := 1, 2 // the big ones
	if !allocaBump {
		outer, inner = 2, 3 // all of them
	}
	check(2, outer+inner)
	TLSAllocaExit(tls)
	check(1, outer)
	if r := Xalloca(tls, 32); allocaBump && r != q {
		t.Fatalf("alloca after exit: %#x, expected %#x", r, q)
	}

	TLSAllocaExit(tls)
	check(0, 0)
	if r := Xalloca(tls, 16); allocaBump && r != p {
		t.Fatalf("alloca after exit: %#x, expected %#x", r, p)
	}
}

// TestTLSStubsSplittable checks, in go tool objdump output of a test
// binary, that the assembly TLS entry points start with the stack bound check
// branching to runtime.morestack, i.e. they are not NOSPLIT. Their ABI0
// callers then need only 8 bytes of stack for the call.
func TestTLSStubsSplittable(t *testing.T) {
	gocmd, err := exec.LookPath("go")
	if err != nil {
		t.Skip(err)
	}

	// The binary go test runs is stripped, link another one.
	bin := filepath.Join(t.TempDir(), "libc.test")
	if out, err := exec.Command(gocmd, "test", "-c", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	out, err := exec.Command(gocmd, "tool", "objdump", "-s", `^modernc\.org/libc\.TLS`, bin).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	type insn struct {
		addr uint64
		text string
	}
	fns := map[string][]insn{}
	var cur string
	re := regexp.MustCompile(`^TEXT \S+\.(TLS[^.(]+)(\.abi0)?\(SB\) (\S+)$`)
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "TEXT ") {
			cur = ""
			if m := re.FindStringSubmatch(line); m != nil && filepath.Base(m[3]) == "tls_linux_amd64.s" {
				cur = m[1]
				fns[cur] = nil
			}
			continue
		}

		// "  tls_linux_amd64.s:41\t0x999b40\t\t644c8b3425f8ffffff\tMOVQ FS:0xfffffff8, R14\t\t\t"
		var f []string
		for _, v := range strings.Split(line, "\t") {
			if v = strings.TrimSpace(v); v != "" {
				f = append(f, v)
			}
		}
		if cur == "" || len(f) != 4 {
			continue
		}

		addr, err := strconv.ParseUint(f[1], 0, 64)
		if err != nil {
			t.Fatalf("%q: %v", line, err)
		}

		fns[cur] = append(fns[cur], insn{addr, f[3]})
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}

	for _, nm := range []string{"TLSAlloc", "TLSFree", "TLSAllocaEntry", "TLSAllocaExit"} {
		code, ok := fns[nm]
		if !ok {
			t.Errorf("%s: not found in objdump output\n%s", nm, out)
			continue
		}

		if len(code) < 3 ||
			code[0].text != "MOVQ FS:0xfffffff8, R14" ||
			code[1].text != "CMPQ SP, 0x10(R14)" ||
			!strings.HasPrefix(code[2].text, "JBE ") {
			t.Errorf("%s: no split prologue\n%v", nm, code)
			continue
		}

		target, err := strconv.ParseUint(strings.TrimPrefix(code[2].text, "JBE "), 0, 64)
		if err != nil {
			t.Errorf("%s: %q: %v", nm, code[2].text, err)
			continue
		}

		morestack := false
		for _, v := range code {
			if v.addr == target && strings.HasPrefix(v.text, "CALL runtime.morestack") {
				morestack = true
			}
		}
		if !morestack {
			t.Errorf("%s: JBE %#x does not reach runtime.morestack\n%v", nm, target, code)
		}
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
