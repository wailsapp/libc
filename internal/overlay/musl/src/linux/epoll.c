#include <sys/epoll.h>
#include <signal.h>
#include <errno.h>
#include <string.h>
#include "syscall.h"

/* modernc.org/libc: on x86_64 the kernel's struct epoll_event is packed, 12
 * bytes with data at offset 4, and so is the one sys/epoll.h declares. cc/v4,
 * which compiles this libc and the C code calling it, ignores
 * __attribute__((__packed__)), and its struct epoll_event is 16 bytes with
 * data at offset 8. epoll_ctl and epoll_pwait therefore convert between the
 * two layouts, for as long as they differ. */
#ifdef __x86_64__
#define KERNEL_EVENT 12
#define CONVERT (sizeof(struct epoll_event) != KERNEL_EVENT)
#endif

int epoll_create(int size)
{
	if (size<=0) return __syscall_ret(-EINVAL);
	return epoll_create1(0);
}

int epoll_create1(int flags)
{
	int r = __syscall(SYS_epoll_create1, flags);
#ifdef SYS_epoll_create
	if (r==-ENOSYS && !flags) r = __syscall(SYS_epoll_create, 1);
#endif
	return __syscall_ret(r);
}

int epoll_ctl(int fd, int op, int fd2, struct epoll_event *ev)
{
#ifdef CONVERT
	unsigned char k[KERNEL_EVENT];
	if (CONVERT && ev) {
		memcpy(k, &ev->events, 4);
		memcpy(k+4, &ev->data, 8);
		ev = (void *)k;
	}
#endif
	return syscall(SYS_epoll_ctl, fd, op, fd2, ev);
}

int epoll_pwait(int fd, struct epoll_event *ev, int cnt, int to, const sigset_t *sigs)
{
	int r = __syscall_cp(SYS_epoll_pwait, fd, ev, cnt, to, sigs, _NSIG/8);
#ifdef SYS_epoll_wait
	if (r==-ENOSYS && !sigs) r = __syscall_cp(SYS_epoll_wait, fd, ev, cnt, to);
#endif
#ifdef CONVERT
	/* The kernel wrote r records of KERNEL_EVENT bytes to the start of
	 * ev. Spread them out in place, the last first, so that no record
	 * is overwritten before it is read. */
	if (CONVERT && r > 0) {
		unsigned char *p = (void *)ev;
		for (int i = r-1; i >= 0; i--) {
			uint32_t events;
			epoll_data_t data;
			memcpy(&events, p+i*KERNEL_EVENT, 4);
			memcpy(&data, p+i*KERNEL_EVENT+4, 8);
			ev[i].events = events;
			ev[i].data = data;
		}
	}
#endif
	return __syscall_ret(r);
}

int epoll_wait(int fd, struct epoll_event *ev, int cnt, int to)
{
	return epoll_pwait(fd, ev, cnt, to, 0);
}

/* ccgo turns the macros left defined here into Go constants. */
#ifdef CONVERT
#undef CONVERT
#undef KERNEL_EVENT
#endif
