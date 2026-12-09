package main

// ddsonic (#274, Omakase IV §17.3): "ddsonic update-check", the approved
// manual update check. Only an explicit "update-check" runs it: nothing
// checks at startup or on a schedule, and nothing is downloaded or
// installed. It makes at most one request, a GET of GitHub's latest stable
// release of this repository (GitHub's "latest release" excludes drafts and
// pre-releases), and sends only what every ddsonic request sends: its
// User-Agent (appmeta.UserAgent). No credentials, no identifiers, no
// telemetry.
//
// Network policy: the client uses http.DefaultTransport, so proxies from
// the environment apply as they do to ddsonic's other HTTP requests, and
// the network-mode gate on that transport covers it once one lands. allow
// is consulted first: when it refuses, nothing is sent.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/bjarneo/cliamp/internal/appmeta"
)

// latestReleaseURL is the one address update-check asks: GitHub's API for
// the project's repository (appmeta.ProjectURL).
var latestReleaseURL = "https://api.github.com/repos/" +
	strings.TrimPrefix(appmeta.ProjectURL(), "https://github.com/") + "/releases/latest"

const (
	// updateCheckTimeout bounds the whole exchange, body included.
	updateCheckTimeout = 15 * time.Second
	// maxReleaseBody bounds what is read of the answer. A release's JSON,
	// with its notes and assets, is a few tens of KB.
	maxReleaseBody = 1 << 20
)

// updateChecker asks for the latest stable release.
type updateChecker struct {
	client *http.Client
	// allow is the network policy's answer for this request, asked before
	// anything is sent; nil allows. ddsonic's only network mode today is
	// Normal, which allows it.
	allow func() error
}

// defaultUpdateChecker is the checker update-check uses.
var defaultUpdateChecker = &updateChecker{
	client: &http.Client{CheckRedirect: noRedirects}, // http.DefaultTransport
}

// noRedirects keeps the check to one request: a redirect is answered as
// the response it is, not followed.
func noRedirects(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// latestRelease is the part of GitHub's release JSON update-check reads.
type latestRelease struct {
	TagName    string `json:"tag_name"`
	Prerelease bool   `json:"prerelease"`
	Draft      bool   `json:"draft"`
}

// check asks for the latest stable release and compares it with current,
// this build's version.
func (u *updateChecker) check(ctx context.Context, current string) (updateResult, error) {
	if u.allow != nil {
		if err := u.allow(); err != nil {
			return updateResult{}, fmt.Errorf("update check not sent: %w", err)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, updateCheckTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestReleaseURL, nil)
	if err != nil {
		return updateResult{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", appmeta.UserAgent())
	resp, err := u.client.Do(req)
	if err != nil {
		return updateResult{}, fmt.Errorf("could not reach GitHub to check for updates: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxReleaseBody+1))
	if err != nil {
		return updateResult{}, fmt.Errorf("reading GitHub's answer: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return updateResult{}, statusError(resp)
	}
	if len(body) > maxReleaseBody {
		return updateResult{}, errors.New("GitHub's answer is larger than a release: not read")
	}
	var rel latestRelease
	if err := json.Unmarshal(body, &rel); err != nil {
		return updateResult{}, fmt.Errorf("GitHub's answer is not a release: %w", err)
	}
	latest, ok := parseStableTag(rel.TagName)
	if !ok || rel.Prerelease || rel.Draft {
		return updateResult{}, fmt.Errorf("GitHub's latest release is not a stable version (tag %q)", rel.TagName)
	}
	return interpretUpdate(current, latest), nil
}

// statusError says why a response other than 200 is not an answer.
func statusError(resp *http.Response) error {
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return errors.New("GitHub lists no stable release of " + appmeta.ClientName())
	case (resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests) &&
		(resp.Header.Get("X-RateLimit-Remaining") == "0" || resp.Header.Get("Retry-After") != ""):
		return errors.New("GitHub's request limit was reached: try update-check again later")
	}
	return fmt.Errorf("GitHub answered %d %s to the update check", resp.StatusCode, http.StatusText(resp.StatusCode))
}

// updateCheckCommand is "update-check". It reads no config and starts no
// player.
func updateCheckCommand() *cli.Command {
	return &cli.Command{
		Name:  "update-check",
		Usage: "check GitHub for a newer stable release (installs nothing)",
		Description: "Asks GitHub once for the latest stable release of " + appmeta.ClientName() + " and compares it\n" +
			"with this build's version. It checks only when you run it; nothing is\n" +
			"downloaded or installed, and pre-releases are not offered.",
		Action: func(ctx context.Context, c *cli.Command) error {
			if c.Args().Present() {
				return usageError("update-check (it takes no arguments)")
			}
			res, err := defaultUpdateChecker.check(ctx, version)
			if err != nil {
				return err
			}
			return printLine(c, res.message)
		},
	}
}
