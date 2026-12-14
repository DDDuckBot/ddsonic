#!/usr/bin/env bash
# ddsonic #330: manual Apple Silicon qualification of one owner-authorized
# source commit, run by .github/workflows/native-qualification.yml:
#
#   SOURCE_SHA=<commit> SOURCE_TREE=<tree> bash .github/scripts/native-qualification.sh
#
# This checkout is the trusted tooling: the workflow's own commit on main.
# The source must be that commit or one of its ancestors, given by its full
# commit and tree IDs; any mismatch stops the run before anything is built.
# The source is checked out separately, detached at that commit, and tested
# with its own pinned Go (packaging/darwin-arm64/ci-go.sh) and codec
# libraries (codecs.sh):
#
# - the three focused tests, 20 times each without and with -race;
# - native_qualification_diag_test.go, which this script adds to the source's
#   player package for the run only (go test -overlay), 5 times in each mode;
# - not the real-FFmpeg seam tests: no approved, checksummed FFmpeg is
#   supplied, so the run executes none, not even one on the runner's PATH,
#   installs none, and reports the comparison as unavailable;
# - an untagged executable built from a git archive of the source as
#   packaging/darwin-arm64/release.sh builds, checked for architecture,
#   linkage, deployment target, signature, embedded identity and --help.
#   It stays on the runner.
#
# Only allowlisted values reach the log and the job summary: identities,
# versions, counts and the diagnostics' numbers. Every command's own output
# stays in the runner's temporary directory, which the runner discards. The
# script's standard error is discarded until that directory exists and is
# kept there afterwards; an unexpected stop prints a fixed failure line.
# Commands from the source run without the job's step-output files and
# tokens in their environment. The run fails when an identity or a mandatory
# check fails; a missing optional prerequisite is reported, not failed.
set -euo pipefail
umask 077

readonly REPEATS=20 DIAG_REPEATS=5
readonly FOCUSED='^(TestGaplessFiniteFFmpegSeam|TestSearchBestOffsetNoAllocations|TestVisTapKeepsTheLastFramesWhenPlaybackEnds)$'
readonly FOCUSED_NAME='^(TestGaplessFiniteFFmpegSeam|TestSearchBestOffsetNoAllocations|TestVisTapKeepsTheLastFramesWhenPlaybackEnds)(/[A-Za-z0-9_,.-]{1,80})?$'
readonly TARGETS='TestGaplessFiniteFFmpegSeam/short_middle_track TestSearchBestOffsetNoAllocations TestVisTapKeepsTheLastFramesWhenPlaybackEnds/natural_completion'
readonly DIAG='^TestNativeQualification(Seam|Alloc|Vis)Diag$'
# Diagnostic values are numbers and words; only an allocation site, a Go
# function name, may also hold / ( ) * [ ].
readonly DIAG_LINE='^NQDIAG [a-z_]{1,24}( [a-z_]{1,40}=[A-Za-z0-9_.,-]{1,40})+$'
readonly DIAG_SITE='^NQDIAG alloc_site rank=[0-9]{1,2} objects=[0-9]{1,12} site=[A-Za-z][][A-Za-z0-9_./()*,-]{0,159}$'
readonly SMOKE_VERSION=v0.0.0-native-qualification
readonly MACOS_TARGET=13.0

# say prints one line to the log and the job summary. Its argument is fixed
# text or values already checked against an allowlist.
say() {
	printf '%s\n' "$1"
	if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
		printf '%s\n' "$1" >>"$GITHUB_STEP_SUMMARY"
	fi
}

RESULT=
fail_closed() {
	RESULT=fail
	say "- **Result: FAIL**: $1"
	exit 1
}

# on_exit prints a fixed failure line when the script stops on an error
# before it printed a result.
on_exit() {
	local status=$?
	if [ "$status" != 0 ] && [ -z "$RESULT" ]; then
		RESULT=fail
		say "- **Result: FAIL**: the run stopped at an unexpected error (exit $status)"
	fi
	exit "$status"
}

