// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package headers // import "modernc.org/libc/headers"

import (
	"io/fs"
	"os"
	"sync"
)

// installedSDK is the SDK FS serves on darwin, found once per process.
var installedSDK = sync.OnceValues(findSDK)

// targetFS returns the include tree of the installed macOS SDK, see sdkFS.
func targetFS() (fs.FS, error) {
	dir, err := installedSDK()
	if err != nil {
		return nil, errorf("%v", err)
	}

	return sdkIncludeFS(dir), nil
}

// installedCompiler is the clang resource include directory CompilerFS serves
// on darwin, and clang's version, found once per process.
var installedCompiler = sync.OnceValues(func() ([2]string, error) {
	dir, version, err := findCompiler()
	return [2]string{dir, version}, err
})

// targetCompilerFS returns the include directory of the installed clang's
// resource directory.
func targetCompilerFS() (fs.FS, error) {
	c, err := installedCompiler()
	if err != nil {
		return nil, errorf("%v", err)
	}

	return os.DirFS(c[0]), nil
}

// targetCompiler returns the directory targetCompilerFS serves and clang's
// version.
func targetCompiler() (dir, version string, err error) {
	c, err := installedCompiler()
	if err != nil {
		return "", "", errorf("%v", err)
	}

	return c[0], c[1], nil
}

// targetSDK returns the SDK targetFS serves.
func targetSDK() (dir string, err error) {
	if dir, err = installedSDK(); err != nil {
		return "", errorf("%v", err)
	}

	return dir, nil
}
