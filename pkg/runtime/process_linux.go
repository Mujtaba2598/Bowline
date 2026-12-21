package runtime

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// procStat holds the fields Bowline needs from /proc/<pid>/stat.
type procStat struct {
	cpuTicks   uint64
	startTicks uint64
	zombie     bool
}

func readProcStat(pid int) (procStat, bool) {
	var ps procStat
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return ps, false
	}
	s := string(b)
	lp := strings.LastIndex(s, "(")
	rp := strings.LastIndex(s, ")")
	if lp < 0 || rp < 0 || rp <= lp {
		return ps, false
	}
	fields := strings.Fields(s[rp+1:])
	// After ")": index 0 = state (stat field 3). utime = field 14 (index 11),
	// stime = field 15 (index 12), starttime = field 22 (index 19).
	if len(fields) < 20 {
		return ps, false
	}
	ps.zombie = fields[0] == "Z"
	ut, err1 := strconv.ParseUint(fields[11], 10, 64)
	st, err2 := strconv.ParseUint(fields[12], 10, 64)
	start, err3 := strconv.ParseUint(fields[19], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return ps, false
	}
	ps.cpuTicks = ut + st
	ps.startTicks = start
	return ps, true
}

// processAlive reports whether pid is alive and is the same process that was
// started (identified by its /proc start time). This guards against PID reuse.
func processAlive(pid int, startTicks uint64) bool {
	if pid <= 0 {
		return false
	}
	ps, ok := readProcStat(pid)
	if !ok || ps.zombie {
		return false
	}
	if startTicks != 0 && ps.startTicks != startTicks {
		return false
	}
	return true
}

func readRSSBytes(pid int) int64 {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/statm")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(b))
	if len(fields) < 2 {
		return 0
	}
	pages, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return 0
	}
	return pages * int64(os.Getpagesize())
}

// clockTicksPerSecond is the Linux USER_HZ value used in /proc/<pid>/stat.
const clockTicksPerSecond = 100

// cpuUsage computes CPU millicores from the difference between two CPU-tick
// samples.
func cpuUsage(prevTicks uint64, prevAt time.Time, ticks uint64, now time.Time) int64 {
	if prevAt.IsZero() || ticks < prevTicks {
		return 0
	}
	elapsed := now.Sub(prevAt).Seconds()
	if elapsed <= 0 {
		return 0
	}
	cpuSeconds := float64(ticks-prevTicks) / clockTicksPerSecond
	milli := int64(cpuSeconds / elapsed * 1000)
	if milli < 0 {
		return 0
	}
	return milli
}
