package agent

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
)

func goos() string   { return runtime.GOOS }
func goarch() string { return runtime.GOARCH }
func numCPU() int    { return runtime.NumCPU() }

type cpuSample struct {
	total uint64
	idle  uint64
	at    time.Time
}

// sampleCPU computes host CPU usage percent since the previous sample using
// /proc/stat. It returns ok=false on non-Linux systems or the first call.
func sampleCPU(prev *cpuSample) (float64, bool) {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, false
	}
	line := strings.SplitN(string(b), "\n", 2)[0]
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0, false
	}
	var total, idle uint64
	for i, f := range fields[1:] {
		v, err := strconv.ParseUint(f, 10, 64)
		if err != nil {
			return 0, false
		}
		// Fields: user nice system idle iowait irq softirq steal ...
		total += v
		if i == 3 || i == 4 {
			idle += v
		}
	}
	now := time.Now()
	cur := cpuSample{total: total, idle: idle, at: now}
	prevSample := *prev
	*prev = cur
	if prevSample.total == 0 || total <= prevSample.total {
		return 0, false
	}
	dt := float64(total - prevSample.total)
	di := float64(idle - prevSample.idle)
	busy := (dt - di) / dt * 100
	if busy < 0 {
		busy = 0
	}
	if busy > 100 {
		busy = 100
	}
	return busy, true
}

func readMemInfo() (total int64, available int64, ok bool) {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0, false
	}
	for _, line := range strings.Split(string(b), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		v, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			total = v * 1024
		case "MemAvailable:":
			available = v * 1024
		}
	}
	if total == 0 {
		return 0, 0, false
	}
	if available == 0 {
		// Older kernels without MemAvailable: approximate with MemFree.
		for _, line := range strings.Split(string(b), "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 2 && fields[0] == "MemFree:" {
				if v, err := strconv.ParseInt(fields[1], 10, 64); err == nil {
					available = v * 1024
				}
				break
			}
		}
	}
	return total, available, true
}

func readTotalMemory() int64 {
	total, _, ok := readMemInfo()
	if !ok {
		return 0
	}
	return total
}

func readUsedMemory() (int64, bool) {
	total, avail, ok := readMemInfo()
	if !ok {
		return 0, false
	}
	used := total - avail
	if used < 0 {
		used = 0
	}
	return used, true
}
