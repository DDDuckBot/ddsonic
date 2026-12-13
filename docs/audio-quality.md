# Audio Quality

Set the output sample rate, speaker buffer size, resample quality, and bit depth in `~/.config/cliamp/config.toml`. The `OUT` status line below the EQ shows the active settings.

## Configuration

Add these settings to your config file as needed:

```toml
# Output sample rate in Hz (22050, 44100, 48000, 96000, 192000)
sample_rate = 44100

# Speaker buffer in milliseconds (50-5000)
buffer_ms = 250

# Resample quality (1-4, where 4 is best)
resample_quality = 4

# PCM bit depth for FFmpeg-decoded formats: 16 (default) or 32 (lossless)
bit_depth = 16
```

All settings are optional. The defaults are shown above.

## What they do

| Setting            | Effect                                                                 |
|--------------------|------------------------------------------------------------------------|
| `sample_rate`      | Output rate sent to the sound card. 48000 matches most modern DACs. |
| `buffer_ms`        | Lower values reduce latency. Higher values reduce glitches. Try 200 if audio pops, or 2000 for unstable radio streams. |
| `resample_quality` | Sinc interpolation quality when a file rate differs from the output rate. 4 gives the best quality; 1 is fastest. |
| `bit_depth`        | PCM precision for FFmpeg-decoded formats (m4a, aac, alac, opus, wma, webm, aiff). 32 uses float PCM and preserves up to 24-bit audio without truncation. Native formats (mp3, flac, wav, ogg) always decode at full precision. This setting does not affect them. |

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

**Lossless / high-resolution setup** (good DAC, high CPU capacity):

```toml
sample_rate = 96000
buffer_ms = 250
resample_quality = 4
bit_depth = 32
```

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
