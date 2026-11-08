// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package libc // import "modernc.org/libc"

import (
	"sync"
	"unsafe"
)

var (
	cFuncsMu sync.Mutex
	cFuncs   []any
)

// cFunc returns the func value f as a C function pointer, for libc to call
// later. The pointer is a uintptr, which the garbage collector does not follow
// and a moving goroutine stack does not update. A closure the compiler keeps on
// the test goroutine's stack would then run from a stale copy, so cFunc stores
// f, which puts it on the heap and keeps it reachable until the test binary
// exits.
func cFunc(f any) uintptr {
	cFuncsMu.Lock()

	defer cFuncsMu.Unlock()

	cFuncs = append(cFuncs, f)
	return (*[2]uintptr)(unsafe.Pointer(&f))[1]
}
