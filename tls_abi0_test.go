// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build (linux && (amd64 || arm64)) || (darwin && arm64)

package libc // import "modernc.org/libc"

import (
	"bufio"
	"bytes"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"unsafe"

	"modernc.org/libc/internal/abi0test"
)

// TestTLSAllocFreeAsm checks that TLSAlloc and TLSFree pass their arguments and
// result through: memory one allocates and frees is what Alloc then returns,
// and the other way around. The sizes stay small and the base allocation keeps
// the stack from becoming empty, so that neither TLS implementation gives
// memory back to malloc in between.
func TestTLSAllocFreeAsm(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	tls.Alloc(16)

	defer tls.Free(16)

	for _, n := range []int{0, 1, 16, 100, 1000} {
		p := TLSAlloc(tls, n)
		if n != 0 {
			*(*byte)(unsafe.Pointer(p + uintptr(n-1))) = 1
		}
		q := TLSAlloc(tls, 32)
		TLSFree(tls, 32)
		TLSFree(tls, n)
		if g := tls.Alloc(n); g != p {
			t.Fatalf("n=%d: Alloc after TLSAlloc and TLSFree: %#x, expected %#x", n, g, p)
		}

		if g := tls.Alloc(32); g != q {
			t.Fatalf("n=%d: Alloc(32) after TLSAlloc and TLSFree: %#x, expected %#x", n, g, q)
		}

		tls.Free(32)
		tls.Free(n)
		if g := TLSAlloc(tls, n); g != p {
			t.Fatalf("n=%d: TLSAlloc after Alloc and Free: %#x, expected %#x", n, g, p)
		}

		TLSFree(tls, n)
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
			if m := re.FindStringSubmatch(line); m != nil && filepath.Base(m[3]) == "tls_"+runtime.GOOS+"_"+runtime.GOARCH+".s" {
				cur = m[1]
				fns[cur] = nil
			}
			continue
		}

		// "  tls_linux_amd64.s:41\t0x999b40\t\t644c8b3425f8ffffff\tMOVQ FS:0xfffffff8, R14\t\t\t"
		// "  tls_linux_arm64.s:14\t0x4e7a00\t\tf9400b90\tMOVD 16(R28), R16\t\t\t"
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

	// The split prologue loads g.stackguard0 and branches to the call of
	// runtime.morestack when SP is at or below it. On arm64 that call comes
	// after the instruction saving LR in R3.
	var prologue [2]string
	var branch string
	switch runtime.GOARCH {
	case "amd64":
		prologue, branch = [2]string{"MOVQ FS:0xfffffff8, R14", "CMPQ SP, 0x10(R14)"}, "JBE "
	case "arm64":
		prologue, branch = [2]string{"MOVD 16(R28), R16", "CMP R16, RSP"}, "BLS "
	default:
		t.Fatal(runtime.GOARCH)
	}
	for _, nm := range []string{"TLSAlloc", "TLSFree", "TLSAllocaEntry", "TLSAllocaExit"} {
		code, ok := fns[nm]
		if !ok {
			t.Errorf("%s: not found in objdump output\n%s", nm, out)
			continue
		}

		if len(code) < 3 ||
			code[0].text != prologue[0] ||
			code[1].text != prologue[1] ||
			!strings.HasPrefix(code[2].text, branch) {
			t.Errorf("%s: no split prologue\n%v", nm, code)
			continue
		}

		// amd64 prints the target address, arm64 the offset in instructions,
		// "BLS 31(PC)".
		arg := strings.TrimPrefix(code[2].text, branch)
		var target uint64
		if s, ok := strings.CutSuffix(arg, "(PC)"); ok {
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil {
				t.Errorf("%s: %q: %v", nm, code[2].text, err)
				continue
			}

			target = uint64(int64(code[2].addr) + 4*n)
		} else if target, err = strconv.ParseUint(arg, 0, 64); err != nil {
			t.Errorf("%s: %q: %v", nm, code[2].text, err)
			continue
		}

		morestack := false
		for i, v := range code {
			if v.addr != target {
				continue
			}

			if runtime.GOARCH == "arm64" && v.text == "MOVD R30, R3" && i+1 < len(code) {
				v = code[i+1]
			}
			morestack = strings.HasPrefix(v.text, "CALL runtime.morestack")
		}
		if !morestack {
			t.Errorf("%s: %s does not reach runtime.morestack\n%v", nm, code[2].text, code)
		}
	}
}

// TestABI0Xalloca calls Xalloca through its ABI0 entry, as ABI0 code does for
// its allocs. On arm64 the entry exists only because tls_$GOOS_arm64.s refers
// to Xalloca.
func TestABI0Xalloca(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	TLSAllocaEntry(tls)
	p := abi0test.CallXalloca(uintptr(unsafe.Pointer(tls)), 100)
	if p == 0 {
		t.Fatal("alloca returned NULL")
	}

	for i := uintptr(0); i < 100; i++ {
		*(*byte)(unsafe.Pointer(p + i)) = byte(i)
	}

	TLSAllocaExit(tls)
	if r := abi0test.CallXalloca(uintptr(unsafe.Pointer(tls)), 100); allocaBump && r != p {
		t.Errorf("alloca after exit: %#x, expected %#x", r, p)
	}
}
