package player

import (
	"math"
	"testing"
)

func TestStatfsSpaceConvertsBlocks(t *testing.T) {
	tests := []struct {
		name        string
		blockSize   uint64
		availBlocks int64
		blocks      uint64
		avail, size uint64
		ok          bool
	}{
		{"ordinary filesystem", 4096, 1000, 4000, 4_096_000, 16_384_000, true},
		// FreeBSD reports a negative count once root-reserved blocks are in
		// use: no space left, not a wrapped near-infinite figure.
		{"root reserve in use", 4096, -25, 4000, 0, 16_384_000, true},
		{"block size unknown", 0, 1000, 4000, 0, 0, false},
		{"beyond 64 bits", 1 << 20, math.MaxInt64, math.MaxUint64, math.MaxUint64, math.MaxUint64, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			avail, size, ok := statfsSpace(tt.blockSize, tt.availBlocks, tt.blocks)
			if avail != tt.avail || size != tt.size || ok != tt.ok {
				t.Fatalf("statfsSpace = (%d, %d, %v), want (%d, %d, %v)", avail, size, ok, tt.avail, tt.size, tt.ok)
			}
		})
	}
}

func TestNegativeFreeSpaceStopsSpooling(t *testing.T) {
	prev := navTempSpace
	t.Cleanup(func() { navTempSpace = prev })
	navTempSpace = func(string) (uint64, uint64, bool) { return statfsSpace(4096, -25, 4000) }
	if usable, _, ok := navSpoolUsable("tmp"); !ok || usable != 0 {
		t.Fatalf("navSpoolUsable = (%d, %v), want nothing usable", usable, ok)
	}
}

// The reserve is the lesser of 256 MiB and a tenth of the filesystem (owner
// decision for #330 F14). A tenth equals 256 MiB at exactly 2.5 GiB.
func TestNavSpoolReserveIsLesserOf256MiBAndATenth(t *testing.T) {
	tests := []struct {
		name    string
		size    uint64
		reserve uint64
	}{
		{"empty", 0, 0},
		{"1 MiB volume", 1 << 20, 104_857},
		{"64 MiB tmpfs", 64 << 20, 6_710_886},
		{"just below the crossover", 2_684_354_559, 268_435_455},
		{"crossover, 2.5 GiB", 2_684_354_560, 268_435_456},
		{"just above the crossover", 2_684_354_570, 268_435_456},
		{"4 GiB tmpfs", 4 << 30, 268_435_456},
		{"1 TiB disk", 1 << 40, 268_435_456},
		{"largest size", math.MaxUint64, 268_435_456},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := navSpoolReserve(tt.size); got != tt.reserve {
				t.Fatalf("navSpoolReserve(%d) = %d, want %d", tt.size, got, tt.reserve)
			}
		})
	}
}
