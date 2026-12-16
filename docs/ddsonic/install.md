# Installing ddsonic

Release files are on the [Latest release](https://github.com/DaphnisDuck/ddsonic/releases/latest) and the [Releases](https://github.com/DaphnisDuck/ddsonic/releases) page, where release candidates are marked "Pre-release". The website, [ddsonic.app](https://ddsonic.app), links to the same files. The release notes on each version's page list its files and its known limitations.

| Platform | Release files | Notes |
| --- | --- | --- |
| Linux x86-64 (glibc 2.36 or newer, ALSA) | `ddsonic-<version>-linux-amd64.tar.gz`, checked with `SHA256SUMS` | [Linux](#linux-x86-64) |
| macOS 13 or later on Apple Silicon | `ddsonic-<version>-darwin-arm64.tar.gz`, checked with its own `SHA256SUMS-darwin-arm64`, on the releases that list them | Provisional, ad-hoc signed, not notarized: [macOS on Apple Silicon](#macos-on-apple-silicon) |
| Intel Macs, Windows | None | Not supported |
| Arch Linux | The Linux x86-64 files | [Arch Linux](#arch-linux) |

Upgrading from 1.x to 2.0.0 or later? Read the [upgrade guide](upgrading.md) first. Going back to an older ddsonic is not supported.

## Linux x86-64

Download `ddsonic-<version>-linux-amd64.tar.gz` and `SHA256SUMS` from the release you want. The Linux build is for x86-64 (glibc 2.36 or newer; it needs only ALSA and glibc from your system). Check the download and install it in a POSIX shell, with `version` set to the release you downloaded, without the `v` (for example `2.0.0`):

```sh
(
  set -eu
  version=2.0.0   # the release you downloaded
  archive=ddsonic-$version-linux-amd64.tar.gz
  awk -v file="$archive" '$2 == file { print }' SHA256SUMS | sha256sum -c -
  tar -xzf "$archive"
  install -Dm755 "ddsonic-$version-linux-amd64/ddsonic" "$HOME/.local/bin/ddsonic"
  "$HOME/.local/bin/ddsonic" --version
)
```

The check stops the steps unless `SHA256SUMS` lists the archive and its checksum matches.

The Linux files of `v1.1.0`, `v1.2.0` and `v2.0.0` have a build attestation from the project's Release workflow, covering the four files `SHA256SUMS` lists. With the [GitHub CLI](https://cli.github.com/), `gh attestation verify ddsonic-<version>-linux-amd64.tar.gz --repo DaphnisDuck/ddsonic` also checks the build's provenance. `v1.0.0` has no build attestation: it was built locally, and its release page says which source it was built from.

ddsonic is developed and used on Arch; the project's CI builds and tests it on Ubuntu; the Release workflow builds the Linux files in its pinned build image and installs each archive in a clean Debian 13 container. The 1.2.0 release was tested on Arch and Debian 13.

### Application menu and manual page

The archive also holds a launcher entry, ddsonic's icon and the manual page (`share/man/man1/ddsonic.1`) in `share/`. To have ddsonic in your application menu, copy them and point the entry at the executable you installed:

```sh
cp -r ddsonic-*-linux-amd64/share/. ~/.local/share/
sed -i "s|^Exec=ddsonic\$|Exec=\"$HOME/.local/bin/ddsonic\"|" ~/.local/share/applications/ddsonic.desktop
```

The entry as shipped starts `ddsonic` from the `PATH` of your desktop session, which often lacks `~/.local/bin`; the second line gives it the full path, in quotes so that a space in it is harmless. (If your home folder's name holds a `$`, a quote, a backtick, a backslash or a `%`, edit the `Exec=` line by hand: the [Desktop Entry rules](https://specifications.freedesktop.org/desktop-entry-spec/latest/exec-variables.html) say how each is written.)

## macOS on Apple Silicon

macOS support is provisional, and for Apple Silicon only (Darwin arm64, macOS 13 or later). Intel Macs are not supported and have no release build. This is not a statement of broad macOS support.

- The executable is ad-hoc signed, not signed with an Apple Developer ID or notarized, so Gatekeeper does not recognise it, and a copy downloaded with a browser may be quarantined and blocked. The steps below download with `curl`. They do not give a way around Gatekeeper.
- The macOS files have no build attestation, so `gh attestation verify` does not cover them, and they cannot be reproduced from the tag alone.
- A known macOS limitation: a track started, a stop then play, or a seek made while paused can begin with a moment of old audio ([playback.md](playback.md), [#215](https://github.com/DaphnisDuck/ddsonic/issues/215)).
- An informational macOS CI job runs on GitHub-hosted Apple Silicon runners. It is not a required check, and some validation-tooling tests that need the Linux development shell are skipped there.

Install into a new folder of your own, in Terminal (zsh, bash or sh; no `sudo`). The files are downloaded into a new, empty temporary folder. Each step runs only if the previous one succeeded. `mkdir` without `-p` refuses a folder that already exists, so nothing is overwritten, and an existing ddsonic install and your `PATH` are left alone. If any step fails, stop: do not retry over the same folder.

### 2.0.0

These steps name the files of the [2.0.0 release](https://github.com/DaphnisDuck/ddsonic/releases/tag/v2.0.0). Use them for a later release only with that release's version in every name, and only if its page lists the same four macOS files and `SHA256SUMS-darwin-arm64`.

```sh
dl=$(mktemp -d "${TMPDIR:-/tmp}/ddsonic-dl.XXXXXX") && cd "$dl" &&
base=https://github.com/DaphnisDuck/ddsonic/releases/download/v2.0.0 &&
curl -fL --proto '=https' \
  -O "$base/ddsonic-2.0.0-darwin-arm64.tar.gz" \
  -O "$base/ddsonic-2.0.0-darwin-arm64-sbom.cdx.json" \
  -O "$base/ddsonic-2.0.0-darwin-arm64-THIRD_PARTY_NOTICES.txt" \
  -O "$base/ddsonic-2.0.0-darwin-arm64-build-sources.tar.gz" \
  -O "$base/SHA256SUMS-darwin-arm64" &&
[ "$(awk 'NF == 2 && length($1) == 64 && $1 !~ /[^0-9a-f]/ { print $2; next }
          { print "invalid line" }' SHA256SUMS-darwin-arm64 | LC_ALL=C sort)" = \
  "$(printf '%s\n' ddsonic-2.0.0-darwin-arm64.tar.gz \
      ddsonic-2.0.0-darwin-arm64-sbom.cdx.json \
      ddsonic-2.0.0-darwin-arm64-THIRD_PARTY_NOTICES.txt \
      ddsonic-2.0.0-darwin-arm64-build-sources.tar.gz | LC_ALL=C sort)" ] &&
shasum -a 256 -c SHA256SUMS-darwin-arm64 &&
prefix="$HOME/ddsonic-2.0.0-darwin-arm64" &&
mkdir -m 700 "$prefix" &&
tar -xzf ddsonic-2.0.0-darwin-arm64.tar.gz -C "$prefix" &&
"$prefix/ddsonic-2.0.0-darwin-arm64/ddsonic" --version
```

The chain stops unless `SHA256SUMS-darwin-arm64` lists exactly these four files, each once and nothing else, and the check must report `OK` for all four. `--version` must print exactly `ddsonic version v2.0.0 (commit …)`, with the full commit that the `v2.0.0` tag on the [2.0.0 release](https://github.com/DaphnisDuck/ddsonic/releases/tag/v2.0.0) points to. `RELEASE-MANIFEST.json` in the archive records the build's provenance: that commit, the executable's SHA-256, and the toolchain and codec sources it was built with. The complete corresponding source is `ddsonic-2.0.0-source.tar.gz` on the same release; the codec sources and build scripts of the macOS build are in `ddsonic-2.0.0-darwin-arm64-build-sources.tar.gz`, its notices in `ddsonic-2.0.0-darwin-arm64-THIRD_PARTY_NOTICES.txt` and its SBOM in `ddsonic-2.0.0-darwin-arm64-sbom.cdx.json`.

How the 2.0.0 macOS files were made: there was no GitHub-hosted macOS build of 2.0.0. The scheduled hosted job for the tag did not get a runner and supplied no file; the published macOS files are the accepted build made from the `v2.0.0` tag with `packaging/darwin-arm64` on a verified physical Apple Silicon Mac, and they match the checksums of that build record. 2.0.0 had no new macOS qualification: the owner's physical acceptance of the release candidate, 2.0.0-rc.2, carries forward, and those owner checks are not a full native qualification. The release's recorded gaps and deferrals carry forward too: interactive use over SSH is unverified, and native checks with a real FFmpeg and of the standalone footer were deferred.

### 1.2.0 (earlier release)

1.2.0's provisional build has 1.2.0's features and behavior. Its checksum file is pinned by its own SHA-256:

```sh
dl=$(mktemp -d "${TMPDIR:-/tmp}/ddsonic-dl.XXXXXX") && cd "$dl" &&
base=https://github.com/DaphnisDuck/ddsonic/releases/download/v1.2.0 &&
curl -fL --proto '=https' \
  -O "$base/ddsonic-1.2.0-darwin-arm64.tar.gz" \
  -O "$base/ddsonic-1.2.0-darwin-arm64-sbom.cdx.json" \
  -O "$base/ddsonic-1.2.0-darwin-arm64-THIRD_PARTY_NOTICES.txt" \
  -O "$base/ddsonic-1.2.0-darwin-arm64-build-sources.tar.gz" \
  -O "$base/SHA256SUMS-darwin-arm64" &&
[ "$(shasum -a 256 SHA256SUMS-darwin-arm64 | cut -d ' ' -f 1)" = 5eb52041ae1304e136a995fba4527e5b2fad64d1272f49c0e41bfbf7f8d01997 ] &&
shasum -a 256 -c SHA256SUMS-darwin-arm64 &&
prefix="$HOME/ddsonic-1.2.0-darwin-arm64" &&
mkdir -m 700 "$prefix" &&
tar -xzf ddsonic-1.2.0-darwin-arm64.tar.gz -C "$prefix" &&
"$prefix/ddsonic-1.2.0-darwin-arm64/ddsonic" --version
```

The chain stops unless `SHA256SUMS-darwin-arm64` itself has the SHA-256 shown, and the check must report `OK` for all four files. `--version` must print exactly:

```
ddsonic version v1.2.0 (commit ba01357d6134855f5db5ada1b5c67b9e570cad3d)
```

The 1.2.0 build was made by the release tag's Apple Silicon workflow, where the packaged executable passed a version check on a GitHub-hosted Mac. Its hand checks are those of the release candidate: the 1.2.0-rc.1 package was accepted on one physical Apple Silicon Mac, and 1.2.0's production code is unchanged from rc.1. The 1.2.0 build itself was not played on a physical Mac.

### After installing

The executable is `~/ddsonic-<version>-darwin-arm64/ddsonic-<version>-darwin-arm64/ddsonic`; run it by that path, or add its folder to your `PATH` yourself. These steps install the executable only, with no launcher entry or manual page; `ddsonic --help` gives the command-line help.

## Updating

Install a newer release's archive the same way. ddsonic does not update itself; `ddsonic update-check` says whether a newer stable release is published. Before upgrading from 1.x to 2.0.0 or later, read the [upgrade guide](upgrading.md).

## Arch Linux

On Arch Linux, install the [Linux x86-64](#linux-x86-64) files from the release, as above, or build [from source](#from-source).

## From source

You need [Go](https://go.dev/dl/) 1.26.6 or later, a C compiler, `pkg-config`, and the ALSA and codec headers:

```sh
# Debian/Ubuntu
sudo apt install build-essential pkg-config libasound2-dev libflac-dev libvorbis-dev libogg-dev libmpg123-dev
# Arch
sudo pacman -S base-devel alsa-lib flac libvorbis libogg mpg123
```

Go 1.26.6 is the compatibility floor `go.mod` declares. Releases are built and qualified with Go 1.27.5, the version `mise.toml` pins.

```sh
git clone https://github.com/DaphnisDuck/ddsonic.git
cd ddsonic
make install            # builds ./ddsonic and installs it to ~/.local/bin/ddsonic
```

`make install` also adds a launcher entry and ddsonic's icon under `~/.local/share`, so ddsonic appears in your application menu and opens in a terminal.

To update, `git pull && make install`. The [upgrade guide](upgrading.md) applies when your checkout moves from 1.x to 2.0.0 or later.

Build with `make build` or `make install`. A plain `go build` or `go install .` names the executable `cliamp`, because ddsonic keeps cliamp's Go module path; `go build -o ddsonic .` is the plain Go equivalent.

## Coming from ddmus

ddsonic was called ddmus until its first release candidate. `v1.0.0-rc.1` was published under that name and stays as it was: its files are `ddmus-1.0.0-rc.1-…`, its executable is `ddmus`, and it keeps its files in `ddmus` folders. To bring those over to ddsonic, see [moving from ddmus](files.md#moving-from-ddmus-100-rc1-and-earlier).
