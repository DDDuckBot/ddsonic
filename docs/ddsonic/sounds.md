# Sounds

**Sounds** is a listening source on the Music root, beside Radio. It plays the way a track does: the same keys, volume, EQ, visualizer and sleep timer, and one thing plays at a time.

```
Music
└── Sounds
    ├── Generated Noise   White noise · Pink noise · Brown noise · Gray noise
    └── Ambient Sounds    (none yet)
```

## Generated Noise

| Color | |
|---|---|
| White | Bright, steady broadband noise, commonly used to mask background sounds. |
| Pink | Softer, balanced noise, popular for relaxation and sleep. |
| Brown | Deep, low-frequency rumble, popular for relaxation and focus. |
| Gray | Noise shaped around human hearing sensitivity for a perceptually balanced sound. |

Enter on a color plays it and puts the four colors in the queue, as an album's tracks are, so `n` and `p` change color. Noise plays until you stop or pause it, or the sleep timer ends it; it has no length, so the time line shows how long it has played, and seeking does nothing. Track info (`i` in the queue) shows the description above. Noise starts with a 50 ms fade-in. Pause and stop act at once, as they do for music. Resuming after a pause starts the noise again with the same fade, as a radio station reconnects. Noise is not resumed when ddsonic next starts. Like a radio station, it appears in Recently Played.

### How it sounds

Every color is generated live by ddsonic at the output's sample rate, in stereo, with the left and right channels independent. Nothing is downloaded or stored.

- **Spectrum.** Power per hertz is flat for white, falls by 3 dB per octave for pink (1/f) and by 6 dB per octave for brown (1/f²), and follows the hearing curve below for gray.
- **Band.** 20 Hz to 20 kHz for every color: a steep high-pass, 3 dB down at 20 Hz, removes inaudible rumble, and the top fades to nothing at 20 kHz (at 45% of the sample rate when that is lower). There is no DC offset.
- **Level.** Every color plays at the same loudness, −23 LUFS (ITU-R BS.1770, the EBU R 128 programme level), so switching colors does not jump in level. That is quieter than most music; set the level with the volume as usual. Measured over five minutes at 48 kHz, each channel's RMS is −29.1 dBFS for white, −26.7 for pink, −21.4 for brown and −29.1 for gray. The highest peaks in those five minutes were −7.2 dBFS (brown) to −14.3 dBFS (gray). Random noise has no fixed peak, but full scale is almost 12 standard deviations above brown's RMS, and further above the others', which does not happen in practice; the room left is headroom for the EQ.

### Gray noise and the hearing curve

Gray noise is shaped by the equal-loudness contour of ISO 226:2003 at 60 phon. The contour gives, for each frequency, the sound pressure level at which a tone sounds as loud as a 1 kHz tone at 60 dB. Gray noise puts that much more or less power at each frequency than at 1 kHz: more in the bass and around 8–10 kHz, where hearing is less sensitive, and slightly less around 3–4 kHz, where it is most sensitive.

| Hz | 63 | 125 | 250 | 500 | 1000 | 2000 | 4000 | 8000 | 12500 |
|---|---|---|---|---|---|---|---|---|---|
| dB, relative to 1 kHz | +20 (held) | +15.6 | +7.5 | +2.1 | 0 | 0.0 | −2.4 | +11.7 | +8.6 |

Limits of the model:

- **Listening level.** The contours depend on how loud you listen: quieter listening needs more bass for the same balance, louder needs less. ddsonic cannot know how loud your speakers or headphones play, so it uses one reference, 60 phon, a moderate listening level. At other levels gray noise is less exactly balanced.
- **Bass limit.** Below about 100 Hz the contour asks for a boost that grows to almost +50 dB at 20 Hz. The contours are measured with pure tones; that much low-frequency power would turn gray into a rumble and use up the headroom, so the boost is held at +20 dB.
- **Above 12.5 kHz** the standard has no values; the 12.5 kHz level holds up to the band's top.
- **People differ.** The contours are averages of young listeners with normal hearing.

ISO 226 was revised in 2023 with small changes to the values; ddsonic uses the widely published 2003 values.

### Resource use

Generating noise takes about 2.6 ms of CPU time for each second of 48 kHz audio (0.3% of one core, measured on an AMD Ryzen 9 5950X) and does not allocate while it plays. Each play holds about 1 MiB at 44.1 or 48 kHz and up to 4 MiB at 192 kHz, released when it stops.

### How it is made

One generator, `internal/noise`, makes every color. It draws each block of noise directly as a spectrum, an independent random value per frequency bin scaled to the color's target, turns it into sound with an inverse FFT, and joins blocks by overlapping them under a window whose power is constant. The spectrum is set bin by bin, so slopes, band limits and the absence of DC are exact rather than approximated by filters, and there is no state to drift. The player plays it through the same pipeline as every track, as a `ddsonic-noise:` path.

No existing Go library was a fit. `gopxl/beep`, which ddsonic already uses, generates tones and silence but no noise; the Go audio generators found (`go-audio/generator`, `padster/go-sound`) have no colored noise; and synthesizers such as `brettbuddin/shaden` offer only white noise inside a whole modular synth. The generator is small and has no dependencies beyond beep.

## Ambient Sounds

Ambient recordings (rain, waves, wind and the like) are not part of ddsonic yet; the list is empty and says so. A small, chosen collection may follow, downloaded on first use and played from a local copy after that.
