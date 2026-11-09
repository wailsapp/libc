#include <stdlib.h>
#include "libc.h"

/* modernc.org/libc: when the calling TLS unwinds exits, see
 * (*TLS).SetExitUnwind, __quick_exit_unwind, in exit_unwind_musl.go, runs the
 * at_quick_exit handlers registered with the TLS and panics with an ExitError.
 * Otherwise it returns. */
void __quick_exit_unwind(int);

static void dummy() { }
weak_alias(dummy, __funcs_on_quick_exit);

_Noreturn void quick_exit(int code)
{
	__quick_exit_unwind(code);
	__funcs_on_quick_exit();
	_Exit(code);
}
