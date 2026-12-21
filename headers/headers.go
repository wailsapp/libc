// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package headers provides the C system headers of modernc.org/libc for the
// target it is built for, for C compilers that run without host files.
//
// On linux the headers are musl's public include tree, configured for the
// target, as libc's generator writes it to include/<goos>/<goarch> in this
// module. These are the files ccgo/v4 uses by default when it translates C
// against libc. They describe libc's ABI as ccgo sees it, so a compiler must
// use them the way ccgo does. It must predefine __CCGO__, which makes long
// double a double, as libc implements it, and the predefined macros of the
// target. ccgo also defines _GNU_SOURCE.
//
// Each linux target's headers are embedded as a ZIP archive, so a binary
// carries only its own target's headers, and only if it calls FS or
// CompilerFS. Importing the package costs nothing otherwise. Only linux/amd64
// and linux/arm64 have embedded headers so far. musl is distributed under the
// MIT license. Its copyright notice is the file COPYRIGHT in the root of the
// tree FS returns.
//
// On darwin nothing is embedded. FS returns the include tree of the macOS SDK
// installed on the machine the program runs on, because libc's darwin port
// implements the ABI of that SDK's headers. FS fails on a Mac without the
// Command Line Tools or Xcode. SDK tells which SDK it is. The SDK lacks the
// headers that come with the C compiler, like stddef.h, stdarg.h and
// stdbool.h. CompilerFS returns those of the installed clang, to be searched
// before FS.
//
// On other targets FS fails.
package headers // import "modernc.org/libc/headers"

import (
	"archive/zip"
	"fmt"
	"io/fs"
	"strings"
)

//go:generate go run mkzip.go

// FS returns the include tree of the target: FS().Open("stdio.h") opens what
// #include <stdio.h> includes. The result may be used concurrently.
//
// On linux each call returns a new *zip.Reader of the embedded headers.
//
// On darwin it returns the directory usr/include of the installed macOS SDK,
// as an os.DirFS. FS finds the SDK the way xcrun does, but without running
// xcrun, which offers to install the developer tools on a Mac without them:
//
//   - $SDKROOT is the SDK.
//   - $DEVELOPER_DIR is the developer directory.
//   - Otherwise the developer directory xcode-select chose, then the Command
//     Line Tools in /Library/Developer/CommandLineTools, then Xcode in
//     /Applications/Xcode.app.
//
// The SDK of a developer directory is SDKs/MacOSX.sdk in the Command Line
// Tools and Platforms/MacOSX.platform/Developer/SDKs/MacOSX.sdk in Xcode.
// When $SDKROOT or $DEVELOPER_DIR is set, it must be right: FS does not look
// elsewhere. FS looks for the SDK once per process, at its first call, and
// fails from then on if it found none.
func FS() (fs.FS, error) {
	return targetFS()
}

// SDK reports which installed SDK FS serves: its directory and the Version
// of its SDKSettings.json, such as "27.0". The files of an SDK can change when
// the developer tools are updated, so a cache of what was compiled against
// them can use dir and version in its key. SDK fails where FS does, and on
// targets whose headers are embedded.
func SDK() (dir, version string, err error) {
	if dir, err = targetSDK(); err != nil {
		return "", "", err
	}

	if version, err = sdkVersion(dir); err != nil {
		return "", "", errorf("%v", err)
	}

	return dir, version, nil
}

// CompilerFS returns the headers that come with the C compiler rather than
// with the C library, such as stddef.h, stdarg.h, stdbool.h and stdatomic.h.
// A compiler searches CompilerFS before FS: its headers shadow those of FS with
// the same name, and some of them, such as stdint.h and limits.h, continue in
// FS with #include_next. The result may be used concurrently.
//
// On linux FS has all the headers the target needs, and CompilerFS returns an
// empty FS.
//
// On darwin it returns the include directory of the resource directory of the
// installed clang, as an os.DirFS: usr/lib/clang/<version>/include of the
// Command Line Tools or Toolchains/XcodeDefault.xctoolchain/usr/lib/clang/<version>/include
// of Xcode. It is in the developer directory the SDK of FS is in, see FS.
// With $SDKROOT set, it is in the first developer directory that has one, in
// the order FS uses. CompilerFS looks for it once per process, at its first
// call, and fails from then on if it found none.
//
// On other targets CompilerFS fails.
func CompilerFS() (fs.FS, error) {
	return targetCompilerFS()
}

// Compiler reports which headers CompilerFS serves: their directory and the
// version of the C compiler they come with, like SDK does for FS. On darwin
// version is the name of clang's version directory, such as "21": clang 16
// and later name it by their major version only. The headers can change in an
// update of the developer tools that keeps that version, so a cache that must
// notice it has to look at the files themselves. Compiler fails where
// CompilerFS does, and on targets whose headers are embedded.
func Compiler() (dir, version string, err error) {
	return targetCompiler()
}

// archiveFS returns the embedded include tree.
//
// No package-level initializer may refer to archive, otherwise the linker
// would keep it in every binary importing the package.
func archiveFS() (fs.FS, error) {
	r, err := zip.NewReader(strings.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, err
	}

	return r, nil
}

func errorf(s string, args ...any) error {
	return fmt.Errorf("modernc.org/libc/headers: "+s, args...)
}
