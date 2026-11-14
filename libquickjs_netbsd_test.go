// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package libc // import "modernc.org/libc"

import (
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

// TestClockNetBSD checks that clock counts processor time, not wall time, in
// CLOCKS_PER_SEC units, 100 a second. libquickjs's run-test262 divides by
// CLOCKS_PER_SEC to report its run time.
func TestClockNetBSD(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	if g, e := time.CLOCKS_PER_SEC, 100; g != e {
		t.Fatalf("CLOCKS_PER_SEC = %d, want %d", g, e)
	}

	// Spin until the process used 0.3 s of processor time. On a loaded
	// machine that takes longer than 0.3 s.
	c0, cpu0 := Xclock(tls), cpuTime(t)
	for deadline := gotime.Now().Add(30 * gotime.Second); cpuTime(t)-cpu0 < 300*gotime.Millisecond; {
		if gotime.Now().After(deadline) {
			t.Skip("no 0.3 s of processor time in 30 s")
		}
	}
	if d := Xclock(tls) - c0; d < 25 || d > 60 {
		t.Errorf("clock advanced by %d over 0.3 s of processor time, want about 30", d)
	}

	// Sleeping uses next to no processor time.
	c0 = Xclock(tls)
	gotime.Sleep(300 * gotime.Millisecond)
	if d := Xclock(tls) - c0; d > 10 {
		t.Errorf("clock advanced by %d over a 0.3 s sleep, want about 0", d)
	}
}
