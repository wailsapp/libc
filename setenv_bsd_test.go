// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build freebsd || netbsd || openbsd

package libc // import "modernc.org/libc"

import (
	"fmt"
	"testing"
	"unsafe"

	"modernc.org/libc/errno"
	"modernc.org/libc/time"
)

func cGetenv(tls *TLS, name string) (string, bool) {
	p := Xgetenv(tls, mustCString(name))
	return GoString(p), p != 0
}

// TestSetenvBSD checks setenv and unsetenv against getenv, the environ array
// and the local time of localtime. FreeBSD's are musl's, the others those of
// setenv_bsd.go.
func TestSetenvBSD(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	tz, hadTZ := cGetenv(tls, "TZ")
	defer func() {
		if hadTZ {
			Xsetenv(tls, mustCString("TZ"), mustCString(tz), 1)
		} else {
			Xunsetenv(tls, mustCString("TZ"))
		}
	}()

	check := func(name, want string, wantOK bool) {
		t.Helper()
		if g, ok := cGetenv(tls, name); g != want || ok != wantOK {
			t.Fatalf("getenv(%q) = %q, %v, want %q, %v", name, g, ok, want, wantOK)
		}
	}
	setenv := func(name, value string, overwrite int32) {
		t.Helper()
		if rc := Xsetenv(tls, mustCString(name), mustCString(value), overwrite); rc != 0 {
			t.Fatalf("setenv(%q, %q, %d) = %d, errno %d", name, value, overwrite, rc, tlsErrno(tls))
		}
	}
	unsetenv := func(name string) {
		t.Helper()
		if rc := Xunsetenv(tls, mustCString(name)); rc != 0 {
			t.Fatalf("unsetenv(%q) = %d, errno %d", name, rc, tlsErrno(tls))
		}
	}

	const a, ab = "LIBC_TEST_A", "LIBC_TEST_AB"
	unsetenv(a)
	unsetenv(ab)
	check(a, "", false)
	setenv(a, "1", 0)
	check(a, "1", true)
	setenv(ab, "2", 1)
	check(a, "1", true)
	check(ab, "2", true)
	setenv(a, "3", 0)
	check(a, "1", true)
	setenv(a, "", 1)
	check(a, "", true)
	setenv(a, "4", 1)
	check(a, "4", true)
	unsetenv(a)
	check(a, "", false)
	check(ab, "2", true)
	unsetenv(a)
	unsetenv(ab)
	check(ab, "", false)

	// Enough new names to move environ, then remove them again.
	n := 0
	for p := Environ(); *(*uintptr)(unsafe.Pointer(p + uintptr(n)*uintptrSize)) != 0; n++ {
	}
	for i := range 100 {
		setenv(fmt.Sprintf("LIBC_TEST_%d", i), fmt.Sprint(i), 0)
	}
	for i := range 100 {
		check(fmt.Sprintf("LIBC_TEST_%d", i), fmt.Sprint(i), true)
	}
	for i := range 100 {
		unsetenv(fmt.Sprintf("LIBC_TEST_%d", i))
	}
	m := 0
	for p := Environ(); *(*uintptr)(unsafe.Pointer(p + uintptr(m)*uintptrSize)) != 0; m++ {
	}
	if m != n {
		t.Fatalf("environ has %d entries, want %d", m, n)
	}

	for _, name := range []string{"", "A=B", "=A"} {
		if rc := Xsetenv(tls, mustCString(name), mustCString("x"), 1); rc != -1 || tlsErrno(tls) != errno.EINVAL {
			t.Errorf("setenv(%q) = %d, errno %d, want -1, EINVAL", name, rc, tlsErrno(tls))
		}

		if rc := Xunsetenv(tls, mustCString(name)); rc != -1 || tlsErrno(tls) != errno.EINVAL {
			t.Errorf("unsetenv(%q) = %d, errno %d, want -1, EINVAL", name, rc, tlsErrno(tls))
		}
	}
	if rc := Xsetenv(tls, 0, mustCString("x"), 1); rc != -1 || tlsErrno(tls) != errno.EINVAL {
		t.Errorf("setenv(NULL) = %d, errno %d, want -1, EINVAL", rc, tlsErrno(tls))
	}

	// TZ set by setenv is the local time zone, as run-test262 of libquickjs expects.
	tp := cAlloc(t, tls, 8)
	*(*time.Time_t)(unsafe.Pointer(tp)) = 1782907200 // 2026-07-01 12:00 UTC
	for _, v := range []struct {
		tz     string
		hour   int32
		gmtoff int64
	}{
		{"America/Los_Angeles", 5, -25200},
		{"UTC", 12, 0},
		{"Europe/Berlin", 14, 7200},
	} {
		setenv("TZ", v.tz, 1)
		tm := (*time.Tm)(unsafe.Pointer(Xlocaltime(tls, tp)))
		if tm.Ftm_hour != v.hour || int64(tm.Ftm_gmtoff) != v.gmtoff {
			t.Errorf("TZ=%s: localtime hour %d, gmtoff %d, want %d, %d", v.tz, tm.Ftm_hour, tm.Ftm_gmtoff, v.hour, v.gmtoff)
		}
	}
}
