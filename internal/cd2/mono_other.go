//go:build !linux

package cd2

import "time"

var start = time.Now()

// monotonic is only used for the shared clock file, which exists on Linux
// production hosts; elsewhere a process-local monotonic value suffices.
func monotonic() float64 { return time.Since(start).Seconds() + 1e6 }
