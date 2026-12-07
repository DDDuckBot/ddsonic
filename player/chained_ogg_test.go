package player

import (
	"errors"
	"io"
	"testing"
)

// scriptedRead is one scripted result from a sample reader.
type scriptedRead struct {
	samples []float32
	err     error
}

// scriptedSampleReader is a benign stub that returns scripted results
// following the ordinary Go reader contract. Once its script is used up,
// it returns io.EOF.
type scriptedSampleReader struct {
	script []scriptedRead
	calls  int
}

func (r *scriptedSampleReader) Read(p []float32) (int, error) {
	r.calls++
	if len(r.script) == 0 {
		return 0, io.EOF
	}
	step := r.script[0]
	r.script = r.script[1:]
	return copy(p, step.samples), step.err
}

// countingBody stands in for the HTTP body under the chained stream and
// records whether anything tried to read from it (e.g. to chain).
type countingBody struct{ reads int }

func (b *countingBody) Read([]byte) (int, error) { b.reads++; return 0, io.EOF }
func (b *countingBody) Close() error             { return nil }

func newStubbedChainedStreamer(r *scriptedSampleReader, channels int) (*chainedOggStreamer, *countingBody) {
	body := &countingBody{}
	left, right := vorbisChannelIndices(channels)
	raw := &rawVorbisStreamer{reader: r, tmp: make([]float32, channels), left: left, right: right}
	return &chainedOggStreamer{rc: body, raw: raw, stream: raw}, body
}

var errStubRead = errors.New("stub read failure")

func TestChainedOggReadErrorWithoutSamplesIsTerminal(t *testing.T) {
	r := &scriptedSampleReader{script: []scriptedRead{{err: errStubRead}}}
	cs, body := newStubbedChainedStreamer(r, 2)

	buf := make([][2]float64, 4)
	n, ok := cs.Stream(buf)
	if n != 0 || ok {
		t.Fatalf("Stream = (%d, %v), want (0, false)", n, ok)
	}
	if !errors.Is(cs.Err(), errStubRead) {
		t.Fatalf("Err() = %v, want %v", cs.Err(), errStubRead)
	}

	n, ok = cs.Stream(buf)
	if n != 0 || ok {
		t.Fatalf("second Stream = (%d, %v), want (0, false)", n, ok)
	}
	if body.reads != 0 {
		t.Fatalf("underlying body read %d times after terminal error; want 0", body.reads)
	}
	if r.calls != 1 {
		t.Fatalf("sample reader called %d times; want 1", r.calls)
	}
	if !errors.Is(cs.Err(), errStubRead) {
		t.Fatalf("Err() after second Stream = %v, want %v", cs.Err(), errStubRead)
	}
}

func TestChainedOggCompleteSamplesWithErrorAreKeptAndTerminal(t *testing.T) {
	r := &scriptedSampleReader{script: []scriptedRead{
		{samples: []float32{0.25, -0.25}},
		{samples: []float32{0.5, -0.5}, err: errStubRead},
	}}
	cs, body := newStubbedChainedStreamer(r, 2)

	buf := make([][2]float64, 4)
	n, ok := cs.Stream(buf)
	if n != 2 || !ok {
		t.Fatalf("Stream = (%d, %v), want (2, true)", n, ok)
	}
	want := [][2]float64{{0.25, -0.25}, {0.5, -0.5}}
	for i, w := range want {
		if buf[i] != w {
			t.Fatalf("sample %d = %v, want %v", i, buf[i], w)
		}
	}
	if !errors.Is(cs.Err(), errStubRead) {
		t.Fatalf("Err() = %v, want %v", cs.Err(), errStubRead)
	}

	n, ok = cs.Stream(buf)
	if n != 0 || ok {
		t.Fatalf("second Stream = (%d, %v), want (0, false)", n, ok)
	}
	if body.reads != 0 {
		t.Fatalf("underlying body read %d times after terminal error; want 0", body.reads)
	}
	if r.calls != 2 {
		t.Fatalf("sample reader called %d times; want 2", r.calls)
	}
}

func TestChainedOggPartialFrameWithErrorKeepsError(t *testing.T) {
	r := &scriptedSampleReader{script: []scriptedRead{{samples: []float32{0.1}, err: errStubRead}}}
	cs, body := newStubbedChainedStreamer(r, 2)

	n, ok := cs.Stream(make([][2]float64, 4))
	if n != 0 || ok {
		t.Fatalf("Stream = (%d, %v), want (0, false)", n, ok)
	}
	if !errors.Is(cs.Err(), errStubRead) {
		t.Fatalf("Err() = %v, want %v", cs.Err(), errStubRead)
	}
	if body.reads != 0 {
		t.Fatalf("underlying body read %d times after read error; want 0", body.reads)
	}
}

func TestChainedOggCleanEOFStillChains(t *testing.T) {
	r := &scriptedSampleReader{script: []scriptedRead{
		{samples: []float32{0.25, -0.25}},
		{samples: []float32{0.5, -0.5}, err: io.EOF},
	}}
	cs, body := newStubbedChainedStreamer(r, 2)

	buf := make([][2]float64, 4)
	n, ok := cs.Stream(buf)
	if n != 2 || !ok {
		t.Fatalf("Stream = (%d, %v), want (2, true)", n, ok)
	}
	if buf[1] != [2]float64{0.5, -0.5} {
		t.Fatalf("sample 1 = %v, want [0.5 -0.5]", buf[1])
	}
	if cs.raw.Err() != nil {
		t.Fatalf("clean EOF recorded as read error: %v", cs.raw.Err())
	}
	if body.reads == 0 {
		t.Fatal("clean EOF did not try to chain to the next logical bitstream")
	}
}
