# Audio Quality

Set the output sample rate, speaker buffer size, resample quality, and FFmpeg transport in `config.toml` in ddsonic's config directory, `~/.config/ddsonic` unless [another applies](configuration.md#config-directory).

## Configuration

Add these settings to your config file as needed:

```toml
# Output sample rate in Hz: 0 detects it, or 22050, 44100, 48000, 96000, 192000
sample_rate = 0

# Speaker buffer in milliseconds (50-5000)
buffer_ms = 250

# Resample quality (1-4, where 4 is best)
resample_quality = 4

# How FFmpeg hands decoded audio to the player: 32 (float) or 16 (integer)
bit_depth = 32
```

All settings are optional. The defaults are shown above.

## What they do

| Setting            | Effect                                                                 |
|--------------------|------------------------------------------------------------------------|
| `sample_rate`      | The rate the player's output runs at. `0` uses the default output device's rate where it can be read (macOS), else 44100. The operating system or the device may convert it again. |
| `buffer_ms`        | Lower values reduce latency. Higher values reduce glitches. Try 200 if audio pops, or 2000 for unstable radio streams. |
| `resample_quality` | How closely the player converts natively decoded audio (MP3, FLAC, WAV, Ogg Vorbis, Spotify) whose rate differs from `sample_rate`: Lagrange polynomial interpolation through 2 × `resample_quality` neighbouring samples. 4 gives the best quality; 1 is fastest. FFmpeg converts the audio it decodes to `sample_rate` itself, so this does not apply to it. |
| `bit_depth`        | How FFmpeg hands decoded audio to the player. `32`, the default when `bit_depth` is not set, is 32-bit float PCM: it keeps detail below 16-bit resolution and levels above full scale for the player's own volume and EQ. `16` is 16-bit integer PCM, which rounds to 16-bit resolution and clips at full scale, at half the data rate. FFmpeg decodes m4a, aac, alac, opus, wma, webm and aiff files, files the native decoders cannot open, and the streams that need it. Natively decoded formats (MP3, FLAC, WAV, Ogg Vorbis) are not affected. This is a transport precision, not the source's bit depth or the device's. |

After its volume and EQ, the player hands its output to its audio library, Oto, as 32-bit float samples limited to full scale, whichever `bit_depth` is set. The operating system and the device settle the format the device plays, and may convert the samples again. No setting makes playback bit-perfect: volume, EQ and sample rate conversion change the samples.

## Multichannel sources

ddsonic plays in stereo. When the built-in decoder plays a FLAC or WAV file with more than two channels, it mixes the file down to stereo if its layout is one of these:

| Layout | Channels | Front left and right | Centre | Surrounds |
|--------|----------|----------------------|--------|-----------|
| 3.0 | L R C | 0.586 (−4.6 dB) | 0.414 to both sides | none |
| 5.1 | L R C LFE, back or side L R | 0.414 (−7.7 dB) | 0.293 to both sides | 0.293, each to its own side |
| 7.1 | L R C LFE, back L R, side L R | 0.320 (−9.9 dB) | 0.227 to both sides | 0.227, each to its own side |

The centre and surrounds are mixed at −3 dB relative to the front channels, after ITU-R BS.775. The LFE channel is left out, as BS.775's downmix leaves it out. The whole mix is then scaled so that the coefficients for each output add up to 1. As a result, a full-scale source can never exceed full scale, and front-only material plays quieter than it would from a stereo file.

The layout comes from the file itself, never from its channel count alone:

- **FLAC**: the channel order the FLAC format defines for the channel count, or the `WAVEFORMATEXTENSIBLE_CHANNEL_MASK` comment when the file has one.
- **WAV**: the channel mask of a `WAVE_FORMAT_EXTENSIBLE` header. Integer PCM of 8, 16 or 24 bits is mixed by ddsonic. Other encodings of these layouts, such as float, go to FFmpeg when it is installed, as other WAV files the built-in decoder doesn't read do.

Any other multichannel layout the file states reliably goes to FFmpeg when it is installed, like other files the built-in decoder doesn't read. This includes FLAC files of 4, 5 or 7 channels, other channel masks, and Ogg Vorbis above stereo, both files and stations. Without FFmpeg, these fail with an unsupported channel layout error. A file whose layout isn't reliably stated is refused with that error and never passed to FFmpeg, which would have to guess. This covers a WAV file without a usable channel mask, and a FLAC channel-mask comment that is unreadable or names a different number of channels. A radio station whose Ogg stream changes to more than two channels partway through stops with the error. FFmpeg mixes down what it decodes: m4a, opus, aiff and the other FFmpeg formats, and finite HTTP files when FFmpeg is installed.

## Quick recipes

**A device that runs at 96 kHz**:

```toml
sample_rate = 96000
resample_quality = 4
```

A higher rate saves the operating system a conversion when the device runs at that rate. It adds no detail to a source recorded at a lower rate.

**Low-latency / low-capacity hardware**:

```toml
sample_rate = 44100
buffer_ms = 200
resample_quality = 1
```

**Unstable radio connection**:

```toml
buffer_ms = 2000
```

This can add up to two seconds of playback latency. It gives the audio device more time to handle short network interruptions.

Live HTTP radio also uses an automatic decoded-audio jitter buffer. If the
network has no data, cliamp outputs silence without blocking the UI. It waits
for a short refill before it resumes. This avoids rapid sound breaks. A source
that stays slower than its audio bitrate can still have silent gaps. cliamp
cannot reconstruct missing audio.

Changes take effect when you next start cliamp.
