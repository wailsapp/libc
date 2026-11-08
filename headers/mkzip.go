// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build ignore

// mkzip writes <goos>_<goarch>.zip, the archive the headers package embeds
// for a target, from ../include/<goos>/<goarch>, which libc's generator
// writes, and musl's copyright notice ../COPYRIGHT-MUSL, stored as COPYRIGHT
// in the root of the archive.
//
//	go run mkzip.go [goos goarch]
//
// Without arguments it writes the archive of every target that has one, else
// that of the given target. A target has an archive when the package has its
// headers_<goos>_<goarch>.go, which embeds it. For any other target mkzip
// does nothing. To add a target, add its headers_<goos>_<goarch>.go, exclude
// the target in headers_other.go and run mkzip.
//
// The archive is deterministic: sorted names, a fixed mtime and mode, no
// directory entries. An archive whose files are already those mkzip would
// write is left alone, so that a different compress/flate, which may compress
// differently, does not rewrite it.
package main

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

var mtime = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)

func main() {
	var targets [][2]string
	switch len(os.Args) {
	case 1:
		m, err := filepath.Glob("headers_*_*.go")
		if err != nil {
			fail(err)
		}

		for _, v := range m {
			a := strings.Split(strings.TrimSuffix(strings.TrimPrefix(v, "headers_"), ".go"), "_")
			if len(a) == 2 && a[1] != "test" {
				targets = append(targets, [2]string{a[0], a[1]})
			}
		}
	case 3:
		targets = append(targets, [2]string{os.Args[1], os.Args[2]})
	default:
		fail(fmt.Errorf("usage: go run mkzip.go [goos goarch]"))
	}
	for _, v := range targets {
		if err := write(v[0], v[1]); err != nil {
			fail(err)
		}
	}
}

func fail(err error) {
	fmt.Fprintf(os.Stderr, "mkzip: %v\n", err)
	os.Exit(1)
}

func write(goos, goarch string) error {
	if _, err := os.Stat(fmt.Sprintf("headers_%s_%s.go", goos, goarch)); err != nil {
		fmt.Printf("mkzip: %s/%s: no headers_%[1]s_%[2]s.go, nothing to do\n", goos, goarch)
		return nil
	}

	files, err := collect(goos, goarch)
	if err != nil {
		return err
	}

	fn := fmt.Sprintf("%s_%s.zip", goos, goarch)
	if same(fn, files) {
		fmt.Printf("mkzip: %s is up to date\n", fn)
		return nil
	}

	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	w.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(out, flate.BestCompression)
	})
	for _, nm := range sortedNames(files) {
		h := &zip.FileHeader{Name: nm, Method: zip.Deflate, Modified: mtime}
		h.SetMode(0o644)
		f, err := w.CreateHeader(h)
		if err != nil {
			return err
		}

		if _, err := f.Write(files[nm]); err != nil {
			return err
		}
	}
	if err := w.Close(); err != nil {
		return err
	}

	if err := os.WriteFile(fn, buf.Bytes(), 0o644); err != nil {
		return err
	}

	fmt.Printf("mkzip: wrote %s, %d files, %d bytes\n", fn, len(files), buf.Len())
	return nil
}

// collect returns the files of the archive of goos/goarch by name.
func collect(goos, goarch string) (map[string][]byte, error) {
	root := filepath.Join("..", "include", goos, goarch)
	files := map[string][]byte{}
	if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		if !d.Type().IsRegular() {
			return fmt.Errorf("%s: not a regular file", path)
		}

		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}

		files[filepath.ToSlash(rel)] = b
		return nil
	}); err != nil {
		return nil, err
	}

	if len(files) == 0 {
		return nil, fmt.Errorf("%s: no files", root)
	}

	if _, ok := files["COPYRIGHT"]; ok {
		return nil, fmt.Errorf("%s: unexpected COPYRIGHT", root)
	}

	// The generator copies COPYRIGHT-MUSL from the musl archive before it
	// runs mkzip.
	b, err := os.ReadFile(filepath.Join("..", "COPYRIGHT-MUSL"))
	if err != nil {
		return nil, fmt.Errorf("%v (it is musl's COPYRIGHT, see ../generator.go)", err)
	}

	files["COPYRIGHT"] = b
	return files, nil
}

func sortedNames(files map[string][]byte) (r []string) {
	for k := range files {
		r = append(r, k)
	}
	slices.Sort(r)
	return r
}

// same reports whether the archive fn holds exactly files, in the order and
// with the metadata write gives them.
func same(fn string, files map[string][]byte) bool {
	r, err := zip.OpenReader(fn)
	if err != nil {
		return false
	}

	defer r.Close()

	names := sortedNames(files)
	if len(r.File) != len(names) {
		return false
	}

	for i, f := range r.File {
		if f.Name != names[i] || f.Method != zip.Deflate || !f.Modified.Equal(mtime) || f.Mode() != 0o644 {
			return false
		}

		rc, err := f.Open()
		if err != nil {
			return false
		}

		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil || !bytes.Equal(b, files[f.Name]) {
			return false
		}
	}
	return true
}
