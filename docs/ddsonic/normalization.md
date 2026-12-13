# Volume Normalization

Volume Normalization plays local files at the loudness their own ReplayGain tags give. It is off by default. **Library → Settings → Playback → Volume Normalization** steps through **Off**, **Track** and **Album** and saves the choice as the root `volume_normalization` key in `config.toml` (`"off"`, `"track"` or `"album"`), changing only that line. ([#261](https://github.com/DaphnisDuck/ddsonic/issues/261))

- **Off** plays every file exactly as decoded.
- **Track** applies each file's `REPLAYGAIN_TRACK_GAIN`, so tracks from different albums play at a similar loudness.
- **Album** applies each file's `REPLAYGAIN_ALBUM_GAIN`. Every track of an album gets the same gain, so the album keeps its own dynamics: a quiet slow movement stays quiet beside a loud finale, as recorded. A file with no album gain plays at its own level. Album mode never uses the track gain in its place.

A change applies from the next track that starts. The track playing keeps its level, so the volume never jumps mid-track; seeking keeps it too.

## What it reads, and what it never does

ddsonic reads the four ReplayGain tags a tagger has already written (foobar2000, beets, rsgain, loudgain, Mp3tag, MusicBrainz Picard plugins and others):

| Format | Where |
|---|---|
| MP3 (and other ID3v2-tagged files) | `TXXX` frames named `REPLAYGAIN_TRACK_GAIN`, `REPLAYGAIN_TRACK_PEAK`, `REPLAYGAIN_ALBUM_GAIN`, `REPLAYGAIN_ALBUM_PEAK` |
| FLAC, Ogg Vorbis | Vorbis comments of the same names |
| M4A / MP4 | iTunes freeform atoms (`----:com.apple.iTunes:replaygain_…`) |

Names are matched in any case. A gain is read as written, such as `-6.50 dB`, and must be within ±51 dB. A peak is a linear sample peak, such as `0.988525`, and must be positive. A value that does not parse, is out of range or appears twice with different values is ignored, as if it were missing.

ddsonic never scans or measures audio, never guesses a gain and never writes a tag or a file. There is no adjustable target level or preamp, and no compression: the gain is a single constant factor for the whole track.

## Clipping protection

A gain that raises the level raises it by +24 dB at most, and is held to the peak's headroom where that is lower. Both reduce the risk of clipping; neither is a guarantee, since ddsonic trusts the peak tag without measuring the audio. Track mode uses the track peak and Album mode uses the album peak. Because every track of an album shares the album peak, the protection scales the whole album by the same factor, and the tracks' relative levels are kept. Without the matching peak tag, or with one that is not a positive number, a gain only lowers the level and never raises it. A gain that lowers the level always applies, down to −51 dB.

The +24 dB ceiling limits the damage a wrong peak tag can do. ddsonic cannot check a peak without measuring the audio, and a tiny peak would otherwise let a large gain raise a track by up to 51 dB. It does not catch every wrong tag: a peak tag lower than the audio's real peak can still let a boost of up to +24 dB take a track past full scale, where it is clipped. +24 dB still brings very quiet recordings up: a recording tagged for +30 dB plays 6 dB quieter than its tag asks. In Album mode every track of an album gets the same ceiling, so the tracks keep their relative levels.

The equalizer and the volume control come after normalization, as before. A volume above 0 dB or an equalizer boost can still clip, normalized or not. Every source, normalized or not, plays 2 dB below its level at the volume stage, the same for every sample rate, so normalized tracks keep their levels relative to each other ([playback.md](playback.md#output-headroom)).

## Volume, mute, sleep fade and output device

The normalization gain is its own stage, applied to the track before the equalizer. It is not the volume. The volume shown and set by `+` `-`, the media keys and `ddsonic volume` is unchanged by it, and so are mute, the sleep timer's fade and the output device. None of those changes the normalization gain.

## What is not normalized

- **Spotify** uses its own loudness normalisation, through go-librespot, as before: each track brought to −14 LUFS with true-peak protection, always on, and not changed by this setting. ddsonic reads no tags for Spotify tracks, so they are never normalized twice. ReplayGain 2.0 tags aim at −18 LUFS, so in a mixed queue a normalized local file plays about 4 dB quieter than a Spotify track. There is no preamp to close the gap.
- **Radio** is a live stream with no ReplayGain, and real-time loudness normalization is out of scope. Stations play at the level they broadcast.
- **Sounds.** The generated noise colors are already produced at a fixed loudness (−23 LUFS). The ambient recordings are fixed published files with no ReplayGain tags. Normalizing them would need each one measured, which ddsonic does not do.
- **Ogg Opus files.** Opus keeps its loudness in the header's output gain and `R128_TRACK_GAIN` / `R128_ALBUM_GAIN`, which use a different reference. ddsonic does not read them, nor any ReplayGain tag in an Opus file, so Opus files play at their own level.
- Other loudness formats ddsonic does not read: ID3v2 `RVA2` frames, iTunes Sound Check (`iTunNORM`), and AIFF and WAV files' tags. Files over SSH are not normalized either.
