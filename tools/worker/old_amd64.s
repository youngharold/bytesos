// SPDX-License-Identifier: GPL-2.0-only

#include "textflag.h"

TEXT ·oldWay(SB), NOSPLIT, $0-16
	MOVQ n+0(FP), AX
	BYTE $0xcd; BYTE $0x80
	MOVQ AX, ret+8(FP)
	RET
