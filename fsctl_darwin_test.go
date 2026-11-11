// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package libc // import "modernc.org/libc"

import (
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
)

// TestFsctl calls fsctl on a file of a local volume. The expected results are
// those of libSystem's fsctl on APFS, macOS 27, arm64 and x86_64.
func TestFsctl(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	dir := t.TempDir()
	fn := filepath.Join(dir, "f")
	if err := os.WriteFile(fn, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	const (
		fsiocSyncVolume = 0x80044101 // _IOW('A', 1, uint32_t)
		// SQLite's afpfsByteRangeLock2FSCTL, _IOWR('z', 23, struct
		// ByteRangeLockPB2). Only AFP and SMB volumes implement it.
		afpfsByteRangeLock2 = 0xc0207a17
	)
	// struct ByteRangeLockPB2 of sqlite3.c, 32 bytes.
	type byteRangeLockPB2 struct {
		offset        uint64
		length        uint64
		retRangeStart uint64
		unLockFlag    byte
		startEndFlag  byte
		fd            int32
	}
	if g, e := unsafe.Sizeof(byteRangeLockPB2{}), uintptr(32); g != e {
		t.Fatalf("sizeof(ByteRangeLockPB2) = %d, want %d", g, e)
	}

	p := Xcalloc(tls, 1, Tsize_t(8+unsafe.Sizeof(byteRangeLockPB2{})))
	if p == 0 {
		t.Fatal("calloc failed")
	}

	defer Xfree(tls, p)

	flags := (*uint32)(unsafe.Pointer(p))
	pb := (*byteRangeLockPB2)(unsafe.Pointer(p + 8))

	*pb = byteRangeLockPB2{length: 1, fd: -1}
	for _, test := range []struct {
		name    string
		path    string
		request ulong
		data    uintptr
		errno   unix.Errno
	}{
		{"sync volume", fn, fsiocSyncVolume, uintptr(unsafe.Pointer(flags)), 0},
		{"missing path", filepath.Join(dir, "missing"), fsiocSyncVolume, uintptr(unsafe.Pointer(flags)), unix.ENOENT},
		{"afp lock", fn, afpfsByteRangeLock2, uintptr(unsafe.Pointer(pb)), unix.ENOTTY},
	} {
		*(*int32)(unsafe.Pointer(tls.errnop)) = 0
		r := Xfsctl(tls, mustCString(test.path), test.request, test.data, 0)
		errno := unix.Errno(*(*int32)(unsafe.Pointer(tls.errnop)))
		switch {
		case test.errno == 0 && r != 0:
			t.Errorf("%s: fsctl = %d, errno %v, want 0", test.name, r, errno)
		case test.errno != 0 && (r != -1 || errno != test.errno):
			t.Errorf("%s: fsctl = %d, errno %v, want -1, errno %v", test.name, r, errno, test.errno)
		}
	}
}
