// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build (linux && (amd64 || arm64)) || (darwin && arm64)

package abi0test // import "modernc.org/libc/internal/abi0test"

var (
	Exit42   = exit42Addr()   // void f(void): exits the process with status 42.
	StoreI   = storeIAddr()   // void f(int sig): Got = sig.
	StoreIPP = storeIPPAddr() // void f(int sig, void *info, void *ctx): Got = sig, N = info.
	StoreP   = storePAddr()   // void f(void *arg): Got = arg.
	Entry    = entryAddr()    // void *f(void *arg): return arg+1.
	Write    = writeAddr()    // ssize_t f(void *cookie, char *buf, size_t n): N += n, return n.
	Seek     = seekAddr()     // int f(void *cookie, off_t *off, int whence): return -1.
	Close    = closeAddr()    // int f(void *cookie): Got = cookie, return 0.
	WriteI   = writeIAddr()   // int f(void *cookie, char *buf, int n): N += n, return n.
	Seek64   = seek64Addr()   // int64_t f(void *cookie, int64_t off, int whence): Got = cookie, return off+whence.
	Cmp      = cmpAddr()      // int f(const void *a, const void *b): compares the int64s *a and *b.

	Got int64
	N   int64
)

// CallXalloca calls libc's Xalloca(tls, n) the way ABI0 code does, through its
// ABI0 entry. It fails to link if libc gives Xalloca no ABI0 wrapper.
func CallXalloca(tls, n uintptr) uintptr

// CallYstrlen and CallYqsort call the Y wrappers of strlen and qsort, which
// qbecc --abi0wrap generates, the way ABI0 code does.
func CallYstrlen(tls, s uintptr) uint64

func CallYqsort(tls, base, nel, width, cmp uintptr)

// The ABI0 entry addresses, see abi0test_linux_amd64.s and abi0test_arm64.s.

func exit42Addr() uintptr

func storeIAddr() uintptr

func storeIPPAddr() uintptr

func storePAddr() uintptr

func entryAddr() uintptr

func writeAddr() uintptr

func seekAddr() uintptr

func writeIAddr() uintptr

func seek64Addr() uintptr

func closeAddr() uintptr

func cmpAddr() uintptr
