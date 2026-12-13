# Source precision in Track Info

For a local WAV or FLAC file, Track Info and the Metadata sidebar show **Source precision**: the sample precision the file declares in its own header. FLAC's comes from its STREAMINFO block, and a WAV file's from its `fmt ` chunk, which says integer or IEEE float (for example `24-bit integer` or `32-bit float`). A WAVE_FORMAT_EXTENSIBLE file that declares fewer valid bits than it stores shows both, as in `20-bit integer (24-bit container)`.

The row describes the file only. It is not the decoder's output, the `bit_depth` transport ([audio-quality.md](../audio-quality.md)), the mixer's format or what the output device plays, and it is no claim of bit-perfect playback. Other formats, compressed WAV (ADPCM, A-law, μ-law), RF64, a FLAC file behind an ID3 tag, and any header that is missing or inconsistent show no row. Remote, provider and SSH tracks show none either.

## When the header is read

ddsonic reads only a few bytes of the header, never while drawing the screen. It reads the selected file once while Track Info or the sidebar, or both, can show it. Opening the other view on the same file, or moving to another queue entry with the same path, uses that read. It reads the file again only after the selection leaves it or both views close. A file changed in place shows its earlier precision until then.
