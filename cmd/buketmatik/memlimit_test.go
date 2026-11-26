package main

import "testing"

func TestMemTotal(t *testing.T) {
	for _, tt := range []struct {
		meminfo string
		want    int64
	}{
		{"MemTotal:         374392 kB\nMemFree:           61200 kB\n", 374392 << 10},
		{"MemFree: 1 kB\nMemTotal: 2048 kB\n", 2048 << 10},
		{"MemTotal: 1048576\n", 1048576}, // no unit: bytes
		{"MemFree: 61200 kB\n", 0},
		{"MemTotal: lots kB\n", 0},
		{"MemTotal:\n", 0},
		{"", 0},
	} {
		if got := memTotal([]byte(tt.meminfo)); got != tt.want {
			t.Errorf("memTotal(%q) = %d, want %d", tt.meminfo, got, tt.want)
		}
	}
}

func TestMemoryLimit(t *testing.T) {
	const mb = 1 << 20
	for _, tt := range []struct {
		total, want int64
	}{
		{0, 96 * mb},          // unreadable
		{256 * mb, 64 * mb},   // small receiver: the floor
		{512 * mb, 102 * mb},  // a fifth
		{1024 * mb, 204 * mb}, // 1 GB
		{4096 * mb, 256 * mb}, // the ceiling
	} {
		if got := memoryLimit(tt.total); got/mb != tt.want/mb {
			t.Errorf("memoryLimit(%d MB) = %d MB, want %d MB", tt.total/mb, got/mb, tt.want/mb)
		}
	}
}
