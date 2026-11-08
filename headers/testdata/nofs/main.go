// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Command nofs imports the headers package without calling FS, see
// TestLinkerDropsArchive.
package main

import _ "modernc.org/libc/headers"

func main() {}
