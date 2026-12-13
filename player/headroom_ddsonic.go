package player

// ddsonic (#330, Golden Ears II): the common headroom. Every route plays
// 2 dB below its decoded level, applied once, in the shared volume stage
// (volume.go): native files resampled or not, custom and generated sources,
// FFmpeg's output and each chained Ogg link alike. The level therefore no
// longer depends on whether a source's rate matches the output's, and a
// mixed-rate album keeps its movements' relative levels.
//
// The reserve reduces the risk that what the float chain adds above a
// full-scale source reaches the output's clamp (speaker.go); it does not
// guarantee clipping-free output. beep's Lagrange resampler rings up to
// +1.6 dB in steady state on some synthetic full-scale squares (50 Hz and
// 1 kHz, 22.05 to 44.1 kHz, quality 4), which the reserve keeps below full
// scale, but others overshoot more and are still clamped: a 5 kHz square
// there reaches +2.85 dB. It does not cover an equalizer boost or a volume
// above 0 dB, nor the few frames at a resampled stream's very start and end,
// where beep's interpolation window is cut short. A ReplayGain boost is held
// to its peak tag, which can be wrong (docs/ddsonic/playback.md).
//
// It sits after the tap, so the visualizer reads the chain's own level, and
// it scales with the volume in one gain, so mute is still exact silence.

// outputReserve is the shared bus's fixed linear gain: 10^(-2/20).
const outputReserve = 0.7943282347242815
