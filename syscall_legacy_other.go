// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux && (amd64 || arm64 || loong64 || ppc64le || s390x || riscv64 || 386 || arm) && !(android && amd64)

package libc // import "modernc.org/libc"

// legacySyscall is only needed on Android for x86_64.
func legacySyscall(n, a1, a2, a3, a4, a5, a6 long) (r long, ok bool) { return 0, false }
