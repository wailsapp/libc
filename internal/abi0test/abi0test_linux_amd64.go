// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package abi0test // import "modernc.org/libc/internal/abi0test"

var (
	Exit42   = exit42Addr()   // void f(void): exit_group(42).
	StoreI   = storeIAddr()   // void f(int sig): Got = sig.
	StoreIPP = storeIPPAddr() // void f(int sig, void *info, void *ctx): Got = sig, N = info.
	StoreP   = storePAddr()   // void f(void *arg): Got = arg.
	Entry    = entryAddr()    // void *f(void *arg): return arg+1.
	Write    = writeAddr()    // ssize_t f(void *cookie, char *buf, size_t n): N += n, return n.
	Seek     = seekAddr()     // int f(void *cookie, off_t *off, int whence): return -1.
	Close    = closeAddr()    // int f(void *cookie): Got = cookie, return 0.

	Got int64
	N   int64
)

// The ABI0 entry addresses, see abi0test_linux_amd64.s.

func exit42Addr() uintptr

func storeIAddr() uintptr

func storeIPPAddr() uintptr

func storePAddr() uintptr

func entryAddr() uintptr

func writeAddr() uintptr

func seekAddr() uintptr

func closeAddr() uintptr
