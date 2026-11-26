package main

import (
	"bufio"
	"bytes"
	"os"
	"strconv"
	"strings"
)

// The Go heap's soft limit next to Enigma2, which needs most of the RAM:
// a fifth of it, at least 64 MB and at most 256 MB; 96 MB (what a DM520
// was tuned to) when the RAM size cannot be read. GOMEMLIMIT overrides it.
const (
	memoryShare         = 5 // 1/5 = 20 %
	minMemoryLimit      = 64 << 20
	maxMemoryLimit      = 256 << 20
	fallbackMemoryLimit = 96 << 20
)

// receiverMemoryLimit reads the receiver's RAM size from /proc/meminfo.
func receiverMemoryLimit() int64 {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return fallbackMemoryLimit
	}
	return memoryLimit(memTotal(data))
}

func memoryLimit(total int64) int64 {
	if total <= 0 {
		return fallbackMemoryLimit
	}
	return min(max(total/memoryShare, minMemoryLimit), maxMemoryLimit)
}

// memTotal is MemTotal of /proc/meminfo in bytes ("MemTotal: 1004560 kB"),
// 0 when missing.
func memTotal(meminfo []byte) int64 {
	sc := bufio.NewScanner(bytes.NewReader(meminfo))
	for sc.Scan() {
		name, value, ok := strings.Cut(sc.Text(), ":")
		if !ok || name != "MemTotal" {
			continue
		}
		fields := strings.Fields(value)
		if len(fields) == 0 {
			return 0
		}
		n, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil || n <= 0 {
			return 0
		}
		if len(fields) > 1 && strings.EqualFold(fields[1], "kB") {
			n <<= 10
		}
		return n
	}
	return 0
}
