// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package libc // import "modernc.org/libc"

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
)

// TestStatvfsNetBSD10 checks the names in NetBSD 10's struct statvfs, which
// follow f_spare, whose type differs from NetBSD 9's.
func TestStatvfsNetBSD10(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	dir := t.TempDir()
	buf := Xcalloc(tls, 1, 4096) // NetBSD 10's struct statvfs is 3296 bytes.
	defer Xfree(tls, buf)
	if r := Xstatvfs(tls, cstr(t, tls, dir), buf); r != 0 {
		t.Fatalf("statvfs: %v, errno %v", r, *(*int32)(unsafe.Pointer(tls.errnop)))
	}

	var want unix.Statvfs_t
	if err := unix.Statvfs(dir, &want); err != nil {
		t.Fatal(err)
	}

	for _, v := range []struct {
		name string
		off  uintptr
		want []byte
	}{
		{"f_fstypename", 192, want.Fstypename[:]},
		{"f_mntonname", 224, want.Mntonname[:]},
		{"f_mntfromname", 1248, want.Mntfromname[:]},
	} {
		if g, e := GoString(buf+v.off), unix.ByteSliceToString(v.want); g != e || g == "" {
			t.Errorf("%s: got %q, want %q", v.name, g, e)
		}
	}
}
