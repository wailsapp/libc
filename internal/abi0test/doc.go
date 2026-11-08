// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package abi0test provides ABI0 functions, written in assembler, for testing
// how libc's Y functions handle C function pointers coming from ABI0 code,
// like C compiled at run time. The variables hold their ABI0 entry
// addresses. Got and N record what the functions were called with.
//
// The functions exist only on linux/amd64, the only target with Y functions.
package abi0test // import "modernc.org/libc/internal/abi0test"
