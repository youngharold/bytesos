// SPDX-License-Identifier: GPL-2.0-only
// The registers of a program while it does not run. entry.S knows the places.
#pragma once
struct frame { u64 r[12], base, sp, pc, ax, cx, flags, word, reached; };
