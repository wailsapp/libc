// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build darwin || freebsd || illumos || netbsd || openbsd

package libc // import "modernc.org/libc"

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	gotime "time"
	"unsafe"

	"golang.org/x/sys/unix"
	"modernc.org/libc/errno"
	"modernc.org/libc/fcntl"
	"modernc.org/libc/sys/types"
)

// TestGetoptPorts checks getopt, getopt_long and getopt_long_only with their
// C variables against the port in getopt.go, which TestGetoptMusl checks
// against musl.
func TestGetoptPorts(t *testing.T) {
	x := getoptTestImpl{
		optarg:         &Xoptarg,
		optind:         &Xoptind,
		opterr:         &Xopterr,
		optopt:         &Xoptopt,
		getopt:         Xgetopt,
		getoptLong:     Xgetopt_long,
		getoptLongOnly: Xgetopt_long_only,
	}
	defer func() { Xoptind, Xopterr = 1, 1 }()

	testGetoptSame(t, x, getoptTestCore(nil))
}

func TestInetAtonPorts(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	for _, v := range inetAtonTests {
		p, err := CString(v.s)
		if err != nil {
			t.Fatal(err)
		}

		q := Xmalloc(tls, 4)
		ok := Xinet_aton(tls, p, q) != 0
		a := *(*[4]byte)(unsafe.Pointer(q))
		Xfree(tls, p)
		Xfree(tls, q)
		if ok != v.ok || ok && a != v.a {
			t.Errorf("%q: got %v %v, want %v %v", v.s, a, ok, v.a, v.ok)
		}
	}
}

// cstr returns s as a C string freed when the test ends.
func cstr(t *testing.T, tls *TLS, s string) uintptr {
	p, err := CString(s)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { Xfree(tls, p) })
	return p
}

func TestLchown(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	dir := t.TempDir()
	writeTemp(t, dir, "target", "x")
	link := filepath.Join(dir, "link")
	if err := os.Symlink("target", link); err != nil {
		t.Fatal(err)
	}

	p := cstr(t, tls, link)
	if r := Xlchown(tls, p, types.Uid_t(os.Getuid()), types.Gid_t(os.Getgid())); r != 0 {
		t.Fatalf("lchown to own ids: %v, errno %v", r, *(*int32)(unsafe.Pointer(tls.errnop)))
	}

	if r := Xlchown(tls, p, ^types.Uid_t(0), ^types.Gid_t(0)); r != 0 {
		t.Fatalf("lchown -1 -1: %v, errno %v", r, *(*int32)(unsafe.Pointer(tls.errnop)))
	}

	// lchown does not follow: a dangling link is fine.
	if err := os.Remove(filepath.Join(dir, "target")); err != nil {
		t.Fatal(err)
	}

	if r := Xlchown(tls, p, ^types.Uid_t(0), ^types.Gid_t(0)); r != 0 {
		t.Fatalf("lchown of a dangling link: %v, errno %v", r, *(*int32)(unsafe.Pointer(tls.errnop)))
	}

	if r, e := Xlchown(tls, cstr(t, tls, filepath.Join(dir, "missing")), ^types.Uid_t(0), ^types.Gid_t(0)), *(*int32)(unsafe.Pointer(tls.errnop)); r != -1 || e != errno.ENOENT {
		t.Fatalf("lchown of a missing file: %v, errno %v", r, e)
	}
}

func TestTruncate(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	dir := t.TempDir()
	fn := writeTemp(t, dir, "f", string(make([]byte, 100)))
	p := cstr(t, tls, fn)
	for _, n := range []int64{10, 4096, 0} {
		if r := Xtruncate(tls, p, types.Off_t(n)); r != 0 {
			t.Fatalf("truncate %v: %v, errno %v", n, r, *(*int32)(unsafe.Pointer(tls.errnop)))
		}

		fi, err := os.Stat(fn)
		if err != nil {
			t.Fatal(err)
		}

		if g := fi.Size(); g != n {
			t.Fatalf("truncate %v: size %v", n, g)
		}
	}
	if r, e := Xtruncate(tls, cstr(t, tls, filepath.Join(dir, "missing")), 0), *(*int32)(unsafe.Pointer(tls.errnop)); r != -1 || e != errno.ENOENT {
		t.Fatalf("truncate of a missing file: %v, errno %v", r, e)
	}
}

