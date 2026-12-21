// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package libc // import "modernc.org/libc"

import (
	"testing"
	"unsafe"

	"modernc.org/libc/errno"
	"modernc.org/libc/stdio"
)

// cookieStream is the state behind a funopen stream of the tests.
type cookieStream struct {
	data   []byte // What reads return, from pos.
	pos    int64
	out    []byte // What writes got.
	fail   bool   // Writes and close fail with EIO.
	closed int
}

// funopenTest returns a funopen stream over s with the given functions, any
// of "rwsc", and a TLS, both closed at the end of the test.
func funopenTest(t *testing.T, s *cookieStream, funcs string) (*TLS, uintptr) {
	tls := NewTLS()
	t.Cleanup(tls.Close)
	var r, w, sk, c uintptr
	for _, f := range funcs {
		switch f {
		case 'r':
			r = cFunc(func(tls *TLS, cookie, buf uintptr, n int32) int32 {
				m := copy(unsafe.Slice((*byte)(unsafe.Pointer(buf)), n), s.data[min(s.pos, int64(len(s.data))):])
				s.pos += int64(m)
				return int32(m)
			})
		case 'w':
			w = cFunc(func(tls *TLS, cookie, buf uintptr, n int32) int32 {
				if s.fail {
					tls.setErrno(errno.EIO)
					return -1
				}

				// Write at most 3 bytes at a time, so that the caller must
				// call again.
				n = min(n, 3)
				s.out = append(s.out, unsafe.Slice((*byte)(unsafe.Pointer(buf)), n)...)
				s.pos += int64(n)
				return n
			})
		case 's':
			sk = cFunc(func(tls *TLS, cookie uintptr, off int64, whence int32) int64 {
				switch whence {
				case stdio.SEEK_SET:
				case stdio.SEEK_CUR:
					off += s.pos
				default:
					tls.setErrno(errno.EINVAL)
					return -1
				}
				if off < 0 {
					tls.setErrno(errno.EINVAL)
					return -1
				}

				s.pos = off
				return off
			})
		case 'c':
			c = cFunc(func(tls *TLS, cookie uintptr) int32 {
				s.closed++
				if s.fail {
					tls.setErrno(errno.EIO)
					return -1
				}

				return 0
			})
		}
	}
	f := Xfunopen(tls, 1, r, w, sk, c)
	if f == 0 {
		t.Fatalf("funopen failed, errno %d", tlsErrno(tls))
	}

	return tls, f
}

// tlsErrno returns the errno of tls, as pthread_attr_bsd_test.go does on the
// BSDs.
func tlsErrno(tls *TLS) int32 { return *(*int32)(unsafe.Pointer(tls.errnop)) }

// TestFunopenWrite writes through every stdio output function that has a
// funopen branch, and reads the position back through the seek function.
func TestFunopenWrite(t *testing.T) {
	s := &cookieStream{}
	tls, f := funopenTest(t, s, "wsc")
	Xfputs(tls, mustCString("hello"), f)
	Xfputc(tls, '!', f)
	Xfwrite(tls, mustCString("abcd"), 1, 4, f)
	Xfprintf(tls, f, mustCString("ok"), 0)
	if rc := X__swbuf(tls, 'z', f); rc != 'z' {
		t.Errorf("__swbuf returned %d", rc)
	}

	if w := file(f).s().F_w; w != 0 {
		t.Errorf("_w is %d after __swbuf, expected 0", w)
	}

	if g, e := string(s.out), "hello!abcdokz"; g != e {
		t.Errorf("wrote %q, expected %q", g, e)
	}

	if g, e := Xftell(tls, f), long(len(s.out)); g != e {
		t.Errorf("ftell %d, expected %d", g, e)
	}

	if g := Xfileno(tls, f); g != -1 {
		t.Errorf("fileno %d, expected -1", g)
	}

	if Xferror(tls, f) != 0 {
		t.Error("error indicator set")
	}

	// No read function.
	var b [4]byte
	if n := Xfread(tls, uintptr(unsafe.Pointer(&b[0])), 1, 4, f); n != 0 || Xferror(tls, f) == 0 || tlsErrno(tls) != errno.EBADF {
		t.Errorf("fread: %d, ferror %d, errno %d", n, Xferror(tls, f), tlsErrno(tls))
	}

	if rc := Xfclose(tls, f); rc != 0 || s.closed != 1 {
		t.Errorf("fclose: %d, close function called %d times", rc, s.closed)
	}
}

