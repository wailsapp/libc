// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux && (amd64 || arm64 || loong64 || ppc64le || s390x || riscv64 || 386 || arm)

package libc // import "modernc.org/libc"

import (
	"testing"
	"unsafe"
)

func epollData(ev *Tepoll_event) *uint64 { return (*uint64)(unsafe.Pointer(&ev.Fdata)) }

// TestEpoll checks that the data registered with epoll_ctl comes back intact
// from epoll_wait and epoll_pwait. On x86_64 the kernel's struct epoll_event
// is packed, but Tepoll_event, like the struct of C compiled by cc/v4, is not.
func TestEpoll(t *testing.T) {
	tls := NewTLS()

	defer tls.Close()

	ep := Xepoll_create1(tls, EPOLL_CLOEXEC)
	if ep < 0 {
		t.Fatalf("epoll_create1: errno %d", *(*int32)(unsafe.Pointer(X__errno_location(tls))))
	}

	defer Xclose(tls, ep)

	const n = 8
	fds := tls.Alloc(2 * 4 * n)

	defer tls.Free(2 * 4 * n)

	fd := func(i, end int) int32 { return *(*int32)(unsafe.Pointer(fds + uintptr(8*i+4*end))) }
	ev := tls.Alloc(int(unsafe.Sizeof(Tepoll_event{})))

	defer tls.Free(int(unsafe.Sizeof(Tepoll_event{})))

	e := (*Tepoll_event)(unsafe.Pointer(ev))
	want := map[uint64]bool{}
	b := tls.Alloc(1)

	defer tls.Free(1)

	for i := 0; i < n; i++ {
		if rc := Xpipe(tls, fds+uintptr(8*i)); rc != 0 {
			t.Fatalf("pipe: %d", rc)
		}

		defer Xclose(tls, fd(i, 0))
		defer Xclose(tls, fd(i, 1))

		*e = Tepoll_event{Fevents: EPOLLIN}
		data := 0x1122334455667788 + uint64(i)*0x0101010101010101
		*epollData(e) = data
		if rc := Xepoll_ctl(tls, ep, EPOLL_CTL_ADD, fd(i, 0), ev); rc != 0 {
			t.Fatalf("epoll_ctl: %d", rc)
		}

		want[data] = true
		if rc := Xwrite(tls, fd(i, 1), b, 1); rc != 1 {
			t.Fatalf("write: %d", rc)
		}
	}

	// One pipe more is registered than written to, and the buffer has
	// room for more events than are ready, so the records after the
	// last one returned must be left alone.
	const sentinel = 0xdeadbeefcafef00d
	m := int(unsafe.Sizeof(Tepoll_event{})) * (n + 2)
	out := tls.Alloc(m)

	defer tls.Free(m)

	outs := unsafe.Slice((*Tepoll_event)(unsafe.Pointer(out)), n+2)
	check := func(name string, got int32) {
		if got != n {
			t.Fatalf("%s: %d, expected %d", name, got, n)
		}

		seen := map[uint64]bool{}
		for i := 0; i < n; i++ {
			d := *epollData(&outs[i])
			if outs[i].Fevents != EPOLLIN || !want[d] || seen[d] {
				t.Errorf("%s: event %d: events %#x data %#x", name, i, outs[i].Fevents, d)
			}
			seen[d] = true
		}
		for i := n; i < n+2; i++ {
			if g := *epollData(&outs[i]); outs[i].Fevents != 0x5a5a5a5a || g != sentinel {
				t.Errorf("%s: event %d overwritten: events %#x data %#x", name, i, outs[i].Fevents, g)
			}
		}
	}
	reset := func() {
		for i := range outs {
			outs[i] = Tepoll_event{Fevents: 0x5a5a5a5a}
			*epollData(&outs[i]) = sentinel
		}
	}
	reset()
	check("epoll_wait", Xepoll_wait(tls, ep, out, n+2, 1000))

	reset()
	set := tls.Alloc(int(unsafe.Sizeof(Tsigset_t{})))

	defer tls.Free(int(unsafe.Sizeof(Tsigset_t{})))

	Xsigemptyset(tls, set)
	check("epoll_pwait", Xepoll_pwait(tls, ep, out, n+2, 1000, set))

	// Modify one registration, delete another with a NULL event.
	*e = Tepoll_event{Fevents: EPOLLIN}
	*epollData(e) = 42
	if rc := Xepoll_ctl(tls, ep, EPOLL_CTL_MOD, fd(0, 0), ev); rc != 0 {
		t.Fatalf("epoll_ctl MOD: %d", rc)
	}

	if rc := Xepoll_ctl(tls, ep, EPOLL_CTL_DEL, fd(1, 0), 0); rc != 0 {
		t.Fatalf("epoll_ctl DEL: %d", rc)
	}

	delete(want, 0x1122334455667788)
	delete(want, 0x1122334455667788+0x0101010101010101)
	want[42] = true
	reset()
	if g, e := Xepoll_wait(tls, ep, out, n+2, 1000), int32(n-1); g != e {
		t.Fatalf("epoll_wait: %d, expected %d", g, e)
	}

	for i := 0; i < n-1; i++ {
		if d := *epollData(&outs[i]); !want[d] {
			t.Errorf("after MOD and DEL: event %d: data %#x", i, d)
		}
	}
}