func TestUtimensatPorts(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	// A variable: on illumos AT_FDCWD is 0xffd19553, which int32() of a constant
	// rejects.
	fdcwd := int64(fcntl.AT_FDCWD)

	dir := t.TempDir()
	target := writeTemp(t, dir, "target", "x")
	link := filepath.Join(dir, "link")
	if err := os.Symlink("target", link); err != nil {
		t.Fatal(err)
	}

	ts := Xmalloc(tls, types.Size_t(2*unsafe.Sizeof(unix.Timespec{})))
	defer Xfree(tls, ts)
	set := func(atime, mtime int64) {
		a := (*[2]unix.Timespec)(unsafe.Pointer(ts))
		a[0] = unix.NsecToTimespec(atime * 1e9)
		a[1] = unix.NsecToTimespec(mtime * 1e9)
	}
	mtime := func(fi os.FileInfo, err error) int64 {
		if err != nil {
			t.Fatal(err)
		}

		return fi.ModTime().Unix()
	}

	set(1e9, 15e8)
	if r := Xutimensat(tls, int32(fdcwd), cstr(t, tls, target), ts, 0); r != 0 {
		t.Fatalf("utimensat: %v, errno %v", r, *(*int32)(unsafe.Pointer(tls.errnop)))
	}

	if g := mtime(os.Stat(target)); g != 15e8 {
		t.Fatalf("utimensat: mtime %v, want %v", g, int64(15e8))
	}

	// Through the link, without following it.
	set(1e9, 12e8)
	if r := Xutimensat(tls, int32(fdcwd), cstr(t, tls, link), ts, int32(fcntl.AT_SYMLINK_NOFOLLOW)); r != 0 {
		t.Fatalf("utimensat AT_SYMLINK_NOFOLLOW: %v, errno %v", r, *(*int32)(unsafe.Pointer(tls.errnop)))
	}

	if g := mtime(os.Lstat(link)); g != 12e8 {
		t.Fatalf("utimensat AT_SYMLINK_NOFOLLOW: link mtime %v, want %v", g, int64(12e8))
	}

	if g := mtime(os.Stat(target)); g != 15e8 {
		t.Fatalf("utimensat AT_SYMLINK_NOFOLLOW: target mtime %v, want it unchanged at %v", g, int64(15e8))
	}

	// A null times means now.
	if r := Xutimensat(tls, int32(fdcwd), cstr(t, tls, target), 0, 0); r != 0 {
		t.Fatalf("utimensat now: %v, errno %v", r, *(*int32)(unsafe.Pointer(tls.errnop)))
	}

	if g, now := mtime(os.Stat(target)), gotime.Now().Unix(); g < now-60 || g > now+60 {
		t.Fatalf("utimensat now: mtime %v, now %v", g, now)
	}
}

// statfsField returns the field of s named one of names: x/sys/unix calls
// them Bsize on darwin and freebsd but F_bsize on openbsd.
func statfsField(t *testing.T, s any, names ...string) uint64 {
	v := reflect.ValueOf(s).Elem()
	for _, nm := range names {
		if f := v.FieldByName(nm); f.IsValid() {
			if f.CanInt() {
				return uint64(f.Int())
			}

			return f.Uint()
		}
	}
	t.Fatalf("%T has none of %v", s, names)
	return 0
}

func TestLinkPorts(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	dir := t.TempDir()
	old := writeTemp(t, dir, "old", "x")
	nw := filepath.Join(dir, "new")
	if r := Xlink(tls, cstr(t, tls, old), cstr(t, tls, nw)); r != 0 {
		t.Fatalf("link: %v, errno %v", r, *(*int32)(unsafe.Pointer(tls.errnop)))
	}

	fi, err := os.Stat(old)
	if err != nil {
		t.Fatal(err)
	}

	fi2, err := os.Stat(nw)
	if err != nil {
		t.Fatal(err)
	}

	if !os.SameFile(fi, fi2) {
		t.Fatal("link: not the same file")
	}

	if r, e := Xlink(tls, cstr(t, tls, old), cstr(t, tls, nw)), *(*int32)(unsafe.Pointer(tls.errnop)); r != -1 || e != errno.EEXIST {
		t.Fatalf("link to an existing name: %v, errno %v, want -1 EEXIST", r, e)
	}
}

// TestMknodPorts makes a FIFO, which needs no privileges.
func TestMknodPorts(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	fn := filepath.Join(t.TempDir(), "fifo")
	p := cstr(t, tls, fn)
	if r := Xmknod(tls, p, types.Mode_t(unix.S_IFIFO|0o600), 0); r != 0 {
		e := *(*int32)(unsafe.Pointer(tls.errnop))
		if e == errno.EPERM {
			t.Skipf("mknod of a FIFO: EPERM")
		}

		t.Fatalf("mknod: %v, errno %v", r, e)
	}

	fi, err := os.Lstat(fn)
	if err != nil {
		t.Fatal(err)
	}

	if fi.Mode()&os.ModeNamedPipe == 0 {
		t.Fatalf("mknod: mode %v, want a FIFO", fi.Mode())
	}

	if r, e := Xmknod(tls, p, types.Mode_t(unix.S_IFIFO|0o600), 0), *(*int32)(unsafe.Pointer(tls.errnop)); r != -1 || e != errno.EEXIST {
		t.Fatalf("mknod of an existing name: %v, errno %v, want -1 EEXIST", r, e)
	}
}
