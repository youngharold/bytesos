// SPDX-License-Identifier: GPL-2.0-only

// Package near has a switch for the tests: the pretended TVs live on this machine itself, and in a real
// house no TV does. Nobody outside of ../.. can touch it.
package near

import "sync/atomic"

// Here says that this machine counts as the house as well
var Here atomic.Bool
