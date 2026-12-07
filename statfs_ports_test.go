// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build darwin || freebsd || openbsd

package libc // import "modernc.org/libc"

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
	"modernc.org/libc/errno"
	"modernc.org/libc/sys/types"
)

func TestStatfsPorts(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	dir := t.TempDir()
	buf := Xmalloc(tls, types.Size_t(unsafe.Sizeof(unix.Statfs_t{})))
	defer Xfree(tls, buf)

	if r := Xstatfs(tls, cstr(t, tls, dir), buf); r != 0 {
		t.Fatalf("statfs: %v, errno %v", r, *(*int32)(unsafe.Pointer(tls.errnop)))
	}

	var want unix.Statfs_t
	if err := unix.Statfs(dir, &want); err != nil {
		t.Fatal(err)
	}

	got := (*unix.Statfs_t)(unsafe.Pointer(buf))
	for _, f := range [][]string{{"Bsize", "F_bsize"}, {"Blocks", "F_blocks"}, {"Files", "F_files"}} {
		g, e := statfsField(t, got, f...), statfsField(t, &want, f...)
		if g != e || g == 0 {
			t.Errorf("%s: got %v, want %v", f[0], g, e)
		}
	}
	if r, e := Xstatfs(tls, cstr(t, tls, dir+"/missing"), buf), *(*int32)(unsafe.Pointer(tls.errnop)); r != -1 || e != errno.ENOENT {
		t.Fatalf("statfs of a missing file: %v, errno %v", r, e)
	}
}
