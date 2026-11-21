// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build (linux && (amd64 || arm64 || loong64 || ppc64le || s390x || riscv64 || 386 || arm)) || darwin || freebsd || illumos || netbsd || openbsd

package libc // import "modernc.org/libc"

import (
	"strings"
	"testing"

	"modernc.org/libc/errno"
)

// strerror and strerror_r give the system libc's texts. Both paths run it, so
// the shared cases are also checked against musl.
func TestStrerror(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	eperm, ebadf := "Operation not permitted", "Bad file descriptor"
	if goos == "illumos" {
		eperm, ebadf = "Not owner", "Bad file number"
	}
	for _, test := range []struct {
		errnum int32
		want   string
	}{
		{errno.EPERM, eperm},
		{errno.ENOENT, "No such file or directory"},
		{errno.EBADF, ebadf},
	} {
		if g := GoString(Xstrerror(tls, test.errnum)); g != test.want {
			t.Errorf("strerror(%d) = %q, want %q", test.errnum, g, test.want)
		}
	}

	buf := Xmalloc(tls, 128)
	defer Xfree(tls, buf)
	if r := Xstrerror_r(tls, errno.ENOENT, buf, 128); r != 0 || GoString(buf) != "No such file or directory" {
		t.Errorf("strerror_r(ENOENT, buf, 128) = %v, %q, want 0, \"No such file or directory\"", r, GoString(buf))
	}
	// lua's files.lua reported "strerror(1)" here before.
	if r := Xstrerror_r(tls, errno.EPERM, buf, 8); r != errno.ERANGE || GoString(buf) != eperm[:7] {
		t.Errorf("strerror_r(EPERM, buf, 8) = %v, %q, want ERANGE (%v), %q", r, GoString(buf), errno.ERANGE, eperm[:7])
	}
	if goos == "linux" {
		return // musl: "No error information" and 0 for any unknown errnum
	}

	unknown := "Unknown error: 9999"
	if goos == "illumos" {
		unknown = "Unknown error"
	}
	if g := GoString(Xstrerror(tls, 9999)); g != unknown {
		t.Errorf("strerror(9999) = %q, want %q", g, unknown)
	}
	if r := Xstrerror_r(tls, 9999, buf, 128); r != errno.EINVAL || GoString(buf) != unknown {
		t.Errorf("strerror_r(9999, buf, 128) = %v, %q, want EINVAL (%v), %q", r, GoString(buf), errno.EINVAL, unknown)
	}
	if g := GoString(Xstrerror(tls, 0)); strings.HasPrefix(g, "strerror(") || g == "" {
		t.Errorf("strerror(0) = %q", g)
	}
}
