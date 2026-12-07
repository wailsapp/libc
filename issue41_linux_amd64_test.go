// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package libc // import "modernc.org/libc"

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
	"modernc.org/libc/sys/stat"
)

// TestIssue41 verifies that fstatat/stat/lstat on linux/amd64 do not invoke
// legacy SYS_stat (4) or SYS_lstat (6), which are blocked by Android seccomp
// filters, and preserve AT_SYMLINK_NOFOLLOW symlink semantics.
func TestIssue41(t *testing.T) {
	if os.Getenv("LIBC_ISSUE41_CHILD") == "1" {
		const (
			auditArchX86_64 = 0xc000003e
			nrStat          = 4
			nrLstat         = 6
			retAllow        = 0x7fff0000
			retKillProcess  = 0x80000000
		)
		prog := []unix.SockFilter{
			{Code: 0x20, K: 4},
			{Code: 0x15, Jt: 0, Jf: 4, K: auditArchX86_64},
			{Code: 0x20, K: 0},
			{Code: 0x15, Jt: 3, Jf: 0, K: nrStat},
			{Code: 0x15, Jt: 2, Jf: 0, K: nrLstat},
			{Code: 0x06, K: retAllow},
			{Code: 0x06, K: retAllow},
			{Code: 0x06, K: retKillProcess},
		}
		fprog := unix.SockFprog{Len: uint16(len(prog)), Filter: &prog[0]}
		// no_new_privs and a filter set by prctl apply only to the calling
		// thread. Keep this goroutine on that thread, or the libc calls below
		// can run unfiltered on another one and pass without the fix. The
		// thread is never unlocked, so it exits with the goroutine.
		runtime.LockOSThread()
		if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
			t.Fatalf("PR_SET_NO_NEW_PRIVS: %v", err)
		}
		if err := unix.Prctl(unix.PR_SET_SECCOMP, unix.SECCOMP_MODE_FILTER, uintptr(unsafe.Pointer(&fprog)), 0, 0); err != nil {
			t.Skipf("SECCOMP_MODE_FILTER unavailable: %v", err)
		}

		dir := t.TempDir()
		target := filepath.Join(dir, "target.txt")
		if err := os.WriteFile(target, []byte("ok"), 0o600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(dir, "link.txt")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}

		tls := NewTLS()
		defer tls.Close()

		cLink, err := CString(link)
		if err != nil {
			t.Fatal(err)
		}
		defer Xfree(tls, cLink)
		stBuf := Xmalloc(tls, uint64(unsafe.Sizeof(stat.Stat{})))
		defer Xfree(tls, stBuf)

		if rc := Xfstatat(tls, -100, cLink, stBuf, int32(AT_SYMLINK_NOFOLLOW)); rc != 0 {
			t.Fatalf("Xfstatat(AT_SYMLINK_NOFOLLOW) failed: rc=%d", rc)
		}
		if got := (*stat.Stat)(unsafe.Pointer(stBuf)).Fst_mode & 0o170000; got != 0o120000 {
			t.Fatalf("Xfstatat(AT_SYMLINK_NOFOLLOW) mode=%#o, want S_IFLNK (0120000)", got)
		}

		if rc := Xfstatat(tls, -100, cLink, stBuf, 0); rc != 0 {
			t.Fatalf("Xfstatat(0) failed: rc=%d", rc)
		}
		if got := (*stat.Stat)(unsafe.Pointer(stBuf)).Fst_mode & 0o170000; got != 0o100000 {
			t.Fatalf("Xfstatat(0) mode=%#o, want S_IFREG (0100000)", got)
		}

		if rc := Xlstat(tls, cLink, stBuf); rc != 0 {
			t.Fatalf("Xlstat failed: rc=%d", rc)
		}
		if got := (*stat.Stat)(unsafe.Pointer(stBuf)).Fst_mode & 0o170000; got != 0o120000 {
			t.Fatalf("Xlstat mode=%#o, want S_IFLNK (0120000)", got)
		}

		if rc := Xstat(tls, cLink, stBuf); rc != 0 {
			t.Fatalf("Xstat failed: rc=%d", rc)
		}
		if got := (*stat.Stat)(unsafe.Pointer(stBuf)).Fst_mode & 0o170000; got != 0o100000 {
			t.Fatalf("Xstat mode=%#o, want S_IFREG (0100000)", got)
		}
		return
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.v", "-test.run=^TestIssue41$")
	cmd.Env = append(os.Environ(), "LIBC_ISSUE41_CHILD=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
				t.Fatalf("child killed by signal %v (seccomp hit):\n%s", ws.Signal(), out)
			}
		}
		t.Fatalf("child failed: %v\n%s", err, out)
	}
	if strings.Contains(string(out), "--- SKIP: TestIssue41") {
		t.Skipf("child skipped:\n%s", out)
	}
}
