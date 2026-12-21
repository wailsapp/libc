// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package headers // import "modernc.org/libc/headers"

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// TestFS checks that FS returns exactly the target's include tree plus musl's
// COPYRIGHT, so that the archive cannot go stale when the generator rewrites
// the tree.
func TestFS(t *testing.T) {
	if runtime.GOOS == "darwin" {
		testSDKFS(t)
		return
	}

	if _, _, err := SDK(); err == nil {
		t.Error("SDK succeeded on a target whose headers are not an installed SDK")
	}

	if _, _, err := Compiler(); err == nil {
		t.Error("Compiler succeeded on a target whose headers are not an installed compiler's")
	}

	compilerFS, compilerErr := CompilerFS()
	fsys, err := FS()
	if archive == "" {
		if err == nil {
			t.Fatal("FS succeeded on a target without headers")
		}

		if compilerErr == nil {
			t.Fatal("CompilerFS succeeded on a target without headers")
		}

		t.Skipf("no headers for %s/%s", runtime.GOOS, runtime.GOARCH)
	}

	if err != nil {
		t.Fatal(err)
	}

	if err := fstest.TestFS(fsys, "COPYRIGHT", "stdio.h", "bits/alltypes.h", "sys/types.h"); err != nil {
		t.Fatal(err)
	}

	// FS has the compiler's headers, CompilerFS is empty.
	if compilerErr != nil {
		t.Fatal(compilerErr)
	}

	if err := fstest.TestFS(compilerFS); err != nil {
		t.Fatal(err)
	}

	if entries, err := fs.ReadDir(compilerFS, "."); err != nil || len(entries) != 0 {
		t.Fatalf("CompilerFS: %v entries, %v", len(entries), err)
	}

	for _, name := range []string{"stddef.h", "stdarg.h", "stdbool.h", "float.h", "limits.h", "stdint.h"} {
		if _, err := fs.Stat(fsys, name); err != nil {
			t.Errorf("FS: %v", err)
		}
	}

	root := filepath.Join("..", "include", runtime.GOOS, runtime.GOARCH)
	want := map[string]bool{"COPYRIGHT": true}
	if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}

		nm := filepath.ToSlash(rel)
		want[nm] = true
		e, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		g, err := fs.ReadFile(fsys, nm)
		if err != nil {
			t.Errorf("%s: %v", nm, err)
			return nil
		}

		if !bytes.Equal(g, e) {
			t.Errorf("%s: differs from %s", nm, path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if err := fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && !want[path] {
			t.Errorf("%s: not in %s", path, root)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}

	b, err := fs.ReadFile(fsys, "COPYRIGHT")
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Contains(b, []byte("musl as a whole is licensed under the following standard MIT license")) {
		t.Error("COPYRIGHT is not musl's")
	}
}

// TestArchiveDeterministic checks the properties mkzip.go gives the archive.
func TestArchiveDeterministic(t *testing.T) {
	if archive == "" {
		t.Skipf("no headers for %s/%s", runtime.GOOS, runtime.GOARCH)
	}

	r, err := zip.NewReader(strings.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatal(err)
	}

	mtime := time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)
	var names []string
	for _, f := range r.File {
		names = append(names, f.Name)
		if f.Method != zip.Deflate || !f.Modified.Equal(mtime) || f.Mode() != 0o644 || strings.HasSuffix(f.Name, "/") {
			t.Errorf("%s: method %d, mtime %v, mode %v", f.Name, f.Method, f.Modified, f.Mode())
		}
	}
	if !slices.IsSorted(names) {
		t.Error("names are not sorted")
	}
}

// TestLinkerDropsArchive checks that a binary carries the archive only if it
// calls FS.
func TestLinkerDropsArchive(t *testing.T) {
	if testing.Short() {
		t.Skip("builds two binaries")
	}

	if archive == "" {
		t.Skipf("no headers for %s/%s", runtime.GOOS, runtime.GOARCH)
	}

	probe := archive[len(archive)/2:][:256]
	for _, v := range []struct {
		pkg  string
		want bool
	}{
		{"nofs", false},
		{"withfs", true},
	} {
		bin := filepath.Join(t.TempDir(), v.pkg)
		if out, err := exec.Command("go", "build", "-o", bin, "./testdata/"+v.pkg).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", v.pkg, err, out)
		}

		b, err := os.ReadFile(bin)
		if err != nil {
			t.Fatal(err)
		}

		if g := strings.Contains(string(b), probe); g != v.want {
			t.Errorf("%s: archive in binary %v, want %v (binary size %d)", v.pkg, g, v.want, len(b))
		}
	}
}
