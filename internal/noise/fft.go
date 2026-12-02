package noise

import (
	"math"
	"math/bits"
)

// inverseFFT is an in-place radix-2 inverse DFT of a fixed power-of-two
// size, without the 1/n scale (the generator folds scale into its bin
// amplitudes). Its tables are built once; transforming never allocates.
type inverseFFT struct {
	n   int
	rev []uint32     // bit-reversed index of each position
	tw  []complex128 // exp(+2πik/n) for k < n/2
}

func newInverseFFT(n int) *inverseFFT {
	f := &inverseFFT{n: n, rev: make([]uint32, n), tw: make([]complex128, n/2)}
	shift := bits.UintSize - bits.Len(uint(n-1))
	for i := range f.rev {
		f.rev[i] = uint32(bits.Reverse(uint(i)) >> shift)
	}
	for k := range f.tw {
		s, c := math.Sincos(2 * math.Pi * float64(k) / float64(n))
		f.tw[k] = complex(c, s)
	}
	return f
}

func (f *inverseFFT) transform(x []complex128) {
	for i, r := range f.rev {
		if j := int(r); i < j {
			x[i], x[j] = x[j], x[i]
		}
	}
	for size := 2; size <= f.n; size <<= 1 {
		half, step := size/2, f.n/size
		for start := 0; start < f.n; start += size {
			for k := 0; k < half; k++ {
				t := f.tw[k*step] * x[start+k+half]
				x[start+k+half] = x[start+k] - t
				x[start+k] += t
			}
		}
	}
}
