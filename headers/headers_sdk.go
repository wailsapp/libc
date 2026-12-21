// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package headers // import "modernc.org/libc/headers"

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// The places where macOS keeps the developer directory and the SDK. They are
// variables for the tests.
var (
	xcodeSelectLink = "/var/db/xcode_select_link" // Set by xcode-select -s.
	cltDir          = "/Library/Developer/CommandLineTools"
	xcodeDir        = "/Applications/Xcode.app/Contents/Developer"
)

// sdkIncludeFS returns the include tree of the SDK in dir, its usr/include.
func sdkIncludeFS(dir string) fs.FS {
	return os.DirFS(filepath.Join(dir, "usr", "include"))
}

// sdkVersion returns the Version field of the SDKSettings.json of the SDK in
// dir, such as "27.0".
func sdkVersion(dir string) (string, error) {
	b, err := os.ReadFile(filepath.Join(dir, "SDKSettings.json"))
	if err != nil {
		return "", err
	}

	var settings struct{ Version string }
	if err := json.Unmarshal(b, &settings); err != nil {
		return "", fmt.Errorf("%s: %v", filepath.Join(dir, "SDKSettings.json"), err)
	}

	if settings.Version == "" {
		return "", fmt.Errorf("%s: no Version", filepath.Join(dir, "SDKSettings.json"))
	}

	return settings.Version, nil
}

// findSDK returns the directory of the macOS SDK installed on this machine, see
// FS. A directory is an SDK if it has usr/include/stdio.h.
func findSDK() (string, error) {
	if dir := os.Getenv("SDKROOT"); dir != "" {
		if !isSDK(dir) {
			return "", fmt.Errorf("SDKROOT=%s: no usr/include/stdio.h there", dir)
		}

		return dir, nil
	}

	_, sdk, err := sdkDevDir()
	return sdk, err
}

// devDirs returns the developer directories to look in, in order. strict
// reports that $DEVELOPER_DIR set the only one.
func devDirs() (dirs []string, strict bool) {
	if dir := os.Getenv("DEVELOPER_DIR"); dir != "" {
		return []string{dir}, true
	}

	if dir, err := filepath.EvalSymlinks(xcodeSelectLink); err == nil {
		dirs = append(dirs, dir)
	}
	return append(dirs, cltDir, xcodeDir), false
}

// sdkDevDir returns the first developer directory with a macOS SDK, and the
// SDK.
func sdkDevDir() (devDir, sdk string, err error) {
	dirs, strict := devDirs()
	for _, dir := range dirs {
		if sdk, ok := devDirSDK(dir); ok {
			return dir, sdk, nil
		}
	}
	if strict {
		return "", "", fmt.Errorf("DEVELOPER_DIR=%s: no macOS SDK there", dirs[0])
	}

	return "", "", fmt.Errorf("no macOS SDK found; install the Command Line Tools (xcode-select --install) or set SDKROOT")
}

// findCompiler returns the include directory of the resource directory of the
// installed clang and clang's version, see CompilerFS. It is in the developer
// directory of the SDK, or, with $SDKROOT set, in the first developer
// directory that has one.
func findCompiler() (dir, version string, err error) {
	if os.Getenv("SDKROOT") == "" {
		devDir, _, err := sdkDevDir()
		if err != nil {
			return "", "", err
		}

		if dir, version, ok := devDirCompiler(devDir); ok {
			return dir, version, nil
		}

		return "", "", fmt.Errorf("%s: no clang resource directory with include/stddef.h there", devDir)
	}

	dirs, strict := devDirs()
	for _, devDir := range dirs {
		if dir, version, ok := devDirCompiler(devDir); ok {
			return dir, version, nil
		}
	}
	if strict {
		return "", "", fmt.Errorf("DEVELOPER_DIR=%s: no clang resource directory with include/stddef.h there", dirs[0])
	}

	return "", "", fmt.Errorf("no clang resource directory found; install the Command Line Tools (xcode-select --install)")
}

// devDirCompiler returns the include directory of the clang resource directory
// in the developer directory dir, and its version: usr/lib/clang/<version> in
// the Command Line Tools, Toolchains/XcodeDefault.xctoolchain/usr/lib/clang/<version>
// in Xcode. Of several versions with include/stddef.h, the highest wins. Of
// equal ones, such as "21" and "21.0.0" in the Command Line Tools 27, the
// shortest wins: clang 16 and later use their major version.
func devDirCompiler(dir string) (include, version string, ok bool) {
	for _, lib := range []string{
		filepath.Join(dir, "usr", "lib", "clang"),
		filepath.Join(dir, "Toolchains", "XcodeDefault.xctoolchain", "usr", "lib", "clang"),
	} {
		entries, err := os.ReadDir(lib)
		if err != nil {
			continue
		}

		var best []int
		for _, e := range entries {
			v, ok := parseVersion(e.Name())
			if !ok {
				continue
			}

			if best != nil {
				if c := compareVersions(v, best); c < 0 || c == 0 && len(e.Name()) >= len(version) {
					continue
				}
			}

			fi, err := os.Stat(filepath.Join(lib, e.Name(), "include", "stddef.h"))
			if err != nil || !fi.Mode().IsRegular() {
				continue
			}

			best, version = v, e.Name()
		}
		if best != nil {
			return filepath.Join(lib, version, "include"), version, true
		}
	}
	return "", "", false
}

// parseVersion parses a version like "21" or "15.0.0".
func parseVersion(s string) (v []int, ok bool) {
	for _, f := range strings.Split(s, ".") {
		n, err := strconv.Atoi(f)
		if err != nil || n < 0 || f != strconv.Itoa(n) {
			return nil, false
		}

		v = append(v, n)
	}
	return v, true
}

// compareVersions returns -1, 0 or +1 when the version v is older than, equal
// to or newer than w. Missing parts count as 0: "21" equals "21.0.0".
func compareVersions(v, w []int) int {
	for i := 0; i < len(v) || i < len(w); i++ {
		var a, b int
		if i < len(v) {
			a = v[i]
		}
		if i < len(w) {
			b = w[i]
		}
		switch {
		case a < b:
			return -1
		case a > b:
			return 1
		}
	}
	return 0
}

// devDirSDK returns the macOS SDK of the developer directory dir.
func devDirSDK(dir string) (string, bool) {
	for _, sdk := range []string{
		filepath.Join(dir, "SDKs", "MacOSX.sdk"),
		filepath.Join(dir, "Platforms", "MacOSX.platform", "Developer", "SDKs", "MacOSX.sdk"),
	} {
		if isSDK(sdk) {
			return sdk, true
		}
	}
	return "", false
}

// isSDK reports whether dir looks like a macOS SDK.
func isSDK(dir string) bool {
	fi, err := os.Stat(filepath.Join(dir, "usr", "include", "stdio.h"))
	return err == nil && fi.Mode().IsRegular()
}
