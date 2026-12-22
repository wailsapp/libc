// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build android && amd64

package libc // import "modernc.org/libc"

import (
	"unsafe"

	"golang.org/x/sys/unix"
)

// legacySyscall makes a system call that x86_64 kept from before the *at family
// (open, stat, lstat, access, ...) as the call that replaced it. musl on x86_64
// uses the old calls, and Android's seccomp policy for apps stops the process with
// SIGSYS on them. ok is false for every other call, which is made unchanged.
func legacySyscall(n, a1, a2, a3, a4, a5, a6 long) (r long, ok bool) {
	const cwd = long(unix.AT_FDCWD)
	switch uintptr(n) {
	case unix.SYS_OPEN:
		return syscall6(unix.SYS_OPENAT, cwd, a1, a2, a3, 0, 0), true
	case unix.SYS_STAT:
		return syscall6(unix.SYS_NEWFSTATAT, cwd, a1, a2, 0, 0, 0), true
	case unix.SYS_LSTAT:
		return syscall6(unix.SYS_NEWFSTATAT, cwd, a1, a2, unix.AT_SYMLINK_NOFOLLOW, 0, 0), true
	case unix.SYS_ACCESS:
		return syscall6(unix.SYS_FACCESSAT, cwd, a1, a2, 0, 0, 0), true
	case unix.SYS_UNLINK:
		return syscall6(unix.SYS_UNLINKAT, cwd, a1, 0, 0, 0, 0), true
	case unix.SYS_RMDIR:
		return syscall6(unix.SYS_UNLINKAT, cwd, a1, unix.AT_REMOVEDIR, 0, 0, 0), true
	case unix.SYS_MKDIR:
		return syscall6(unix.SYS_MKDIRAT, cwd, a1, a2, 0, 0, 0), true
	case unix.SYS_MKNOD:
		return syscall6(unix.SYS_MKNODAT, cwd, a1, a2, a3, 0, 0), true
	case unix.SYS_RENAME:
		return syscall6(unix.SYS_RENAMEAT, cwd, a1, cwd, a2, 0, 0), true
	case unix.SYS_READLINK:
		return syscall6(unix.SYS_READLINKAT, cwd, a1, a2, a3, 0, 0), true
	case unix.SYS_SYMLINK:
		return syscall6(unix.SYS_SYMLINKAT, a1, cwd, a2, 0, 0, 0), true
	case unix.SYS_LINK:
		return syscall6(unix.SYS_LINKAT, cwd, a1, cwd, a2, 0, 0), true
	case unix.SYS_CHMOD:
		return syscall6(unix.SYS_FCHMODAT, cwd, a1, a2, 0, 0, 0), true
	case unix.SYS_CHOWN:
		return syscall6(unix.SYS_FCHOWNAT, cwd, a1, a2, a3, 0, 0), true
	case unix.SYS_LCHOWN:
		return syscall6(unix.SYS_FCHOWNAT, cwd, a1, a2, a3, unix.AT_SYMLINK_NOFOLLOW, 0), true
	case unix.SYS_PIPE:
		return syscall6(unix.SYS_PIPE2, a1, 0, 0, 0, 0, 0), true
	case unix.SYS_DUP2:
		if a1 == a2 { // dup3 refuses equal descriptors; dup2 checks the one it has
			if r := syscall6(unix.SYS_FCNTL, a1, unix.F_GETFD, 0, 0, 0, 0); r < 0 {
				return r, true
			}
			return a1, true
		}
		return syscall6(unix.SYS_DUP3, a1, a2, 0, 0, 0, 0), true
	case unix.SYS_EPOLL_CREATE:
		if a1 <= 0 {
			return -long(unix.EINVAL), true
		}
		return syscall6(unix.SYS_EPOLL_CREATE1, 0, 0, 0, 0, 0, 0), true
	case unix.SYS_EPOLL_WAIT:
		return syscall6(unix.SYS_EPOLL_PWAIT, a1, a2, a3, a4, 0, 8), true
	case unix.SYS_INOTIFY_INIT:
		return syscall6(unix.SYS_INOTIFY_INIT1, 0, 0, 0, 0, 0, 0), true
	case unix.SYS_EVENTFD:
		return syscall6(unix.SYS_EVENTFD2, a1, 0, 0, 0, 0, 0), true
	case unix.SYS_SIGNALFD:
		return syscall6(unix.SYS_SIGNALFD4, a1, a2, a3, 0, 0, 0), true
	case unix.SYS_POLL:
		if a3 < 0 {
			return syscall6(unix.SYS_PPOLL, a1, a2, 0, 0, 8, 0), true
		}
		ts := unix.NsecToTimespec(int64(a3) * 1e6)
		r1, _, err := unix.Syscall6(unix.SYS_PPOLL, uintptr(a1), uintptr(a2), uintptr(unsafe.Pointer(&ts)), 0, 8, 0)
		return result(r1, err), true
	case unix.SYS_UTIMES:
		if a2 == 0 {
			return syscall6(unix.SYS_UTIMENSAT, cwd, a1, 0, 0, 0, 0), true
		}
		tv := (*[2]unix.Timeval)(unsafe.Pointer(uintptr(a2)))
		ts := [2]unix.Timespec{unix.NsecToTimespec(tv[0].Nano()), unix.NsecToTimespec(tv[1].Nano())}
		dir := cwd
		r1, _, err := unix.Syscall6(unix.SYS_UTIMENSAT, uintptr(dir), uintptr(a1), uintptr(unsafe.Pointer(&ts)), 0, 0, 0)
		return result(r1, err), true
	}
	return 0, false
}

func syscall6(n uintptr, a1, a2, a3, a4, a5, a6 long) long {
	r1, _, err := unix.Syscall6(n, uintptr(a1), uintptr(a2), uintptr(a3), uintptr(a4), uintptr(a5), uintptr(a6))
	return result(r1, err)
}

func result(r1 uintptr, err unix.Errno) long {
	if err != 0 {
		return long(-err)
	}
	return long(r1)
}
