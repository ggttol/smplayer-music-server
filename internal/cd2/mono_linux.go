package cd2

import "golang.org/x/sys/unix"

// monotonic matches Python's time.monotonic() on Linux (CLOCK_MONOTONIC).
func monotonic() float64 {
	var ts unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_MONOTONIC, &ts); err != nil {
		return 0
	}
	return float64(ts.Sec) + float64(ts.Nsec)/1e9
}
