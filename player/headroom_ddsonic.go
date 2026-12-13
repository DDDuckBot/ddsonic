package player

// ddsonic (#330, Golden Ears II): the common headroom. Every route plays
// 2 dB below its decoded level, applied once, in the shared volume stage
// (volume.go): native files resampled or not, custom and generated sources,
// FFmpeg's output and each chained Ogg link alike. The level therefore no
// longer depends on whether a source's rate matches the output's, and a
// mixed-rate album keeps its movements' relative levels.
//
// The reserve absorbs what the float chain can add above a full-scale
// source before the output's clamp (speaker.go): beep's Lagrange resampler
// rings up to +1.6 dB on a full-scale square or step at quality 4 in steady
// state, and a ReplayGain boost is already held to its peak. It does not
// cover an equalizer boost or a volume above 0 dB, nor the few frames at a
// resampled stream's very start and end, where beep's interpolation window
// is cut short (docs/ddsonic/playback.md).
//
// It sits after the tap, so the visualizer reads the chain's own level, and
// it scales with the volume in one gain, so mute is still exact silence.

// outputReserve is the shared bus's fixed linear gain: 10^(-2/20).
const outputReserve = 0.7943282347242815
