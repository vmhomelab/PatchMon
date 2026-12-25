package util

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sync"
	"time"
)

// ReleasesPageURL lists the published server images for people.
const ReleasesPageURL = "https://hub.docker.com/r/vmhomelabde/patchhaven-server/tags"

const (
	releaseTagsURL  = "https://hub.docker.com/v2/repositories/vmhomelabde/patchhaven-server/tags?page_size=100&ordering=last_updated"
	releaseCacheTTL = 10 * time.Minute
)

// ErrNoRelease means the lookup worked, but no version has been released yet.
// It is not a failure: only the dev tag exists, or the image itself does not.
var ErrNoRelease = errors.New("no version has been released yet")

var releaseTagRe = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

// releaseChecker finds the newest released version. Every release is a server
// image tagged X.Y.Z, so the image registry is the list of releases. The agents
// are part of the image, so they have the same version.
type releaseChecker struct {
	url    string
	client *http.Client

	mu        sync.Mutex
	version   string
	err       error
	checkedAt time.Time
}

var releases = &releaseChecker{url: releaseTagsURL, client: &http.Client{Timeout: 5 * time.Second}}

// LatestReleaseVersion returns the newest released version. The answer is kept
// for a few minutes, a failure included, so a server without internet access
// does not wait for the timeout on every page.
func LatestReleaseVersion(ctx context.Context) (string, error) {
	return releases.latest(ctx)
}

func (c *releaseChecker) latest(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.checkedAt.IsZero() && time.Since(c.checkedAt) < releaseCacheTTL {
		return c.version, c.err
	}
	version, err := c.fetch(ctx)
	// The caller went away, which says nothing about the registry.
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	c.version, c.err, c.checkedAt = version, err, time.Now()
	return version, err
}

func (c *releaseChecker) fetch(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return "", err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return "", ErrNoRelease
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("release list returned status %d", resp.StatusCode)
	}
	var body struct {
		Results []struct {
			Name string `json:"name"`
		} `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&body); err != nil {
		return "", fmt.Errorf("read release list: %w", err)
	}
	latest := ""
	for _, tag := range body.Results {
		if releaseTagRe.MatchString(tag.Name) && (latest == "" || CompareVersions(tag.Name, latest) > 0) {
			latest = tag.Name
		}
	}
	if latest == "" {
		return "", ErrNoRelease
	}
	return latest, nil
}