# allow prints value when it matches the extended regular expression, else
# a placeholder.
allow() {
	if printf '%s' "$1" | grep -Eqx -- "$2" && [ "$(printf '%s' "$1" | wc -l)" -eq 0 ]; then
		printf '%s' "$1"
	else
		printf '(unrecognized)'
	fi
}

is_oid() { [[ ${#1} -eq 40 && $1 =~ ^[0-9a-f]{40}$ ]]; }

# sandbox runs a command without the paths of the job's step files or any
# token in its environment, so the source's tests and scripts are not handed
# the summary, the outputs, or later steps' environment and PATH.
sandbox() {
	env -u GITHUB_STEP_SUMMARY -u GITHUB_OUTPUT -u GITHUB_ENV -u GITHUB_PATH -u GITHUB_STATE \
		-u GITHUB_TOKEN -u ACTIONS_RUNTIME_TOKEN -u ACTIONS_ID_TOKEN_REQUEST_TOKEN \
		-u ACTIONS_ID_TOKEN_REQUEST_URL -u ACTIONS_RUNTIME_URL -u ACTIONS_CACHE_URL -u ACTIONS_RESULTS_URL \
		"$@"
}

# verify_identity checks the dispatch, the trusted checkout and the source
# commit and tree. Every failure stops the run.
verify_identity() {
	local default
	is_oid "${SOURCE_SHA:-}" || fail_closed "source_sha is not a full lowercase 40-digit commit ID"
	is_oid "${SOURCE_TREE:-}" || fail_closed "source_tree is not a full lowercase 40-digit tree ID"
	[ "${GITHUB_EVENT_NAME:-}" = workflow_dispatch ] || fail_closed "the run was not a manual dispatch"
	[ "${GITHUB_REF:-}" = refs/heads/main ] || fail_closed "the workflow did not run from main"
	default=$(jq -r '.repository.default_branch // empty' "${GITHUB_EVENT_PATH:-/nonexistent}" 2>/dev/null) || default=
	[ "$default" = main ] || fail_closed "main is not the repository's default branch in the dispatch event"
	is_oid "${GITHUB_SHA:-}" || fail_closed "the workflow commit is not a full commit ID"
	[ "$(git rev-parse --is-shallow-repository 2>/dev/null)" = false ] || fail_closed "the workflow checkout is shallow or missing"
	[ "$(git rev-parse --verify --quiet 'HEAD^{commit}')" = "$GITHUB_SHA" ] || fail_closed "the workflow checkout is not the workflow commit"
	[ -z "$(git status --porcelain --untracked-files=all)" ] || fail_closed "the workflow checkout has changes"
	[ -z "$(git config --get-regexp 'extraheader' 2>/dev/null || true)" ] || fail_closed "the workflow checkout kept credentials"
	[ "$(git rev-parse --verify --quiet "$SOURCE_SHA^{commit}")" = "$SOURCE_SHA" ] || fail_closed "the source commit is not in the workflow commit's history"
	git merge-base --is-ancestor "$SOURCE_SHA" "$GITHUB_SHA" || fail_closed "the source commit is not in the workflow commit's history"
	[ "$(git rev-parse --verify --quiet "$SOURCE_SHA^{tree}")" = "$SOURCE_TREE" ] || fail_closed "the source commit's tree is not source_tree"
	say "- workflow commit: \`$GITHUB_SHA\` (main)"
	say "- source commit: \`$SOURCE_SHA\`, tree \`$SOURCE_TREE\`: verified, in main's history"
}

check_platform() {
	[ "$(uname -s)/$(uname -m)" = Darwin/arm64 ] || fail_closed "this runs on Apple Silicon (Darwin arm64) only"
	[ "$(sysctl -n sysctl.proc_translated 2>/dev/null || echo 0)" != 1 ] || fail_closed "the shell runs under Rosetta"
	local tool
	for tool in git jq clang make lipo otool codesign vtool xcrun pkg-config shasum tar curl perl; do
		command -v "$tool" >/dev/null || fail_closed "a required tool is missing: $tool"
	done
	say "- runner: macOS $(allow "$(sw_vers -productVersion)" '[0-9.]{1,12}') ($(allow "$(sw_vers -buildVersion)" '[0-9A-Za-z]{1,12}')), arm64, image $(allow "${ImageOS:-unknown}" '[a-z0-9]{1,20}') $(allow "${ImageVersion:-unknown}" '[0-9A-Za-z.]{1,30}')"
	say "- Xcode: $(allow "$(xcodebuild -version 2>/dev/null | head -n 1)" 'Xcode [0-9.]{1,12}'), clang $(allow "$(clang --version | head -n 1 | sed -n 's/.*clang version \([0-9.]*\).*/\1/p')" '[0-9.]{1,12}')"
}

# counts prints "| name | pass | fail | skip |" rows from a go test -json
# file for the test names matching name_re, and the number of other names.
counts() { # file name_re
	jq -R -r --arg re "$2" 'fromjson? | select((.Test | type) == "string" and (.Action == "pass" or .Action == "fail" or .Action == "skip"))
		| if (.Test | test($re)) then "\(.Test) \(.Action)" else "- \(.Action)" end' "$1" |
		awk '
		$1 == "-" { other++; next }
		NF == 2 { n[$1, $2]++; seen[$1] = 1 }
		END {
			for (t in seen) printf "| `%s` | %d | %d | %d |\n", t, n[t, "pass"], n[t, "fail"], n[t, "skip"]
			if (other) printf "| (%d results of other test names, not listed) | | | |\n", other
		}' | sort
}

# count prints how many times test name ended with action in a go test -json
# file.
count() { # file name action
	jq -R --arg t "$2" --arg a "$3" 'fromjson? | select(.Test == $t and .Action == $a)' "$1" | grep -c '^{' || true
}

# diag_lines prints the allowlisted diagnostic lines in a go test -json file.
diag_lines() { # file
	jq -R -r 'fromjson? | select(.Action == "output" and (.Output | type) == "string") | .Output | rtrimstr("\n")' "$1" |
		grep -Ex -e "$DIAG_LINE" -e "$DIAG_SITE" || true
}

# gotest runs go test -json in the source's checkout into file, and prints
# its exit status.
gotest() { # file args...
	local file=$1 status=0
	shift
	(cd "$SRC" && sandbox go test -json "$@") >"$file" 2>"$file.stderr" || status=$?
	printf '%s' "$status"
}

table() { # title file name_re
	say ""
	say "$1"
	say ""
	say "| test | pass | fail | skip |"
	say "| --- | ---: | ---: | ---: |"
	local line
	while IFS= read -r line; do
		[ -n "$line" ] && say "$line"
	done < <(counts "$2" "$3")
}

STAGES=()
FAILED=0
stage() { # name status note
	STAGES+=("| $1 | $2 | $3 |")
	if [ "$2" = fail ]; then FAILED=1; fi
}

focused() { # mode
	local mode=$1 file="$WORK/focused-$1.jsonl" status ok=pass t args=()
	[ "$mode" = plain ] || args=(-race)
	status=$(gotest "$file" ${args[@]+"${args[@]}"} -count="$REPEATS" -timeout=15m -run "$FOCUSED" ./player)
	table "### Focused tests, $mode, $REPEATS repetitions (go test exit $status)" "$file" "$FOCUSED_NAME"
	[ "$status" = 0 ] || ok=fail
	for t in $TARGETS; do
		if [ "$(count "$file" "$t" pass)" != "$REPEATS" ] || [ "$(count "$file" "$t" fail)" != 0 ]; then ok=fail; fi
	done
	stage "focused tests, $mode" "$ok" "go test exit $status; a pass needs exit 0 and $REPEATS of $REPEATS passes for each target"
}

diagnostics() { # mode
	local mode=$1 file="$WORK/diag-$1.jsonl" status ok=pass args=() line
	[ "$mode" = plain ] || args=(-race)
	status=$(gotest "$file" -overlay="$WORK/overlay.json" ${args[@]+"${args[@]}"} -count="$DIAG_REPEATS" -timeout=10m -run "$DIAG" ./player)
	table "### Diagnostics, $mode, $DIAG_REPEATS repetitions (go test exit $status)" "$file" "$DIAG"
	say ""
	say '```'
	while IFS= read -r line; do say "$line"; done < <(diag_lines "$file")
	say '```'
	[ "$status" = 0 ] || ok=fail
	stage "diagnostics, $mode" "$ok" "go test exit $status; observations only, the source's assertions unchanged"
}

# real_ffmpeg reports the real-FFmpeg comparison as unavailable. Without an
# approved, checksummed FFmpeg and ffprobe the run executes neither, even if
# the runner's PATH has them (command -v only looks them up).
real_ffmpeg() {
	local found=absent
	if command -v ffmpeg >/dev/null || command -v ffprobe >/dev/null; then found="present, not run"; fi
	say ""
	say "### Real FFmpeg: unavailable"
	say ""
	say "No approved, checksummed FFmpeg and ffprobe are supplied to this run, so it runs none and installs none. The real-FFmpeg seam comparison remains open."
	say "- ffmpeg or ffprobe on the runner's PATH: $found"
	stage "real FFmpeg (optional)" unavailable "pending an approved, verified FFmpeg and ffprobe"
}

# smoke builds the untagged executable from a git archive of the source, as
# packaging/darwin-arm64/release.sh builds a release, and checks it.
smoke() {
	local snap="$WORK/snapshot" exe="$WORK/ddsonic" home="$WORK/home" ok=pass got sum dylibs minos lines
	# The flags and environment of release.sh, with a smoke-only version.
	local ldflags="-s -w -buildid= -X main.version=$SMOKE_VERSION -X main.sourceSHA=$SOURCE_SHA -extldflags '-lvorbisenc -lvorbis -lFLAC -logg -lmpg123 -lm'"
	build() {
		sandbox env -u CGO_CFLAGS -u CGO_CPPFLAGS -u CGO_CXXFLAGS -u CGO_LDFLAGS -u CC -u CXX -u PKG_CONFIG_PATH \
			CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 GOFLAGS=-buildvcs=false MACOSX_DEPLOYMENT_TARGET="$MACOS_TARGET" "$@"
	}
	# The snapshot, its extraction and the build write to a private log.
	if ! (mkdir -p "$snap" "$home" && git archive --format=tar "$SOURCE_SHA" | tar -x -C "$snap" &&
		cd "$snap" && build go mod vendor && build go build -a -trimpath -mod=vendor -ldflags="$ldflags" -o "$exe" .) >"$WORK/smoke-build.log" 2>&1; then
		stage "untagged executable" fail "the build failed"
		return
	fi
	say ""
	say "### Untagged executable (stays on the runner)"
	say ""
	# A failed inspection reads as empty and fails the check.
	if [ "$(lipo -archs "$exe" 2>>"$WORK/smoke-inspect.log")" = arm64 ]; then say "- architecture: arm64"; else say "- architecture: not arm64 only"; ok=fail; fi
	dylibs=$(otool -L "$exe" 2>>"$WORK/smoke-inspect.log" | awk 'NR > 1 { print $1 }') || dylibs=
	if [ -n "$dylibs" ] && ! printf '%s\n' "$dylibs" | grep -Evq '^(/usr/lib/|/System/Library/)[A-Za-z0-9_./+-]{1,160}$' &&
		! printf '%s\n' "$dylibs" | grep -Eiq 'flac|vorbis|ogg|mpg123'; then
		say "- linkage: macOS system libraries only, codecs static ($(printf '%s\n' "$dylibs" | wc -l | tr -d ' ') libraries)"
		while IFS= read -r lines; do say "  - \`$lines\`"; done <<<"$dylibs"
	else
		say "- linkage: loads a library outside macOS, or a codec dynamically"
		ok=fail
	fi
	minos=$(vtool -show-build "$exe" 2>>"$WORK/smoke-inspect.log" | awk '$1 == "minos" { print $2 }' | head -n 1) || minos=
	if [ "$minos" = "$MACOS_TARGET" ]; then say "- deployment target: macOS $MACOS_TARGET"; else say "- deployment target: not macOS $MACOS_TARGET"; ok=fail; fi
	if codesign --verify "$exe" >/dev/null 2>&1; then say "- signature: verifies (linker ad hoc)"; else say "- signature: does not verify"; ok=fail; fi
	sum=$(shasum -a 256 "$exe" 2>>"$WORK/smoke-inspect.log" | awk '{ print $1 }') || sum=
	if [[ $sum =~ ^[0-9a-f]{64}$ ]]; then say "- SHA-256: \`$sum\`"; else say "- SHA-256: unavailable"; ok=fail; fi
	# From an empty home, without the job's environment, each bounded to 30 s.
	run_exe() { env -i HOME="$home" PATH=/usr/bin:/bin TMPDIR="$home" perl -e 'alarm 30; exec @ARGV or die' "$exe" "$@"; }
	got=$(run_exe --version 2>/dev/null) || got=
	if [ "$got" = "ddsonic version $SMOKE_VERSION (commit $SOURCE_SHA)" ]; then
		say "- \`--version\`: ddsonic version $SMOKE_VERSION (commit \`$SOURCE_SHA\`)"
	else
		say "- \`--version\`: does not name $SMOKE_VERSION and the source commit"
		ok=fail
	fi
	if run_exe --help >"$WORK/help.txt" 2>&1 && grep -q '^USAGE:' "$WORK/help.txt" && grep -q '^VERSION:' "$WORK/help.txt"; then
		say "- \`--help\`: exit 0, $(wc -l <"$WORK/help.txt" | tr -d ' ') lines with USAGE and VERSION"
	else
		say "- \`--help\`: failed or incomplete"
		ok=fail
	fi
	say "- files the two runs left in the empty home: $(allow "$(find "$home" -mindepth 1 2>/dev/null | wc -l | tr -d ' ')" '[0-9]{1,9}')"
	stage "untagged executable" "$ok" "architecture, linkage, deployment target, signature, identity and help"
}

main() {
	local trusted status attempt pin
	# Until the private scratch directory exists, standard error is discarded.
	exec 2>/dev/null
	trap on_exit EXIT
	[ -n "${GITHUB_STEP_SUMMARY:-}" ] && printf '%s\n\n' "## Native Apple Silicon qualification" >>"$GITHUB_STEP_SUMMARY"
	command -v jq >/dev/null || fail_closed "a required tool is missing: jq"
	trusted=$(git rev-parse --show-toplevel 2>/dev/null) || fail_closed "the workflow checkout is missing"
	cd "$trusted"
	verify_identity
	check_platform
	[ -d "${RUNNER_TEMP:-}" ] || fail_closed "RUNNER_TEMP is not a directory"
	WORK=$(cd "$(mktemp -d "$RUNNER_TEMP/native-qualification.XXXXXX")" && pwd -P) || fail_closed "the scratch directory could not be made"
	exec 2>>"$WORK/stderr.log"
	SRC="$WORK/source"
	git worktree add --quiet --detach "$SRC" "$SOURCE_SHA" >/dev/null 2>&1 || fail_closed "the source checkout failed"
	if [ "$(git -C "$SRC" rev-parse HEAD)" != "$SOURCE_SHA" ] || [ "$(git -C "$SRC" rev-parse 'HEAD^{tree}')" != "$SOURCE_TREE" ] ||
		[ -n "$(git -C "$SRC" status --porcelain --untracked-files=all)" ]; then
		fail_closed "the source checkout is not the exact source"
	fi
	for pin in packaging/darwin-arm64/ci-go.sh packaging/darwin-arm64/codecs.sh mise.toml player; do
		[ -e "$SRC/$pin" ] || fail_closed "the source has no $pin"
	done

	# Go, as the source pins it, checked against its SHA-256 (ci-go.sh).
	mkdir "$WORK/tools"
	(cd "$SRC" && sandbox sh packaging/darwin-arm64/ci-go.sh "$WORK/tools" "$SOURCE_SHA") >"$WORK/go.log" 2>&1 ||
		fail_closed "Go setup with the source's ci-go.sh failed"
	export PATH="$WORK/tools/go/bin:$PATH" GOTOOLCHAIN=local CGO_ENABLED=1
	say "- Go: $(allow "$(cd "$SRC" && go env GOVERSION)" 'go[0-9.]{1,12}') $(allow "$(cd "$SRC" && go env GOHOSTOS)/$(cd "$SRC" && go env GOHOSTARCH)" 'darwin/arm64'), the source's pin, SHA-256 checked"

	# The codec libraries, from their pinned sources (codecs.sh), up to 3
	# attempts for network resets.
	for attempt in 1 2 3; do
		rm -rf "$WORK/codecs"
		if (cd "$SRC" && sandbox env DDSONIC_MACOS_TARGET="$MACOS_TARGET" sh packaging/darwin-arm64/codecs.sh "$WORK/codecs") >"$WORK/codecs.$attempt.log" 2>&1; then
			break
		fi
		say "- codecs.sh: attempt $attempt of 3 failed"
		[ "$attempt" != 3 ] || fail_closed "the codec libraries did not build"
		sleep 30
	done
	[ -f "$WORK/codecs/codecs.txt" ] || fail_closed "the codec libraries did not list their versions"
	say "- codec libraries (static, arm64, macOS $MACOS_TARGET):"
	while read -r name version _ sum; do
		say "  - $(allow "$name" '[A-Za-z0-9]{1,20}') $(allow "$version" '[0-9.]{1,12}') \`$(allow "$sum" '[0-9a-f]{64}')\`"
	done <"$WORK/codecs/codecs.txt"
	export PKG_CONFIG_LIBDIR="$WORK/codecs/lib/pkgconfig"
	unset PKG_CONFIG_PATH

	jq -n --arg dst "$SRC/player/zz_native_qualification_diag_test.go" \
		--arg src "$trusted/.github/scripts/native_qualification_diag_test.go" \
		'{Replace: {($dst): $src}}' >"$WORK/overlay.json"

	focused plain
	focused race
	diagnostics plain
	diagnostics race
	real_ffmpeg
	smoke
	if [ -z "$(git -C "$SRC" status --porcelain --untracked-files=all)" ] && [ "$(git -C "$SRC" rev-parse HEAD)" = "$SOURCE_SHA" ]; then
		stage "source unchanged" pass "the detached checkout is clean at the source commit"
	else
		stage "source unchanged" fail "the detached checkout changed during the run"
	fi

	say ""
	say "### Stages"
	say ""
	say "| stage | result | note |"
	say "| --- | --- | --- |"
	local row
	for row in "${STAGES[@]}"; do say "$row"; done
	say ""
	say "Raw output and the executable stayed in the runner's temporary directory; nothing was uploaded."
	if [ "$FAILED" = 0 ]; then
		RESULT=pass
		say "- **Result: PASS** (an unavailable optional check is listed above and stays open)"
	else
		fail_closed "a mandatory check failed (see Stages)"
	fi
}

if [ "${BASH_SOURCE[0]}" = "$0" ]; then
	main "$@"
fi
