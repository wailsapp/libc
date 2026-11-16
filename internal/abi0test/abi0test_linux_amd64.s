// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

#include "funcdata.h"
#include "textflag.h"

// Each function takes the *TLS at 0(FP), as the Y functions pass it.

TEXT exit42<>(SB),NOSPLIT,$0-8
	MOVL $42, DI
	MOVL $231, AX // SYS_exit_group
	SYSCALL
	RET

TEXT storeI<>(SB),NOSPLIT,$0-12
	MOVLQSX sig+8(FP), AX
	MOVQ AX, ·Got(SB)
	RET

TEXT storeIPP<>(SB),NOSPLIT,$0-32
	MOVLQSX sig+8(FP), AX
	MOVQ AX, ·Got(SB)
	MOVQ info+16(FP), AX
	MOVQ AX, ·N(SB)
	RET

TEXT storeP<>(SB),NOSPLIT,$0-16
	MOVQ arg+8(FP), AX
	MOVQ AX, ·Got(SB)
	RET

TEXT entry<>(SB),NOSPLIT,$0-24
	MOVQ arg+8(FP), AX
	INCQ AX
	MOVQ AX, ret+16(FP)
	RET

TEXT write<>(SB),NOSPLIT,$0-40
	MOVQ n+24(FP), AX
	ADDQ AX, ·N(SB)
	MOVQ AX, ret+32(FP)
	RET

TEXT seek<>(SB),NOSPLIT,$0-36
	MOVL $-1, ret+32(FP)
	RET

TEXT close<>(SB),NOSPLIT,$0-20
	MOVQ cookie+8(FP), AX
	MOVQ AX, ·Got(SB)
	MOVL $0, ret+16(FP)
	RET

TEXT ·exit42Addr(SB),NOSPLIT,$0-8
	LEAQ exit42<>(SB), AX
	MOVQ AX, ret+0(FP)
	RET

TEXT ·storeIAddr(SB),NOSPLIT,$0-8
	LEAQ storeI<>(SB), AX
	MOVQ AX, ret+0(FP)
	RET

TEXT ·storeIPPAddr(SB),NOSPLIT,$0-8
	LEAQ storeIPP<>(SB), AX
	MOVQ AX, ret+0(FP)
	RET

TEXT ·storePAddr(SB),NOSPLIT,$0-8
	LEAQ storeP<>(SB), AX
	MOVQ AX, ret+0(FP)
	RET

TEXT ·entryAddr(SB),NOSPLIT,$0-8
	LEAQ entry<>(SB), AX
	MOVQ AX, ret+0(FP)
	RET

TEXT ·writeAddr(SB),NOSPLIT,$0-8
	LEAQ write<>(SB), AX
	MOVQ AX, ret+0(FP)
	RET

TEXT ·seekAddr(SB),NOSPLIT,$0-8
	LEAQ seek<>(SB), AX
	MOVQ AX, ret+0(FP)
	RET

TEXT ·closeAddr(SB),NOSPLIT,$0-8
	LEAQ close<>(SB), AX
	MOVQ AX, ret+0(FP)
	RET

// func CallXalloca(tls, n uintptr) uintptr
TEXT ·CallXalloca(SB),$24-24
	GO_ARGS
	NO_LOCAL_POINTERS
	MOVQ tls+0(FP), AX
	MOVQ AX, 0(SP)
	MOVQ n+8(FP), AX
	MOVQ AX, 8(SP)
	CALL modernc·org∕libc·Xalloca(SB)
	MOVQ 16(SP), AX
	MOVQ AX, ret+16(FP)
	RET
