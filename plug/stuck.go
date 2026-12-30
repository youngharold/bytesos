package main

import (
	"time"

	"bytesos/cable"
)

// longest is how long a driver may take. Old cards for many disks need half a minute. When one hangs, the
// kernel often lets no other one finish either. Those are not to blame, so nobody waits long for them
const longest, shorter = time.Minute, 10 * time.Second

// stuck is a driver that has not come back
type stuck struct {
	name  string
	began time.Time
}

// without leaves out the first driver that hangs. The others may only have waited for it
func without(w cable.Way, all []stuck, now time.Time) cable.Way {
	if len(all) > 0 && now.Sub(all[0].began) >= longest {
		w = w.Less(all[0].name)
	}
	return w
}
