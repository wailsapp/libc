#include <stdlib.h>
#include "syscall.h"

/* modernc.org/libc: __exit_unwind, in exit_unwind_musl.go, panics with an
 * ExitError when the calling TLS unwinds exits, see (*TLS).SetExitUnwind, and
 * returns otherwise. */
void __exit_unwind(int);

_Noreturn void _Exit(int ec)
{
	__exit_unwind(ec);
	__syscall(SYS_exit_group, ec);
	for (;;) __syscall(SYS_exit, ec);
}
