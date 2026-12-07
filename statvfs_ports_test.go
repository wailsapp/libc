// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build illumos || netbsd

package libc // import "modernc.org/libc"

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
	"modernc.org/libc/errno"
)

func TestStatvfsPorts(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	dir := t.TempDir()
	// NetBSD 10's struct statvfs is 3296 bytes, x/sys/unix has NetBSD 9's.
	buf := Xcalloc(tls, 1, 4096)
	defer Xfree(tls, buf)

	if r := Xstatvfs(tls, cstr(t, tls, dir), buf); r != 0 {
		t.Fatalf("statvfs: %v, errno %v", r, *(*int32)(unsafe.Pointer(tls.errnop)))
	}

	var want unix.Statvfs_t
	if err := unix.Statvfs(dir, &want); err != nil {
		t.Fatal(err)
	}

	got := (*unix.Statvfs_t)(unsafe.Pointer(buf))
	for _, f := range [][]string{{"Bsize", "F_bsize"}, {"Blocks", "F_blocks"}, {"Files", "F_files"}} {
		g, e := statfsField(t, got, f...), statfsField(t, &want, f...)
		if g != e || g == 0 {
			t.Errorf("%s: got %v, want %v", f[0], g, e)
		}
	}
	if r, e := Xstatvfs(tls, cstr(t, tls, dir+"/missing"), buf), *(*int32)(unsafe.Pointer(tls.errnop)); r != -1 || e != errno.ENOENT {
		t.Fatalf("statvfs of a missing file: %v, errno %v", r, e)
	}
}
