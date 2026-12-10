# Sounds

**Sounds** is a listening source on the Music root, beside Radio. It plays the way a track does: the same keys, volume, EQ, visualizer and sleep timer, and one thing plays at a time.

```
Music
└── Sounds
    ├── Ambient Sounds    Fourteen recordings
    └── Generated Noise   White noise · Pink noise · Brown noise · Gray noise
```

Search (at Music) has a **Sounds** tab, after Radio, that finds a sound by its name or its description, and lists every recording offered whether or not it has been downloaded. Searching and browsing read only what ddsonic holds and download nothing. Enter on a result plays it with the rest of its list queued, as in the menu. See [search.md](search.md).

## On the command line

`ddsonic --sound NAME` starts with a sound selected and the rest of its list queued, as Enter on it does. It plays at once with `--auto-play` (or `auto_play` in config.toml), as files given on the command line do; otherwise press play. `NAME` is a sound's ID or its title, in any case: `pink`, `"Pink noise"`, `spaceship-1`, `"Summer Night"`. `ddsonic sound list` shows every sound with its ID, with or without a running player. `--sound` cannot be combined with files, URLs or `--playlist`.

`ddsonic sound NAME` plays a sound in the running player through the v2 `track.play` operation: the sound is added to the queue and plays now, and the command prints `Playing sound: pink (Pink noise)`. `ddsonic sound` prints the sound playing, such as `Sound: rain (Rain)`, or `Sound: none` when the current track is not a sound, and changes nothing. A name that is no sound's is refused before anything is sent.

## Generated Noise

| Color | |
|---|---|
| White | Bright, steady broadband noise, commonly used to mask background sounds. |
| Pink | Softer, balanced noise, popular for relaxation and sleep. |
| Brown | Deep, low-frequency rumble, popular for relaxation and focus. |
| Gray | Noise shaped around human hearing sensitivity for a perceptually balanced sound. |

Enter on a color plays it and puts the four colors in the queue, as an album's tracks are, so `n` and `p` change color. Noise plays until you stop or pause it, or the sleep timer ends it; it has no length, so the time line shows how long it has played, and seeking does nothing. Track Info (`i` in the queue) shows the description above. Noise starts with a 50 ms fade-in. Pause and stop act at once, as they do for music. Resuming after a pause starts the noise again with the same fade, as a radio station reconnects. Noise is not resumed when ddsonic next starts. Like a radio station, it appears in Recently Played.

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

