// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package headers // import "modernc.org/libc/headers"

import _ "embed"

// archive is written by mkzip.go.
//
//go:embed linux_amd64.zip
var archive string
