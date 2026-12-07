// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build darwin || freebsd || illumos || netbsd

package libc // import "modernc.org/libc"

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
	"modernc.org/libc/errno"
	"modernc.org/libc/sys/types"
)

// TestSendtoRecvfrom sends a UDP datagram over the loopback with sendto and
// receives it with recvfrom, which reports the sender.
func TestSendtoRecvfrom(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	errnoOf := func() int32 { return *(*int32)(unsafe.Pointer(tls.errnop)) }
	udp := func() (fd, port int) {
		fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM, 0)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { unix.Close(fd) })
		if err := unix.Bind(fd, &unix.SockaddrInet4{Addr: [4]byte{127, 0, 0, 1}}); err != nil {
			t.Fatal(err)
		}

		sa, err := unix.Getsockname(fd)
		if err != nil {
			t.Fatal(err)
		}

		return fd, sa.(*unix.SockaddrInet4).Port
	}
	rfd, rport := udp()
	sfd, sport := udp()

	// sin_len, where there is one, may stay zero: the kernel sets it.
	saSize := unsafe.Sizeof(unix.RawSockaddrInet4{})
	dst := Xcalloc(tls, 1, types.Size_t(saSize))
	defer Xfree(tls, dst)
	sa := (*unix.RawSockaddrInet4)(unsafe.Pointer(dst))
	sa.Family = unix.AF_INET
	sa.Addr = [4]byte{127, 0, 0, 1}
	*(*[2]byte)(unsafe.Pointer(&sa.Port)) = [2]byte{byte(rport >> 8), byte(rport)}

	msg := "hello, recvfrom"
	buf := Xcalloc(tls, 1, 64)
	defer Xfree(tls, buf)
	copy(unsafe.Slice((*byte)(unsafe.Pointer(buf)), 64), msg)
	if r := Xsendto(tls, int32(sfd), buf, types.Size_t(len(msg)), 0, dst, socklen_t(saSize)); r != types.Ssize_t(len(msg)) {
		t.Fatalf("sendto: %v, errno %v", r, errnoOf())
	}

	src := Xcalloc(tls, 1, types.Size_t(saSize))
	defer Xfree(tls, src)
	srclen := Xmalloc(tls, 4)
	defer Xfree(tls, srclen)
	*(*uint32)(unsafe.Pointer(srclen)) = uint32(saSize)
	rbuf := Xcalloc(tls, 1, 64)
	defer Xfree(tls, rbuf)
	n := Xrecvfrom(tls, int32(rfd), rbuf, 64, 0, src, srclen)
	if n != types.Ssize_t(len(msg)) {
		t.Fatalf("recvfrom: %v, errno %v", n, errnoOf())
	}

	if g := string(unsafe.Slice((*byte)(unsafe.Pointer(rbuf)), n)); g != msg {
		t.Fatalf("recvfrom: %q, want %q", g, msg)
	}

	from := (*unix.RawSockaddrInet4)(unsafe.Pointer(src))
	p := *(*[2]byte)(unsafe.Pointer(&from.Port))
	if g := int(p[0])<<8 | int(p[1]); from.Family != unix.AF_INET || g != sport || from.Addr != [4]byte{127, 0, 0, 1} {
		t.Fatalf("recvfrom: from family %v %v:%v, want %v 127.0.0.1:%v", from.Family, from.Addr, g, unix.AF_INET, sport)
	}

	if g := *(*uint32)(unsafe.Pointer(srclen)); g != uint32(saSize) {
		t.Fatalf("recvfrom: address length %v, want %v", g, saSize)
	}

	// Without an address on an unconnected socket.
	if r, e := Xsendto(tls, int32(sfd), buf, 1, 0, 0, 0), errnoOf(); r != -1 || e != errno.EDESTADDRREQ {
		t.Fatalf("sendto without an address: %v, errno %v, want -1 EDESTADDRREQ", r, e)
	}

	if r, e := Xrecvfrom(tls, int32(rfd), rbuf, 64, int32(unix.MSG_DONTWAIT), 0, 0), errnoOf(); r != -1 || e != errno.EAGAIN {
		t.Fatalf("recvfrom of nothing: %v, errno %v, want -1 EAGAIN", r, e)
	}
}
