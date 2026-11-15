// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build darwin || freebsd || illumos || netbsd || openbsd

package libc // import "modernc.org/libc"

import (
	"runtime"
	"testing"
	gotime "time"

	"golang.org/x/sys/unix"
	"modernc.org/libc/time"
)

func cpuTime(t *testing.T) gotime.Duration {
	var ru unix.Rusage
	if err := unix.Getrusage(unix.RUSAGE_SELF, &ru); err != nil {
		t.Fatal(err)
	}

	return gotime.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}

// TestClockCPU checks that clock counts processor time, not wall time, in
// CLOCKS_PER_SEC units, as the system's own clock does. libquickjs's
// run-test262 divides by CLOCKS_PER_SEC to report its run time.
func TestClockCPU(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	// The CLOCKS_PER_SEC of the system headers.
	cps := map[string]int64{"darwin": 1000000, "freebsd": 128, "illumos": 1000000, "netbsd": 100, "openbsd": 100}[runtime.GOOS]
	if g := int64(time.CLOCKS_PER_SEC); g != cps {
		t.Fatalf("CLOCKS_PER_SEC = %d, want %d", g, cps)
	}

	// Spin until the process used 0.3 s of processor time. On a loaded
	// machine that takes longer than 0.3 s.
	c0, cpu0 := Xclock(tls), cpuTime(t)
	for deadline := gotime.Now().Add(30 * gotime.Second); cpuTime(t)-cpu0 < 300*gotime.Millisecond; {
		if gotime.Now().After(deadline) {
			t.Skip("no 0.3 s of processor time in 30 s")
		}
	}
	if d := int64(Xclock(tls) - c0); d < cps/4 || d > cps*6/10 {
		t.Errorf("clock advanced by %d over 0.3 s of processor time, want about %d", d, cps*3/10)
	}

	// Sleeping uses next to no processor time.
	c0 = Xclock(tls)
	gotime.Sleep(300 * gotime.Millisecond)
	if d := int64(Xclock(tls) - c0); d > cps/10 {
		t.Errorf("clock advanced by %d over a 0.3 s sleep, want about 0", d)
	}
}
