#!/bin/sh
# ddsonic: writes a minimal CycloneDX 1.5 SBOM for the macOS ARM64 binary $1
# (version $2), built against the codec prefix $3, to stdout: the Go modules
# the binary reports, the Go toolchain, the static codec libraries (from the
# prefix's codecs.txt) and the macOS system libraries it loads (otool -L).
# Run from the build tree packaging/darwin-arm64/release.sh prepares.
#
# The Go part follows packaging/sbom.sh, the Linux release's.
set -eu
# The C locale, as in the Linux build image: sort order and awk character classes.
export LC_ALL=C

binary=$1
version=$2
prefix=$3

native() { # name version license linkage [url sha256]
	jq -n --arg n "$1" --arg v "$2" --arg l "$3" --arg k "$4" --arg u "${5:-}" --arg s "${6:-}" '
		{type: "library", name: $n, version: $v, properties: [{name: "ddsonic:linkage", value: $k}]}
		+ (if $l == "" then {} else {licenses: [{license: {id: $l}}]} end)
		+ (if $u == "" then {} else {externalReferences: [{type: "distribution", url: $u,
			hashes: [{alg: "SHA-256", content: $s}]}]} end)'
}

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

go version -m "$binary" > "$tmp/buildinfo"
awk '$1 == "dep" { print $2, $3, $4 }' "$tmp/buildinfo" | sort -u > "$tmp/mods"
# The allowed replacements, as in packaging/sbom.sh.
replacements='go-librespot github.com/devgianlu/go-librespot v0.9.1
dhowden-tag github.com/dhowden/tag v0.0.0-20240417053706-3d75831295e8'
awk '$1 == "=>" { print last, $2, $3 } { last = ($1 == "dep") ? $2 " " $3 : "" }' "$tmp/buildinfo" | sort > "$tmp/replaced"
if [ "$(cat "$tmp/replaced")" != "$(printf '%s\n' "$replacements" | awk '{ print $2, $3, "./third_party/" $1, "(devel)" }' | sort)" ]; then
	echo "sbom: the binary's module replacements are not exactly the recorded ones" >&2
	exit 1
fi
prov() { awk -v k="$2" '$1 == k { print $2 }' "third_party/$1.provenance"; }
while read -r name replaced_mod replaced_ver; do
	awk '$1 == "patch" { print $2, $3 }' "third_party/$name.provenance" > "$tmp/patches.$name"
	if [ ! -s "$tmp/patches.$name" ] || [ -z "$(prov "$name" base-h1)" ] || [ -z "$(prov "$name" active-h1)" ]; then
		echo "sbom: third_party/$name.provenance does not record the base, the patches and active-h1" >&2
		exit 1
	fi
done <<REPLACEMENTS
$replacements
REPLACEMENTS
modified() { # name module version
	short=${2#github.com/}
	short=${short#devgianlu/}
	jq -R -n --arg n "$2" --arg v "$3" --arg short "$short" --arg dir "third_party/$1" --arg base "$(prov "$1" base-h1)" --arg active "$(prov "$1" active-h1)" '
		[inputs | split(" ") | {path: .[0], sum: .[1]}] as $p
		| {type: "library", name: $n, version: $v,
		   description: ($short + " " + $v + " modified by ddsonic: built from " + $dir + " in the source archive"),
		   properties: ([{name: "ddsonic:modified", value: "true"},
		                 {name: "ddsonic:replacement", value: $dir},
		                 {name: "ddsonic:active-h1", value: $active}]
		                + [$p[] | {name: "ddsonic:patch", value: (.path + " " + .sum)}]),
		   pedigree: {
		     ancestors: [{type: "library", name: $n, version: $v, purl: ("pkg:golang/" + $n + "@" + $v),
		                  properties: [{name: "go:sum", value: $base}]}],
		     patches: [$p[] | {type: "unofficial", diff: {url: .path}}],
		     notes: ("upstream " + $n + " " + $v + " (Go module checksum " + $base + ") with the listed patches applied in order; active-h1 " + $active + " is computed by ddsonic, not an upstream hash")}}' < "$tmp/patches.$1"
}
if [ ! -s "$tmp/mods" ]; then
	echo "sbom: $binary names no Go modules" >&2
	exit 1
fi

license_of() {
	case "$1" in
	mpg123) echo LGPL-2.1-only ;;
	*) echo BSD-3-Clause ;;
	esac
}

{
	while read -r mod ver sum; do
		name=$(printf '%s\n' "$replacements" | awk -v m="$mod" -v v="$ver" '$2 == m && $3 == v { print $1 }')
		if [ -n "$name" ]; then
			modified "$name" "$mod" "$ver"
			continue
		fi
		jq -n --arg n "$mod" --arg v "$ver" --arg s "$sum" \
			'{type: "library", name: $n, version: $v, purl: ("pkg:golang/" + $n + "@" + $v)}
			 + (if $s == "" then {} else {properties: [{name: "go:sum", value: $s}]} end)'
	done < "$tmp/mods"
	jq -n --arg v "$(go env GOVERSION)" '{type: "library", name: "go (standard library and runtime)", version: $v, licenses: [{license: {id: "BSD-3-Clause"}}]}'
	while read -r name ver url sum; do
		native "$name" "$ver" "$(license_of "$name")" static "$url" "$sum"
	done < "$prefix/codecs.txt"
	otool -L "$binary" | awk 'NR > 1 { print $1 }' | while read -r lib; do
		native "$lib" "system (macOS)" "" dynamic
	done
} > "$tmp/components"

jq -s --arg v "$version" '{
	bomFormat: "CycloneDX",
	specVersion: "1.5",
	version: 1,
	metadata: {component: {type: "application", name: "ddsonic", version: $v, licenses: [{license: {id: "GPL-3.0-only"}}],
		properties: [{name: "ddsonic:platform", value: "darwin/arm64"}]}},
	components: .
}' "$tmp/components"
