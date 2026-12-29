// SPDX-License-Identifier: GPL-2.0-only

//go:build !linux

package door

// WaitForChance has nothing to wait for on a computer that has been running
func WaitForChance() {}
