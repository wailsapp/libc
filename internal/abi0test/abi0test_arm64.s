// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux || darwin

#include "funcdata.h"
#include "textflag.h"

// Each function takes the *TLS at 0(FP), as the Y functions pass it. See
// abi0test_linux_amd64.s.

TEXT exit42<>(SB),NOSPLIT,$0-8
	MOVD $42, R0
#ifdef GOOS_darwin
	MOVD $1, R16 // SYS_exit
	SVC $0x80
#else
	MOVD $94, R8 // SYS_exit_group
	SVC
#endif
	RET

TEXT storeI<>(SB),NOSPLIT,$0-12
	MOVW sig+8(FP), R0
	MOVD R0, ·Got(SB)
	RET

TEXT storeIPP<>(SB),NOSPLIT,$0-32
	MOVW sig+8(FP), R0
	MOVD R0, ·Got(SB)
	MOVD info+16(FP), R0
	MOVD R0, ·N(SB)
	RET

TEXT storeP<>(SB),NOSPLIT,$0-16
	MOVD arg+8(FP), R0
	MOVD R0, ·Got(SB)
	RET

TEXT entry<>(SB),NOSPLIT,$0-24
	MOVD arg+8(FP), R0
	ADD $1, R0
	MOVD R0, ret+16(FP)
	RET

TEXT write<>(SB),NOSPLIT,$0-40
	MOVD n+24(FP), R0
	MOVD ·N(SB), R1
	ADD R0, R1
	MOVD R1, ·N(SB)
	MOVD R0, ret+32(FP)
	RET

TEXT seek<>(SB),NOSPLIT,$0-36
	MOVW $-1, R0
	MOVW R0, ret+32(FP)
	RET

TEXT writeI<>(SB),NOSPLIT,$0-36
	MOVW n+24(FP), R0
	MOVD ·N(SB), R1
	ADD R0, R1
	MOVD R1, ·N(SB)
	MOVW R0, ret+32(FP)
	RET

TEXT seek64<>(SB),NOSPLIT,$0-40
	MOVD cookie+8(FP), R0
	MOVD R0, ·Got(SB)
	MOVD off+16(FP), R0
	MOVW whence+24(FP), R1
	ADD R1, R0
	MOVD R0, ret+32(FP)
	RET

TEXT close<>(SB),NOSPLIT,$0-20
	MOVD cookie+8(FP), R0
	MOVD R0, ·Got(SB)
	MOVW ZR, ret+16(FP)
	RET

TEXT ·exit42Addr(SB),NOSPLIT,$0-8
	MOVD $exit42<>(SB), R0
	MOVD R0, ret+0(FP)
	RET

TEXT ·storeIAddr(SB),NOSPLIT,$0-8
	MOVD $storeI<>(SB), R0
	MOVD R0, ret+0(FP)
	RET

TEXT ·storeIPPAddr(SB),NOSPLIT,$0-8
	MOVD $storeIPP<>(SB), R0
	MOVD R0, ret+0(FP)
	RET

TEXT ·storePAddr(SB),NOSPLIT,$0-8
	MOVD $storeP<>(SB), R0
	MOVD R0, ret+0(FP)
	RET

TEXT ·entryAddr(SB),NOSPLIT,$0-8
	MOVD $entry<>(SB), R0
	MOVD R0, ret+0(FP)
	RET

TEXT ·writeAddr(SB),NOSPLIT,$0-8
	MOVD $write<>(SB), R0
	MOVD R0, ret+0(FP)
	RET

TEXT ·seekAddr(SB),NOSPLIT,$0-8
	MOVD $seek<>(SB), R0
	MOVD R0, ret+0(FP)
	RET

TEXT ·writeIAddr(SB),NOSPLIT,$0-8
	MOVD $writeI<>(SB), R0
	MOVD R0, ret+0(FP)
	RET

TEXT ·seek64Addr(SB),NOSPLIT,$0-8
	MOVD $seek64<>(SB), R0
	MOVD R0, ret+0(FP)
	RET

TEXT ·closeAddr(SB),NOSPLIT,$0-8
	MOVD $close<>(SB), R0
	MOVD R0, ret+0(FP)
	RET

// func CallXalloca(tls, n uintptr) uintptr
TEXT ·CallXalloca(SB),$24-24
	GO_ARGS
	NO_LOCAL_POINTERS
	MOVD tls+0(FP), R0
	MOVD R0, 8(RSP)
	MOVD n+8(FP), R0
	MOVD R0, 16(RSP)
	CALL modernc·org∕libc·Xalloca(SB)
	MOVD 24(RSP), R0
	MOVD R0, ret+16(FP)
	RET

TEXT cmp<>(SB),NOSPLIT,$0-28
	MOVD a+8(FP), R0
	MOVD (R0), R0
	MOVD b+16(FP), R1
	MOVD (R1), R1
	MOVW $0, R2
	CMP R1, R0
	BEQ done
	MOVW $1, R2
	BGT done
	MOVW $-1, R2
done:
	MOVW R2, ret+24(FP)
	RET

TEXT ·cmpAddr(SB),NOSPLIT,$0-8
	MOVD $cmp<>(SB), R0
	MOVD R0, ret+0(FP)
	RET

// func CallYstrlen(tls, s uintptr) uint64
TEXT ·CallYstrlen(SB),$24-24
	GO_ARGS
	NO_LOCAL_POINTERS
	MOVD tls+0(FP), R0
	MOVD R0, 8(RSP)
	MOVD s+8(FP), R0
	MOVD R0, 16(RSP)
	CALL modernc·org∕libc·Ystrlen(SB)
	MOVD 24(RSP), R0
	MOVD R0, ret+16(FP)
	RET

// func CallYqsort(tls, base, nel, width, cmp uintptr)
TEXT ·CallYqsort(SB),$40-40
	GO_ARGS
	NO_LOCAL_POINTERS
	MOVD tls+0(FP), R0
	MOVD R0, 8(RSP)
	MOVD base+8(FP), R0
	MOVD R0, 16(RSP)
	MOVD nel+16(FP), R0
	MOVD R0, 24(RSP)
	MOVD width+24(FP), R0
	MOVD R0, 32(RSP)
	MOVD cmp+32(FP), R0
	MOVD R0, 40(RSP)
	CALL modernc·org∕libc·Yqsort(SB)
	RET
