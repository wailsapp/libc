// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build netbsd || openbsd

package libc // import "modernc.org/libc"

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
	"modernc.org/libc/errno"
)

// The functions libquickjs needs on both NetBSD and OpenBSD. Where it matters,
// the expected results are those of the system's own libc, measured with a C
// program on NetBSD 10.1 and OpenBSD 8.0.

// cStrings returns a NULL terminated array of C strings in C heap.
func cStrings(t *testing.T, tls *TLS, s ...string) uintptr {
	p := cAlloc(t, tls, uintptr(len(s)+1)*unsafe.Sizeof(uintptr(0)))
	for i, v := range s {
		*(*uintptr)(unsafe.Pointer(p + uintptr(i)*unsafe.Sizeof(uintptr(0)))) = mustCString(v)
	}
	return p
}

func TestBuiltinCtzBSD(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	for _, v := range []struct {
		n uint32
		e int32
	}{{1, 0}, {8, 3}, {0x80000000, 31}, {0x00f0_0000, 20}} {
		if g := X__builtin_ctz(tls, v.n); g != v.e {
			t.Errorf("__builtin_ctz(%#x) = %d, want %d", v.n, g, v.e)
		}
	}
}

// TestFtwBSD walks the same trees as the C reference runs on OpenBSD 8.0 and
// NetBSD 10.1.
func TestFtwBSD(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	// What the C runs found, independent of the constants of ftw_bsd.go.
	follow, maxFDs := true, int32(64) // OpenBSD follows links below the root.
	if runtime.GOOS == "netbsd" {
		follow, maxFDs = false, 128
	}

	root := t.TempDir()
	t.Chdir(root)
	for _, d := range []string{"t/sub", "t/unread", "c/x"} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"t/f", "t/sub/g", "t/unread/h"} {
		if err := os.WriteFile(f, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, v := range [][2]string{{"sub", "t/link"}, {"nonexistent", "t/dangling"}, {"..", "c/x/loop"}} {
		if err := os.Symlink(v[0], v[1]); err != nil {
			t.Fatal(err)
		}
	}
	unreadable := os.Getuid() != 0
	if unreadable {
		if err := os.Chmod("t/unread", 0); err != nil {
			t.Fatal(err)
		}

		defer os.Chmod("t/unread", 0o755)
	}

	var visits []string
	stopAt := ""
	fn := cFunc(func(tls *TLS, path, st uintptr, flag int32) int32 {
		p := GoString(path)
		visits = append(visits, fmt.Sprintf("%s %d %o", p, flag, (*unix.Stat_t)(unsafe.Pointer(st)).Mode&unix.S_IFMT))
		if p == stopAt {
			return 42
		}

		return 0
	})
	walk := func(path string, nfds int32) (r, e int32, got []string) {
		visits = nil
		*(*int32)(unsafe.Pointer(tls.errnop)) = 0
		r = Xftw(tls, mustCString(path), fn, nfds)
		return r, tlsErrno(tls), visits
	}

	// The directory order of t's entries, which ftw follows.
	f, err := os.Open("t")
	if err != nil {
		t.Fatal(err)
	}

	entries, err := f.ReadDir(-1)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}

	for _, root := range []string{"t", "t/"} {
		want := []string{root + " 1 40000"}
		for _, e := range entries {
			switch p := "t/" + e.Name(); e.Name() {
			case "f":
				want = append(want, p+" 0 100000")
			case "link":
				if !follow {
					want = append(want, p+" 5 120000")
					break
				}

				fallthrough
			case "sub":
				want = append(want, p+" 1 40000", p+"/g 0 100000")
			case "unread":
				want = append(want, p+" 1 40000")
				if unreadable {
					want = append(want, p+" 2 40000")
				} else {
					want = append(want, p+"/h 0 100000")
				}
			case "dangling":
				if follow {
					want = append(want, p+" 4 120000")
				} else {
					want = append(want, p+" 5 120000")
				}
			}
		}
		r, _, got := walk(root, 10)
		if r != 0 || strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("ftw(%q) = %d, visited\n\t%s\nwant\n\t%s", root, r, strings.Join(got, "\n\t"), strings.Join(want, "\n\t"))
		}
	}

	stopAt = "t/sub"
	if r, _, got := walk("t", 10); r != 42 || got[len(got)-1] != "t/sub 1 40000" {
		t.Errorf("stop: ftw = %d, visited %q", r, got)
	}

	stopAt = ""
	type ftwCase struct {
		path       string
		nfds, r, e int32
		got        string
	}
	cycle := ftwCase{"c", 10, -1, errno.ELOOP, "c 1 40000|c/x 1 40000"}
	if !follow {
		cycle = ftwCase{"c", 10, 0, 0, "c 1 40000|c/x 1 40000|c/x/loop 5 120000"}
	}
	for _, v := range []ftwCase{
		cycle,
		{"missing", 10, 0, 0, "missing 4 0"},
		{"t/link", 10, 0, 0, "t/link 1 40000|t/link/g 0 100000"}, // a link at the root is followed
		{"t/dangling", 10, 0, 0, "t/dangling 4 120000"},
		{"t", 0, -1, errno.EINVAL, ""},
		{"t", -1, -1, errno.EINVAL, ""},
		{"t", maxFDs + 1, -1, errno.EINVAL, ""},
		{"t/f", maxFDs, 0, 0, "t/f 0 100000"},
		{"t/f", 10, 0, 0, "t/f 0 100000"},
	} {
		r, e, got := walk(v.path, v.nfds)
		if r != v.r || e != v.e || strings.Join(got, "|") != v.got {
			t.Errorf("ftw(%q, %d) = %d, errno %d, visited %q, want %d, %d, %q", v.path, v.nfds, r, e, strings.Join(got, "|"), v.r, v.e, v.got)
		}
	}
}

