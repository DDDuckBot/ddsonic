package main

// ddsonic (#274, Omakase IV §17.3): how update-check reads versions.

import (
	"cmp"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/bjarneo/cliamp/internal/appmeta"
)

// releaseVersion is a stable release's number, vMAJOR.MINOR.PATCH.
type releaseVersion struct{ major, minor, patch int }

func (v releaseVersion) String() string {
	return "v" + strconv.Itoa(v.major) + "." + strconv.Itoa(v.minor) + "." + strconv.Itoa(v.patch)
}

var stableTag = regexp.MustCompile(`^v(\d{1,9})\.(\d{1,9})\.(\d{1,9})$`)

// parseStableTag reads a stable release tag, vX.Y.Z and nothing else: the
// form ddsonic tags releases with (tools/version.sh).
func parseStableTag(tag string) (releaseVersion, bool) {
	m := stableTag.FindStringSubmatch(tag)
	if m == nil {
		return releaseVersion{}, false
	}
	n := func(s string) int { i, _ := strconv.Atoi(s); return i }
	return releaseVersion{n(m[1]), n(m[2]), n(m[3])}, true
}

// buildVersion is this build's version as update-check reads it.
type buildVersion struct {
	base       releaseVersion
	prerelease string // "rc.1" for v1.2.0-rc.1
	ahead      int    // commits after the tag: v1.2.0-56-g1a2b3c4
	dirty      bool   // local changes: -dirty
}

// tag is the tag the build is at or after: v1.2.0, or v1.2.0-rc.1.
func (b buildVersion) tag() string {
	if b.prerelease != "" {
		return b.base.String() + "-" + b.prerelease
	}
	return b.base.String()
}

// buildVersionForm is a release (v1.2.0), a pre-release (v1.2.0-rc.1) or
// either with git describe's distance and commit after it (-56-g1a2b3c4);
// -dirty is taken off first. A pre-release is dot-separated alphanumerics,
// so "56-g1a2b3c4" is a distance, never a pre-release.
var buildVersionForm = regexp.MustCompile(`^v(\d{1,9})\.(\d{1,9})\.(\d{1,9})(?:-([0-9A-Za-z]+(?:\.[0-9A-Za-z]+)*))?(?:-(\d{1,9})-g[0-9a-f]{4,64})?$`)

// parseBuildVersion reads a version this build can report: a release or
// pre-release (packaging/release.sh), or a source build's
// (tools/version.sh). A build from a commit with no tag behind it reports
// only the commit, and a plain go build "dev": neither has a release to
// compare.
func parseBuildVersion(v string) (buildVersion, bool) {
	v, dirty := strings.CutSuffix(v, "-dirty")
	m := buildVersionForm.FindStringSubmatch(v)
	if m == nil {
		return buildVersion{}, false
	}
	n := func(s string) int { i, _ := strconv.Atoi(s); return i }
	return buildVersion{
		base:       releaseVersion{n(m[1]), n(m[2]), n(m[3])},
		prerelease: m[4],
		ahead:      n(m[5]),
		dirty:      dirty,
	}, true
}

// compare is -1, 0 or 1 as v is before, the same as or after w.
func (v releaseVersion) compare(w releaseVersion) int {
	return cmp.Or(cmp.Compare(v.major, w.major), cmp.Compare(v.minor, w.minor), cmp.Compare(v.patch, w.patch))
}

// releasePage is where a stable release is published.
func releasePage(v releaseVersion) string {
	return appmeta.ProjectURL() + "/releases/tag/" + v.String()
}

// updateResult is what update-check found: whether a stable release newer
// than this build is published, and what to tell the user.
type updateResult struct {
	newer   bool
	message string
}

// interpretUpdate compares this build's version, current, with the latest
// stable release. A development build is after the tag it names, not
// before it as a SemVer pre-release would be: v1.2.0-56-g1a2b3c4 is 56
// commits after v1.2.0, so v1.2.0 is not an update for it. A pre-release
// is before its own release: v1.2.0 is an update for v1.2.0-rc.1.
func interpretUpdate(current string, latest releaseVersion) updateResult {
	name := appmeta.ClientName()
	available := func(this string) updateResult {
		return updateResult{true, fmt.Sprintf("%s %v is available (this build is %s): %s", name, latest, this, releasePage(latest))}
	}
	if current == "" {
		current = "dev"
	}
	b, ok := parseBuildVersion(current)
	if !ok {
		return updateResult{false, fmt.Sprintf("This build's version, %q, is not a release version, so it cannot be compared. The latest stable release is %v: %s", current, latest, releasePage(latest))}
	}
	order := b.base.compare(latest)
	// A pre-release, or a build after one, is before the release it names.
	newer := order < 0 || order == 0 && b.prerelease != ""
	development := b.ahead > 0 || b.dirty
	if !development {
		switch {
		case newer && b.prerelease != "":
			return available("the pre-release " + current)
		case newer:
			return available(current)
		case b.prerelease != "":
			return updateResult{false, fmt.Sprintf("This is %s, a pre-release of %v. The latest stable release is %v.", current, b.base, latest)}
		case order == 0:
			return updateResult{false, fmt.Sprintf("%s %s is up to date: it is the latest stable release.", name, current)}
		default:
			return updateResult{false, fmt.Sprintf("This build, %s, is newer than the latest stable release, %v.", current, latest)}
		}
	}
	var where string
	switch {
	case b.ahead > 0 && b.dirty:
		where = fmt.Sprintf("%d commits after %s, with local changes", b.ahead, b.tag())
	case b.ahead > 0:
		where = fmt.Sprintf("%d commits after %s", b.ahead, b.tag())
	default:
		where = b.tag() + " with local changes"
	}
	dev := fmt.Sprintf("This is a development build, %s (%s).", where, current)
	switch {
	case newer:
		return updateResult{true, fmt.Sprintf("%s %s %v is available: %s", dev, name, latest, releasePage(latest))}
	case b.prerelease != "":
		return updateResult{false, fmt.Sprintf("%s The latest stable release is %v.", dev, latest)}
	case order == 0:
		return updateResult{false, fmt.Sprintf("%s %v is the latest stable release; there is no newer stable release.", dev, latest)}
	default:
		return updateResult{false, fmt.Sprintf("%s It is newer than the latest stable release, %v.", dev, latest)}
	}
}
