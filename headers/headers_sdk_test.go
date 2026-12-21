// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package headers // import "modernc.org/libc/headers"

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// mkSDK creates a minimal SDK in dir, with the given SDKSettings.json, and
// returns dir.
func mkSDK(t *testing.T, dir, settings string) string {
	t.Helper()
	inc := filepath.Join(dir, "usr", "include")
	if err := os.MkdirAll(inc, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(inc, "stdio.h"), []byte("/* "+dir+" */\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if settings != "" {
		if err := os.WriteFile(filepath.Join(dir, "SDKSettings.json"), []byte(settings), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// TestFindSDK checks the order in which findSDK looks for the SDK. It does not
// depend on the host: every place it looks is redirected to a temporary
// directory.
func TestFindSDK(t *testing.T) {
	tmp := t.TempDir()
	clt := filepath.Join(tmp, "CommandLineTools")
	xcode := filepath.Join(tmp, "Xcode.app", "Contents", "Developer")
	link := filepath.Join(tmp, "xcode_select_link")
	saved := []string{xcodeSelectLink, cltDir, xcodeDir}
	xcodeSelectLink, cltDir, xcodeDir = link, clt, xcode
	t.Cleanup(func() { xcodeSelectLink, cltDir, xcodeDir = saved[0], saved[1], saved[2] })
	t.Setenv("SDKROOT", "")
	t.Setenv("DEVELOPER_DIR", "")

	check := func(want string) {
		t.Helper()
		got, err := findSDK()
		if err != nil {
			t.Fatal(err)
		}

		if got != want {
			t.Fatalf("got %s, want %s", got, want)
		}
	}

	checkErr := func(want string) {
		t.Helper()
		got, err := findSDK()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("got %q, %v, want an error containing %q", got, err, want)
		}
	}

	checkErr("no macOS SDK found")

	xcodeSDK := mkSDK(t, filepath.Join(xcode, "Platforms", "MacOSX.platform", "Developer", "SDKs", "MacOSX.sdk"), "")
	check(xcodeSDK)

	cltSDK := mkSDK(t, filepath.Join(clt, "SDKs", "MacOSX.sdk"), "")
	check(cltSDK)

	// The developer directory of xcode-select comes before the defaults.
	if err := os.Symlink(xcode, link); err != nil {
		t.Fatal(err)
	}

	check(xcodeSDK)

	// A broken link is ignored.
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(filepath.Join(tmp, "nonexistent"), link); err != nil {
		t.Fatal(err)
	}

	check(cltSDK)

	t.Setenv("DEVELOPER_DIR", xcode)
	check(xcodeSDK)

	t.Setenv("DEVELOPER_DIR", filepath.Join(tmp, "nonexistent"))
	checkErr("DEVELOPER_DIR=")

	other := mkSDK(t, filepath.Join(tmp, "Other.sdk"), "")
	t.Setenv("SDKROOT", other)
	check(other)

	t.Setenv("SDKROOT", filepath.Join(tmp, "nonexistent"))
	checkErr("SDKROOT=")
}

// TestSDKFiles checks sdkIncludeFS and sdkVersion on a fake SDK.
func TestSDKFiles(t *testing.T) {
	dir := mkSDK(t, t.TempDir(), `{"CanonicalName": "macosx27.0", "Version": "27.0", "DisplayName": "macOS 27.0"}`)
	b, err := fs.ReadFile(sdkIncludeFS(dir), "stdio.h")
	if err != nil {
		t.Fatal(err)
	}

	if g, e := string(b), "/* "+dir+" */\n"; g != e {
		t.Fatalf("stdio.h: got %q, want %q", g, e)
	}

	v, err := sdkVersion(dir)
	if err != nil {
		t.Fatal(err)
	}

	if v != "27.0" {
		t.Fatalf("version %q, want 27.0", v)
	}

	for _, settings := range []string{"", "{", `{"CanonicalName": "macosx27.0"}`} {
		dir := mkSDK(t, t.TempDir(), settings)
		if v, err := sdkVersion(dir); err == nil {
			t.Errorf("%q: got version %q and no error", settings, v)
		}
	}
}

// testSDKFS is TestFS on darwin: FS serves the installed SDK. It skips on a
// Mac without one.
func testSDKFS(t *testing.T) {
	fsys, err := FS()
	if err != nil {
		if _, err2 := findSDK(); err2 != nil {
			t.Skip(err)
		}

		t.Fatal(err)
	}

	dir, version, err := SDK()
	if err != nil {
		t.Fatal(err)
	}

	t.Logf("SDK %s, version %s", dir, version)
	for name, want := range map[string]string{
		"stdio.h":     "__stdinp",
		"sys/errno.h": "__error",
		"setjmp.h":    "jmp_buf",
		"sys/types.h": "",
	} {
		if _, err := fs.Stat(fsys, name); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}

		if !mentions(fsys, name, want, map[string]bool{}) {
			t.Errorf("neither %s nor the SDK headers it includes mention %q", name, want)
		}
	}

	compilerFS, err := CompilerFS()
	if err != nil {
		t.Fatal(err)
	}

	cdir, cversion, err := Compiler()
	if err != nil {
		t.Fatal(err)
	}

	t.Logf("compiler headers %s, version %s", cdir, cversion)
	if cversion == "" || filepath.Base(cdir) != "include" || filepath.Base(filepath.Dir(cdir)) != cversion {
		t.Errorf("Compiler: %q %q", cdir, cversion)
	}

	for name, want := range map[string]string{
		"stddef.h":    "size_t",
		"stdarg.h":    "va_list",
		"stdbool.h":   "bool",
		"stdatomic.h": "atomic_int",
		"stdint.h":    "include_next",
	} {
		b, err := fs.ReadFile(compilerFS, name)
		if err != nil {
			t.Errorf("CompilerFS: %v", err)
			continue
		}

		if !strings.Contains(string(b), want) {
			t.Errorf("CompilerFS %s: no %q", name, want)
		}
	}

	// The SDK and the compiler headers are found once per process.
	t.Setenv("SDKROOT", t.TempDir())
	t.Setenv("DEVELOPER_DIR", t.TempDir())
	if _, err := FS(); err != nil {
		t.Errorf("FS looked for the SDK again: %v", err)
	}

	if _, err := CompilerFS(); err != nil {
		t.Errorf("CompilerFS looked for the compiler headers again: %v", err)
	}
}

// mkClang creates the include directory of a clang resource directory with a
// stddef.h, if stddef, in lib/version and returns it.
func mkClang(t *testing.T, lib, version string, stddef bool) string {
	t.Helper()
	inc := filepath.Join(lib, version, "include")
	if err := os.MkdirAll(inc, 0o755); err != nil {
		t.Fatal(err)
	}

	if stddef {
		if err := os.WriteFile(filepath.Join(inc, "stddef.h"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return inc
}

// TestFindCompiler checks where findCompiler looks for the clang resource
// directory. Like TestFindSDK, it does not depend on the host.
func TestFindCompiler(t *testing.T) {
	tmp := t.TempDir()
	clt := filepath.Join(tmp, "CommandLineTools")
	xcode := filepath.Join(tmp, "Xcode.app", "Contents", "Developer")
	link := filepath.Join(tmp, "xcode_select_link")
	saved := []string{xcodeSelectLink, cltDir, xcodeDir}
	xcodeSelectLink, cltDir, xcodeDir = link, clt, xcode
	t.Cleanup(func() { xcodeSelectLink, cltDir, xcodeDir = saved[0], saved[1], saved[2] })
	t.Setenv("SDKROOT", "")
	t.Setenv("DEVELOPER_DIR", "")

	check := func(wantDir, wantVersion string) {
		t.Helper()
		dir, version, err := findCompiler()
		if err != nil {
			t.Fatal(err)
		}

		if dir != wantDir || version != wantVersion {
			t.Fatalf("got %s %s, want %s %s", dir, version, wantDir, wantVersion)
		}
	}

	checkErr := func(want string) {
		t.Helper()
		dir, version, err := findCompiler()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("got %q %q, %v, want an error containing %q", dir, version, err, want)
		}
	}

	checkErr("no macOS SDK found")

	// The resource directory must be in the developer directory of the SDK.
	mkSDK(t, filepath.Join(clt, "SDKs", "MacOSX.sdk"), "")
	checkErr(clt + ": no clang resource directory")

	cltLib := filepath.Join(clt, "usr", "lib", "clang")
	mkClang(t, cltLib, "17", true)
	mkClang(t, cltLib, "21.0.0", true)
	check(filepath.Join(cltLib, "21.0.0", "include"), "21.0.0")
	clt21 := mkClang(t, cltLib, "21", true) // What clang 21 uses.
	mkClang(t, cltLib, "21.0", true)
	mkClang(t, cltLib, "22", false) // No stddef.h.
	mkClang(t, cltLib, "021", true) // Not a version.
	mkClang(t, cltLib, "x", true)
	check(clt21, "21")

	// The developer directory of xcode-select comes first, also when its SDK
	// is a symlink, and Xcode's resource directory is in its toolchain.
	mkSDK(t, filepath.Join(xcode, "Platforms", "MacOSX.platform", "Developer", "SDKs", "MacOSX.sdk"), "")
	xcodeLib := filepath.Join(xcode, "Toolchains", "XcodeDefault.xctoolchain", "usr", "lib", "clang")
	mkClang(t, xcodeLib, "9.0.0", true)
	xcode15 := mkClang(t, xcodeLib, "15.0.0", true)
	if err := os.Symlink(xcode, link); err != nil {
		t.Fatal(err)
	}

	check(xcode15, "15.0.0")

	// $DEVELOPER_DIR is strict.
	t.Setenv("DEVELOPER_DIR", clt)
	check(clt21, "21")
	empty := filepath.Join(tmp, "empty")
	if err := os.Mkdir(empty, 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("DEVELOPER_DIR", empty)
	checkErr("DEVELOPER_DIR=" + empty + ": no macOS SDK there")

	// With $SDKROOT set, the first developer directory with a resource
	// directory wins, whether or not it has an SDK.
	t.Setenv("SDKROOT", mkSDK(t, filepath.Join(tmp, "Other.sdk"), ""))
	checkErr("DEVELOPER_DIR=" + empty + ": no clang resource directory")
	emptyClang := mkClang(t, filepath.Join(empty, "usr", "lib", "clang"), "21", true)
	check(emptyClang, "21")
	t.Setenv("DEVELOPER_DIR", "")
	check(xcode15, "15.0.0")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}

	check(clt21, "21")
	if err := os.RemoveAll(clt); err != nil {
		t.Fatal(err)
	}

	check(xcode15, "15.0.0")
	if err := os.RemoveAll(xcode); err != nil {
		t.Fatal(err)
	}

	checkErr("no clang resource directory found")
}

func TestVersions(t *testing.T) {
	for _, s := range []string{"", "a", "1..2", "01", "+1", "-1", "1.", "21 "} {
		if v, ok := parseVersion(s); ok {
			t.Errorf("parseVersion(%q) = %v", s, v)
		}
	}

	for _, v := range []struct {
		a, b string
		cmp  int
	}{
		{"21", "17", 1},
		{"17", "21", -1},
		{"21", "21", 0},
		{"21.0", "21", 0},
		{"21", "21.0.0", 0},
		{"21.0.1", "21", 1},
		{"21", "15.0.0", 1},
		{"15.0.0", "9.0.0", 1},
		{"9.1", "9.0.10", 1},
		{"9.0.10", "9.1", -1},
	} {
		a, ok1 := parseVersion(v.a)
		b, ok2 := parseVersion(v.b)
		if !ok1 || !ok2 {
			t.Fatalf("parseVersion(%q), parseVersion(%q): %v %v", v.a, v.b, ok1, ok2)
		}

		if g := compareVersions(a, b); g != v.cmp {
			t.Errorf("compareVersions(%q, %q) = %v, expected %v", v.a, v.b, g, v.cmp)
		}
	}
}

// mentions reports whether the header name in fsys, or one it includes from
// fsys, has s in it. The macOS 27 SDK, for one, declares __stdinp in
// _stdio.h, not in stdio.h.
func mentions(fsys fs.FS, name, s string, seen map[string]bool) bool {
	if seen[name] {
		return false
	}

	seen[name] = true
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		return false
	}

	if strings.Contains(string(b), s) {
		return true
	}

	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "#") {
			continue
		}

		line = strings.TrimSpace(line[1:])
		if !strings.HasPrefix(line, "include") {
			continue
		}

		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(line, "include_next"), "include"))
		if len(line) < 2 || (line[0] != '<' && line[0] != '"') {
			continue
		}

		if end := strings.IndexAny(line[1:], ">\""); end > 0 && mentions(fsys, line[1:1+end], s, seen) {
			return true
		}
	}
	return false
}