Ambient Sounds is a fixed collection of fourteen recordings: twelve from [Blanket](https://github.com/rafaelmardojai/blanket) 0.8.0 and two by Tim Verberne, listed in this order: Birds, Boat, City, Coffee Shop, Fireplace, Rain, Spaceship 1, Spaceship 2, Storm, Stream, Summer Night, Train, Waves and Wind.

| Recording | |
|---|---|
| Spaceship 1 | Steady spacecraft cockpit hum |
| Spaceship 2 | Low spacecraft cockpit machinery and air rumble |

The other recordings' names say what they are, and they have no description.

A recording plays like a track, as noise does, and loops until you stop it: its first frame follows its last with nothing added or taken away, so the join sounds as the recording does there. A recording is not mixed with anything, and keeps its own level; set it with the volume.

The first play of a recording downloads that recording alone (the largest is 5 MB), showing Buffering meanwhile; choosing something else or stopping ends the download. Nothing is downloaded ahead of time: a recording next in the queue is not fetched while the track before it plays, but when the queue reaches it, so it starts after a moment of Buffering rather than gaplessly. ddsonic keeps a file only if its size and SHA-256 match the ones built into ddsonic, writes it whole into `sounds/` in the cache folder (see [files.md](files.md)), and checks it again at each play. Later plays use that copy and need no network; a copy that was removed or damaged is downloaded again. A failed download says why on the error line, keeps nothing, and the next play tries again.

Track Info (`i` in the queue) shows each recording's description, where it has one, and its credit in brief. The full credits follow.

### Ambient Sounds credits

The twelve Blanket recordings are the finished Ogg Vorbis files of [Blanket](https://github.com/rafaelmardojai/blanket) [0.8.0](https://github.com/rafaelmardojai/blanket/releases/tag/0.8.0) (commit [`a961c1f`](https://github.com/rafaelmardojai/blanket/tree/a961c1faeab69a61605b8733692b709ab5d2f09f)), as curated, edited or excerpted by **Blanket and its contributors**, and republished by ddsonic byte for byte, unchanged. Each is credited below to its original creator, under the original's license, and to whoever prepared it for Blanket; where Blanket names no one, "Blanket" stands for the project that prepared it. Sources are as listed in Blanket's [SOUNDS_LICENSING.md](https://github.com/rafaelmardojai/blanket/blob/a961c1faeab69a61605b8733692b709ab5d2f09f/SOUNDS_LICENSING.md).

| Sound | Original recording | Creator | License | Prepared for Blanket by |
|---|---|---|---|---|
| Birds | [WoodThrushinMorningShawneeForestMay272012.wav](https://freesound.org/people/kvgarlic/sounds/156826/) | kvgarlic | [CC0 1.0](https://creativecommons.org/publicdomain/zero/1.0/) | Porrumentzio |
| Boat | [Ambience_Sea_Boat_Night_Ropes_4.wav](https://freesound.org/s/439365/) | Falcet | [CC0 1.0](https://creativecommons.org/publicdomain/zero/1.0/) | Porrumentzio |
| City | [NYC_street leve02l.wav](https://freesound.org/people/gezortenplotz/sounds/44796/) | gezortenplotz | [CC BY 3.0](https://creativecommons.org/licenses/by/3.0/) | Porrumentzio |
| Coffee Shop | [Restaurant Ambiance](https://soundbible.com/1664-Restaurant-Ambiance.html) | stephan | Public domain | Blanket |
| Fireplace | [Fireplace](https://soundbible.com/1543-Fireplace.html) | ezwa | Public domain | Blanket |
| Rain | [rain ambience](https://freesound.org/people/alex36917/sounds/524605/) | alex36917 | [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/) | Porrumentzio |
| Storm | [Infinite Storm.wav](https://freesound.org/people/digifishmusic/sounds/41739/), a crossfade remix of [16707donder 02.mp3](https://freesound.org/people/Charel%20Sytze/sounds/37608/) | digifishmusic (remix); Charel Sytze (original field recording) | [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/) (remix); [CC BY 3.0](https://creativecommons.org/licenses/by/3.0/) (original) | Porrumentzio |
| Stream | [stream2.wav](https://freesound.org/people/gluckose/sounds/333987/) | gluckose | [CC0 1.0](https://creativecommons.org/publicdomain/zero/1.0/) | Blanket |
| Summer Night | [Crickets Chirping At Night](https://soundbible.com/2083-Crickets-Chirping-At-Night.html) | Lisa Redfern | Public domain | Porrumentzio, who [fitted the clip](https://github.com/rafaelmardojai/blanket/commit/f6606f952afedc7968524c30f263d1c11eaa64d0) |
| Train | [Trains of the Yamanote Line](https://freesound.org/people/SDLx/sounds/259988/) | SDLx | [CC BY 3.0](https://creativecommons.org/licenses/by/3.0/) | Rafael Mardojai CM, who [added this replacement clip](https://github.com/rafaelmardojai/blanket/commit/391379d1e496da3674b82f11b966f74c140209b3) |
| Waves | [oceanwavescrushing.wav](https://freesound.org/people/Luftrum/sounds/48412/) | Luftrum | [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/), on the source Blanket links | Porrumentzio |
| Wind | [Wind blowing in a field in Texas, USA](https://freesound.org/people/felix.blume/sounds/217506/) | felix.blume | [CC0 1.0](https://creativecommons.org/publicdomain/zero/1.0/) | Porrumentzio |

Changes: each file was edited or excerpted for Blanket as credited above (for Summer Night and Train, in the Blanket commits linked); ddsonic makes no further change. Train is the replacement clip from Blanket's history, not the differently authored and licensed recording that earlier Blanket versions used. Storm credits both the remix and the field recording it is made from.

#### Spaceship recordings

These two recordings are by **Tim Verberne** (Tim_Verberne on Freesound), from his [Turbine 2 Sounds](https://freesound.org/people/Tim_Verberne/packs/27538/) collection. Verberne describes creating these soundscapes for a science-fiction game project using synthesis and field recordings.

| ddsonic title | Original recording | Creator | License |
|---|---|---|---|
| Spaceship 1 | [Spaceship Cockpit Ambience 01.wav](https://freesound.org/people/Tim_Verberne/sounds/487416/) | Tim Verberne | [CC0 1.0](https://creativecommons.org/publicdomain/zero/1.0/) |
| Spaceship 2 | [Spaceship Cockpit Ambience 02.wav](https://freesound.org/people/Tim_Verberne/sounds/487442/) | Tim Verberne | [CC0 1.0](https://creativecommons.org/publicdomain/zero/1.0/) |

ddsonic converted the original WAVs directly to Ogg Vorbis, preserving the original gain, timing, stereo channels and sample rate.

This section is complete in itself, so that it can accompany the published recordings as their credits file.
