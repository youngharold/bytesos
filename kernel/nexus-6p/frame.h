// SPDX-License-Identifier: GPL-2.0-only
// The registers of a program while it does not run. enter.S knows the places.
#pragma once
struct frame { u64 r[31], sp, pc, flags, reached; };