func TestSetuidSetgidDupBSD(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	if rc := Xsetuid(tls, uint32(os.Getuid())); rc != 0 {
		t.Errorf("setuid(getuid()) = %d, errno %d", rc, tlsErrno(tls))
	}

	if rc := Xsetgid(tls, uint32(os.Getgid())); rc != 0 {
		t.Errorf("setgid(getgid()) = %d, errno %d", rc, tlsErrno(tls))
	}

	if os.Getuid() != 0 {
		if rc := Xsetuid(tls, 0); rc != -1 || tlsErrno(tls) != errno.EPERM {
			t.Errorf("setuid(0) = %d, errno %d, want -1, EPERM", rc, tlsErrno(tls))
		}

		if rc := Xsetgid(tls, 0); rc != -1 || tlsErrno(tls) != errno.EPERM {
			t.Errorf("setgid(0) = %d, errno %d, want -1, EPERM", rc, tlsErrno(tls))
		}
	}

	fd := Xdup(tls, 1)
	if fd < 0 {
		t.Fatalf("dup(1) = %d, errno %d", fd, tlsErrno(tls))
	}

	if Xclose(tls, fd) != 0 {
		t.Errorf("close(dup(1)) failed")
	}

	if rc := Xdup(tls, -1); rc != -1 || tlsErrno(tls) != errno.EBADF {
		t.Errorf("dup(-1) = %d, errno %d, want -1, EBADF", rc, tlsErrno(tls))
	}
}

const execveTestEnv = "LIBC_TEST_EXECVE"

// TestExecveBSD runs the test binary again, which then replaces itself
// with /bin/sh using execve. A failed execve must return -1 with errno set.
func TestExecveBSD(t *testing.T) {
	if os.Getenv(execveTestEnv) != "" {
		tls := NewTLS()
		argv := cStrings(t, tls, "sh", "-c", `echo "$X"`)
		envp := cStrings(t, tls, "X=execve ok")
		if rc := Xexecve(tls, mustCString("/nonexistent"), argv, envp); rc != -1 || tlsErrno(tls) != errno.ENOENT {
			fmt.Printf("execve(/nonexistent) = %d, errno %d\n", rc, tlsErrno(tls))
			os.Exit(1)
		}

		Xexecve(tls, mustCString("/bin/sh"), argv, envp)
		fmt.Printf("execve(/bin/sh) returned, errno %d\n", tlsErrno(tls))
		os.Exit(1)
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestExecveBSD$")
	cmd.Env = append(os.Environ(), execveTestEnv+"=1")
	out, err := cmd.CombinedOutput()
	if err != nil || string(out) != "execve ok\n" {
		t.Fatalf("child: %v, output %q", err, out)
	}
}