func TestMentions(t *testing.T) {
	fsys := fstest.MapFS{
		"stdio.h":       {Data: []byte("#include <_types.h>\n  #  include_next <_stdio.h>\n")},
		"_types.h":      {Data: []byte("#include \"_types.h\"\n")}, // Includes itself.
		"_stdio.h":      {Data: []byte("#include \"sys/_stdio.h\" // comment\n")},
		"sys/_stdio.h":  {Data: []byte("extern FILE *__stdinp;\n")},
		"other.h":       {Data: []byte("#include <missing.h>\n#define X <sys/_stdio.h>\n")},
		"sys/errno.h":   {Data: []byte("int *__error(void);\n")},
		"cycle/a.h":     {Data: []byte("#include <cycle/b.h>\n")},
		"cycle/b.h":     {Data: []byte("#include <cycle/a.h>\n")},
		"cycle/notes.h": {Data: []byte("#include<cycle/a.h>\n")},
	}
	for _, v := range []struct {
		name, s string
		want    bool
	}{
		{"stdio.h", "__stdinp", true},
		{"sys/errno.h", "__error", true},
		{"other.h", "__stdinp", false},
		{"cycle/a.h", "__stdinp", false},
		{"cycle/notes.h", "__stdinp", false},
		{"missing.h", "", false},
	} {
		if g := mentions(fsys, v.name, v.s, map[string]bool{}); g != v.want {
			t.Errorf("mentions(%q, %q) = %v, expected %v", v.name, v.s, g, v.want)
		}
	}
}
