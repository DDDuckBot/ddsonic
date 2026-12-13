# Playback: known limitations

## macOS: a moment of old audio after a change made while paused

On macOS, three things done while playback is paused can begin with a moment of the old audio before the new track or position:

- starting another track (from the library or the queue);
- stopping, then playing a track;
- seeking, then resuming.

What has been heard: in testing on one Apple Silicon Mac, all three began with audible old audio, with local files (native and ffmpeg-decoded), a public YouTube URL, and a track change while paused on Spotify and YouTube Music. A plain pause and resume (radio included), a skip or a track change while playing, and a stop then play while playing were clean. On Linux, the same checks were clean.

What is inferred from the source and Apple's documentation, and not measured: macOS keeps the audio it has already queued for the output (about half of `buffer_ms`) while playback is paused, and ddsonic cannot clear it. So the old audio should last up to about half of `buffer_ms` (about 0.1 s at the default 250 ms), followed by a short silence of about the same length, then the new track or position. ([#83](https://github.com/DaphnisDuck/ddsonic/issues/83))

A lower `buffer_ms` in `config.toml` (or `--buffer-ms` for one run) should shorten it, at the risk of pops and dropouts on a busy machine; a higher one lengthens it. For example:

```toml
buffer_ms = 150
```

To avoid it without changing the buffer, resume first and then start the other track: a track change while playing was clean.

## Volume changes

A volume change and an unmute reach their new level over 5 ms of audio, counted in samples at the output rate, instead of in one step between two samples, which can click. A change made while the level is still moving starts from where it is. Mute is immediate: the next audio ddsonic processes is silent. The volume ddsonic shows, sends over MPRIS and IPC, and reports to `ddsonic status` is the new level at once. Audio the output device already holds (up to about half of `buffer_ms`) plays at the level it was processed at, as before. The sleep timer's fade is separate and applies on top of the volume. ([#330](https://github.com/DaphnisDuck/ddsonic/issues/330))

An equalizer band set to 0 dB goes on filtering at exactly 0 dB until its output matches the audio passing it, at most about 130 ms (the 70 Hz band at 192 kHz), and is then switched out of the path. Switching it out at once stepped the sound between two samples. A change between two other levels keeps the band's state and takes effect from the next audio processed, which in tests never stepped the sound more than the music itself did.

## Output headroom

ddsonic plays every source 2 dB below its decoded level: local files, Spotify, radio, generated noise and ambient sounds, whether the native decoders or FFmpeg decode them, and whether or not their rate is converted to `sample_rate`. The 2 dB is applied once, at the volume stage that every source shares, so tracks at different sample rates play at the same relative levels: an album mastered partly at 44.1 kHz and partly at 48 kHz keeps the levels it was recorded at. The volume shown is unchanged by it, and mute is still complete silence. ([#330](https://github.com/DaphnisDuck/ddsonic/issues/330))

Before, only a natively decoded source whose rate differed from `sample_rate` was lowered by 2 dB. A source already at that rate and FFmpeg-decoded audio played at their full level. They now play 2 dB quieter than before, and the rest are unchanged. Loudness figures quoted for a source, such as Spotify's −14 LUFS and the generated noise's −23 LUFS, are the source's own. ddsonic plays each 2 dB below that.

The headroom is room for the player's rate conversion, which can overshoot full scale when it converts a source that reaches full scale. It reduces the risk of clipping but does not guarantee clipping-free output under every DSP configuration. Output past full scale is limited to full scale (clipped).

In tests with synthetic full-scale square waves converted from 22.05 kHz to 44.1 kHz, the steady overshoot of a 50 Hz or 1 kHz square stayed within 1.6 dB at every `resample_quality`, so 2 dB kept it below full scale. A 5 kHz square overshot by 2.85 dB at `resample_quality = 4`, the default, and by 2.57 dB at 3, so it still reached past full scale after the headroom and was clipped. These are application-side measurements of the samples ddsonic hands to the output, not of any device. Its limits:

- An equalizer boost, or a volume above 0 dB, can still take the output past full scale.
- The first and last few milliseconds of a source whose rate is converted can overshoot further, as the converter has fewer samples to work from there. In tests, a full-scale signal reached up to about 3 dB over at the start, and a synthetic full-scale tone near 20 kHz that stops abruptly reached more than 20 dB over in its last frames. Music rarely starts or ends at full scale.
- FFmpeg converts the rate of the audio it decodes itself. With `bit_depth = 16`, any overshoot from its conversion is clipped before the player's headroom applies.
