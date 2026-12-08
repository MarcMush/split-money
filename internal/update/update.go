// Package update reports whether the running build is the newest release or
// the newest commit on master, using the public GitHub API.
package update

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	// The GitHub repository the About page reports on.
	repository = "MarcMush/split-money"
	apiPath    = "/repos/" + repository
	webURL     = "https://github.com/" + repository

	defaultBaseURL = "https://api.github.com"
	defaultTTL     = time.Hour
	// failedTTL retries a failed check sooner, so an instance that starts
	// offline recovers without a restart.
	failedTTL      = 5 * time.Minute
	requestTimeout = 5 * time.Second
)

// releaseVersion matches the versions stamped into release builds.
var releaseVersion = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+$`)

var (
	disabledStatus = Status{State: "unknown", Hint: "about.update_disabled"}
	failedStatus   = Status{State: "unknown", Hint: "about.update_failed"}
)

// Status is the update state as the About page shows it.
type Status struct {
	State  string // "current", "outdated" or "unknown", also a CSS class
	Hint   string // i18n key of the sentence that explains the state
	Latest string // newest release tag or short commit, when there is one
	URL    string // page that shows Latest
}

// Config describes the running build.
type Config struct {
	Version  string
	Commit   string
	Disabled bool
	BaseURL  string // GitHub API root; tests point this at a local server
	TTL      time.Duration
	Now      func() time.Time
}

// Checker caches one build's update status.
type Checker struct {
	version  string
	commit   string
	disabled bool
	baseURL  string
	ttl      time.Duration
	now      func() time.Time

	mu      sync.Mutex
	cached  Status
	expires time.Time
}

// New returns a checker for the given build.
func New(cfg Config) *Checker {
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultBaseURL
	}
	if cfg.TTL <= 0 {
		cfg.TTL = defaultTTL
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Checker{
		version:  strings.TrimSpace(cfg.Version),
		commit:   strings.TrimSpace(cfg.Commit),
		disabled: cfg.Disabled,
		baseURL:  strings.TrimRight(cfg.BaseURL, "/"),
		ttl:      cfg.TTL,
		now:      cfg.Now,
	}
}

// Status returns the cached status, checking GitHub when the cache has expired.
func (c *Checker) Status(ctx context.Context) Status {
	if c.disabled {
		return disabledStatus
	}

	c.mu.Lock()
	cached, expires := c.cached, c.expires
	c.mu.Unlock()
	if c.now().Before(expires) {
		return cached
	}

	status, err := c.fetch(ctx)
	cacheFor := c.ttl
	if err != nil {
		status, cacheFor = failedStatus, failedTTL
	}

	c.mu.Lock()
	c.cached = status
	c.expires = c.now().Add(cacheFor)
	c.mu.Unlock()
	return status
}

func (c *Checker) fetch(ctx context.Context) (Status, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	if !releaseVersion.MatchString(c.version) {
		if c.commit == "" {
			return Status{State: "unknown", Hint: "about.update_no_commit"}, nil
		}
		return c.commitStatus(ctx)
	}
	return c.releaseStatus(ctx)
}

func (c *Checker) releaseStatus(ctx context.Context) (Status, error) {
	tag, err := c.releaseTag(ctx)
	if err != nil {
		return Status{}, err
	}
	status := Status{
		State:  "current",
		Hint:   "about.update_latest_release",
		Latest: tag,
		URL:    webURL + "/releases/tag/" + tag,
	}
	if normalizeVersion(tag) != normalizeVersion(c.version) {
		status.State = "outdated"
		status.Hint = "about.update_new_release"
	}
	return status, nil
}

func (c *Checker) commitStatus(ctx context.Context) (Status, error) {
	sha, err := c.masterCommit(ctx)
	if err != nil {
		return Status{}, err
	}
	status := Status{
		State:  "current",
		Hint:   "about.update_latest_commit",
		Latest: shortSHA(sha),
		URL:    webURL + "/commit/" + sha,
	}
	if !strings.EqualFold(c.commit, sha) {
		status.State = "outdated"
		status.Hint = "about.update_behind"
	}
	return status, nil
}

func (c *Checker) releaseTag(ctx context.Context) (string, error) {
	// The newest release is authoritative, but tags exist on repositories that
	// publish images from tags without creating a release.
	var release struct {
		TagName string `json:"tag_name"`
	}
	if err := c.get(ctx, apiPath+"/releases/latest", &release); err == nil {
		if tag := strings.TrimSpace(release.TagName); tag != "" {
			return tag, nil
		}
	}

	var tags []struct {
		Name string `json:"name"`
	}
	if err := c.get(ctx, apiPath+"/tags?per_page=1", &tags); err != nil {
		return "", err
	}
	if len(tags) == 0 || strings.TrimSpace(tags[0].Name) == "" {
		return "", fmt.Errorf("no release tag")
	}
	return strings.TrimSpace(tags[0].Name), nil
}

func (c *Checker) masterCommit(ctx context.Context) (string, error) {
	var commit struct {
		SHA string `json:"sha"`
	}
	if err := c.get(ctx, apiPath+"/commits/master", &commit); err != nil {
		return "", err
	}
	if commit.SHA == "" {
		return "", fmt.Errorf("no commit sha")
	}
	return commit.SHA, nil
}

func (c *Checker) get(ctx context.Context, path string, target any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "split-money/"+c.version)

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", path, response.Status)
	}
	return json.NewDecoder(response.Body).Decode(target)
}

func normalizeVersion(version string) string {
	return strings.TrimPrefix(strings.ToLower(strings.TrimSpace(version)), "v")
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}