// TestFunopenRead reads, pushes back, purges and seeks a funopen stream.
func TestFunopenRead(t *testing.T) {
	s := &cookieStream{data: []byte("line1\nline2\n")}
	tls, f := funopenTest(t, s, "rsc")
	buf := Xmalloc(tls, 16)

	defer Xfree(tls, buf)

	if p := Xfgets(tls, buf, 16, f); p == 0 || GoString(buf) != "line1\n" {
		t.Fatalf("fgets: %#x %q", p, GoString(buf))
	}

	if c := Xfgetc(tls, f); c != 'l' {
		t.Errorf("fgetc %q", c)
	}

	if Xungetc(tls, 'L', f) != 'L' || Xfgetc(tls, f) != 'L' {
		t.Error("ungetc")
	}

	// The read function gave all 12 bytes at once, 5 are still buffered.
	if g, e := Xftell(tls, f), long(7); g != e {
		t.Errorf("ftell %d, expected %d", g, e)
	}

	if rc := Xfpurge(tls, f); rc != 0 {
		t.Errorf("fpurge: %d", rc)
	}

	if g, e := Xftell(tls, f), long(12); g != e {
		t.Errorf("ftell after fpurge %d, expected %d", g, e)
	}

	if rc := Xfseek(tls, f, 2, stdio.SEEK_SET); rc != 0 {
		t.Fatalf("fseek: %d", rc)
	}

	if c := Xfgetc(tls, f); c != 'n' {
		t.Errorf("fgetc after fseek %q", c)
	}

	if rc := Xfseek(tls, f, -1, stdio.SEEK_SET); rc != -1 || tlsErrno(tls) != errno.EINVAL {
		t.Errorf("fseek to -1: %d, errno %d", rc, tlsErrno(tls))
	}

	for Xfgetc(tls, f) != stdio.EOF {
	}
	if Xfeof(tls, f) == 0 || Xferror(tls, f) != 0 {
		t.Errorf("feof %d, ferror %d", Xfeof(tls, f), Xferror(tls, f))
	}

	// No write function.
	if Xfputc(tls, 'x', f) != stdio.EOF || Xferror(tls, f) == 0 || tlsErrno(tls) != errno.EBADF {
		t.Errorf("fputc: ferror %d, errno %d", Xferror(tls, f), tlsErrno(tls))
	}

	if rc := Xfclose(tls, f); rc != 0 || s.closed != 1 {
		t.Errorf("fclose: %d, close function called %d times", rc, s.closed)
	}
}

// TestFunopenErrors checks the errors of funopen, of a failing write and
// close function and of a stream without a seek function.
func TestFunopenErrors(t *testing.T) {
	tls := NewTLS()

	defer tls.Close()

	if f := Xfunopen(tls, 1, 0, 0, 0, 0); f != 0 || tlsErrno(tls) != errno.EINVAL {
		t.Errorf("funopen without read and write functions: %#x, errno %d", f, tlsErrno(tls))
	}

	s := &cookieStream{fail: true}
	tls, f := funopenTest(t, s, "wc")
	if Xfputs(tls, mustCString("x"), f) != stdio.EOF || Xferror(tls, f) == 0 || tlsErrno(tls) != errno.EIO {
		t.Errorf("fputs: ferror %d, errno %d", Xferror(tls, f), tlsErrno(tls))
	}

	if rc := Xfseek(tls, f, 0, stdio.SEEK_SET); rc != -1 || tlsErrno(tls) != errno.ESPIPE {
		t.Errorf("fseek: %d, errno %d", rc, tlsErrno(tls))
	}

	if g := Xftell(tls, f); g != -1 || tlsErrno(tls) != errno.ESPIPE {
		t.Errorf("ftell: %d, errno %d", g, tlsErrno(tls))
	}

	tls.setErrno(0)
	if rc := Xfclose(tls, f); rc != stdio.EOF || s.closed != 1 || tlsErrno(tls) != errno.EIO {
		t.Errorf("fclose: %d, close function called %d times, errno %d", rc, s.closed, tlsErrno(tls))
	}
}
