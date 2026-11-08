// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Command withfs calls FS, see TestLinkerDropsArchive.
package main

import "modernc.org/libc/headers"

func main() {
	if _, err := headers.FS(); err != nil {
		panic(err)
	}
}
