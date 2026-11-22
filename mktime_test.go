// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build (linux && (amd64 || arm64 || loong64 || ppc64le || s390x || riscv64 || 386 || arm)) || darwin || freebsd || illumos || netbsd || openbsd

package libc // import "modernc.org/libc"

import (
	"testing"
	"unsafe"

	"modernc.org/libc/errno"
	"modernc.org/libc/time"
)

// mktime normalizes every field of tm, honors tm_isdst >= 0 for the offset,
// and fails with EOVERFLOW. Both paths run it, so musl is the reference.
func TestMktime(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	cstr := func(s string) uintptr {
		p, err := CString(s)
		if err != nil {
			t.Fatal(err)
		}

		return p
	}
	name := cstr("TZ")
	defer Xfree(tls, name)
	if old := Xgetenv(tls, name); old != 0 {
		v := cstr(GoString(old))
		defer func() { Xsetenv(tls, name, v, 1); Xfree(tls, v) }()
	} else {
		defer Xunsetenv(tls, name)
	}
	setTZ := func(s string) {
		v := cstr(s)
		defer Xfree(tls, v)
		if Xsetenv(tls, name, v, 1) != 0 {
			t.Fatalf("setenv TZ=%s failed", s)
		}
	}

	ptm := Xcalloc(tls, 1, Tsize_t(unsafe.Sizeof(time.Tm{})))
	defer Xfree(tls, ptm)
	tm := (*time.Tm)(unsafe.Pointer(ptm))
	type fields struct{ year, mon, mday, hour, min, sec, wday, yday, isdst int32 }
	got := func() fields {
		return fields{tm.Ftm_year, tm.Ftm_mon, tm.Ftm_mday, tm.Ftm_hour, tm.Ftm_min, tm.Ftm_sec, tm.Ftm_wday, tm.Ftm_yday, tm.Ftm_isdst}
	}
	for _, test := range []struct {
		tz   string
		in   fields // wday and yday are garbage on input
		want int64
		out  fields
	}{
		// Lua's files.lua: os.time{year=2005, month=1, day=1, hour=1, min=0, sec=-3602}.
		{"UTC0", fields{105, 0, 1, 1, 0, -3602, 9, 999, -1}, 1104537598, fields{104, 11, 31, 23, 59, 58, 5, 365, 0}},
		// Month 13 of 2024, day -1, 25:61:61: 2025-01-31 02:02:01.
		{"UTC0", fields{124, 13, -1, 25, 61, 61, 0, 0, 0}, 1738288921, fields{125, 0, 31, 2, 2, 1, 5, 30, 0}},
		// 02:30 on 2024-10-27 happens twice in this zone; tm_isdst picks which.
		{"CET-1CEST,M3.5.0,M10.5.0/3", fields{124, 9, 27, 2, 30, 0, 0, 0, 1}, 1729989000, fields{124, 9, 27, 2, 30, 0, 0, 300, 1}},
		{"CET-1CEST,M3.5.0,M10.5.0/3", fields{124, 9, 27, 2, 30, 0, 0, 0, 0}, 1729992600, fields{124, 9, 27, 2, 30, 0, 0, 300, 0}},
		// July 1 12:00: tm_isdst -1 lets the zone pick EDT; 0 reads it as EST,
		// which is 13:00 EDT.
		{"EST5EDT,M3.2.0,M11.1.0", fields{126, 6, 1, 12, 0, 0, 0, 0, -1}, 1782921600, fields{126, 6, 1, 12, 0, 0, 3, 181, 1}},
		{"EST5EDT,M3.2.0,M11.1.0", fields{126, 6, 1, 12, 0, 0, 0, 0, 0}, 1782925200, fields{126, 6, 1, 13, 0, 0, 3, 181, 1}},
		// tm_isdst 1 in January: the wall time is read with the DST offset.
		{"CET-1CEST,M3.5.0,M10.5.0/3", fields{124, 0, 15, 12, 0, 0, 0, 0, 1}, 1705312800, fields{124, 0, 15, 11, 0, 0, 1, 14, 0}},
	} {
		setTZ(test.tz)
		*tm = time.Tm{}
		tm.Ftm_year, tm.Ftm_mon, tm.Ftm_mday, tm.Ftm_hour, tm.Ftm_min, tm.Ftm_sec = test.in.year, test.in.mon, test.in.mday, test.in.hour, test.in.min, test.in.sec
		tm.Ftm_wday, tm.Ftm_yday, tm.Ftm_isdst = test.in.wday, test.in.yday, test.in.isdst
		if r := Xmktime(tls, ptm); int64(r) != test.want || got() != test.out {
			t.Errorf("TZ=%s mktime(%+v) = %v, %+v; want %v, %+v", test.tz, test.in, r, got(), test.want, test.out)
		}
	}

	// The year after tm_year INT_MAX does not fit tm_year.
	setTZ("UTC0")
	*tm = time.Tm{Ftm_year: 1<<31 - 1, Ftm_mon: 12, Ftm_mday: 1}
	errnop := (*int32)(unsafe.Pointer(X__errno_location(tls)))
	*errnop = 0
	if r := Xmktime(tls, ptm); r != -1 || *errnop != errno.EOVERFLOW {
		t.Errorf("mktime(tm_year INT_MAX, tm_mon 12) = %v, errno %v; want -1, EOVERFLOW (%v)", r, *errnop, errno.EOVERFLOW)
	}

	// Lua's files.lua: the last second of tm_year INT_MAX is the maximum, the
	// next one is too much. A 32-bit time_t holds neither. Ask mktime rather
	// than time.Time_t, which is 32 bits on linux/386 where musl's time_t is not.
	*tm = time.Tm{Ftm_year: 200, Ftm_mday: 1, Ftm_isdst: -1}
	wide := Xmktime(tls, ptm) != -1
	last := time.Tm{Ftm_year: 1<<31 - 1, Ftm_mon: 11, Ftm_mday: 31, Ftm_hour: 23, Ftm_min: 59, Ftm_sec: 59, Ftm_isdst: -1}
	*tm = last
	*errnop = 0
	switch r := Xmktime(tls, ptm); {
	case wide && (r == -1 || tm.Ftm_year != last.Ftm_year || tm.Ftm_mon != 11 || tm.Ftm_mday != 31 || tm.Ftm_sec != 59):
		t.Errorf("mktime(last second of tm_year INT_MAX) = %v, errno %v, tm %+v", r, *errnop, *tm)
	case !wide && (r != -1 || *errnop != errno.EOVERFLOW):
		t.Errorf("mktime(last second of tm_year INT_MAX), 32-bit time_t = %v, errno %v; want -1, EOVERFLOW", r, *errnop)
	}
	*tm = last
	tm.Ftm_sec = 60
	*errnop = 0
	if r := Xmktime(tls, ptm); r != -1 || *errnop != errno.EOVERFLOW || tm.Ftm_sec != 60 {
		t.Errorf("mktime(one second past tm_year INT_MAX) = %v, errno %v, tm_sec %v; want -1, EOVERFLOW, tm unchanged", r, *errnop, tm.Ftm_sec)
	}

	// Lua's files.lua: os.date("%Y", 2^60) must fail, 2^60 s is past tm_year.
	if wide {
		tp := Xmalloc(tls, 8)
		defer Xfree(tls, tp)
		*(*int64)(unsafe.Pointer(tp)) = 1 << 60
		*errnop = 0
		if r := Xlocaltime_r(tls, tp, ptm); r != 0 || *errnop != errno.EOVERFLOW {
			t.Errorf("localtime_r(2^60) = %#x, errno %v; want NULL, EOVERFLOW (%v)", r, *errnop, errno.EOVERFLOW)
		}
		if r := Xlocaltime(tls, tp); r != 0 {
			t.Errorf("localtime(2^60) = %#x, want NULL", r)
		}
	}
}
