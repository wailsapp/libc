// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !darwin

package headers // import "modernc.org/libc/headers"

import (
	"embed"
	"io/fs"
	"runtime"
)

// targetFS returns the embedded include tree of the target, if it has one.
func targetFS() (fs.FS, error) {
	if archive == "" {
		return nil, errorf("no headers for %s/%s", runtime.GOOS, runtime.GOARCH)
	}

	return archiveFS()
}

// targetCompilerFS returns an empty FS on targets with embedded headers: the
// C library headers in FS include those of the compiler.
func targetCompilerFS() (fs.FS, error) {
	if archive == "" {
		return nil, errorf("no headers for %s/%s", runtime.GOOS, runtime.GOARCH)
	}

	return embed.FS{}, nil // An FS declared without a //go:embed directive is empty.
}

// targetCompiler reports that CompilerFS serves no installed compiler headers
// on this target.
func targetCompiler() (string, string, error) {
	return "", "", errorf("%s/%s headers are not an installed compiler's", runtime.GOOS, runtime.GOARCH)
}

// targetSDK reports that FS serves no installed SDK on this target.
func targetSDK() (string, error) {
	return "", errorf("%s/%s headers are not an installed SDK", runtime.GOOS, runtime.GOARCH)
}
