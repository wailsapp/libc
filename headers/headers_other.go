// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !(linux && (amd64 || arm64))

package headers // import "modernc.org/libc/headers"

// archive is empty for targets without headers, see mkzip.go.
const archive = ""
