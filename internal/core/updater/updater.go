package updater

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

// DefaultEndpoint is the default GitHub Releases API endpoint for Kitter.
const DefaultEndpoint = "https://api.github.com/repos/what1f/kitter/releases/latest"

// Asset describes one downloadable release artifact.
type Asset struct {
	Name        string `json:"name"`
	DownloadURL string `json:"browser_download_url"`
	Size        int64  `json:"size"`
	Digest      string `json:"digest,omitempty"`
}

// Release describes a GitHub Release returned by CheckLatest.
type Release struct {
	Version     string  `json:"version"`
	TagName     string  `json:"tag_name"`
	Name        string  `json:"name"`
	Notes       string  `json:"notes"`
	HTMLURL     string  `json:"html_url,omitempty"`
	PublishedAt string  `json:"published_at,omitempty"`
	Assets      []Asset `json:"assets"`
}

// Progress reports download or installation progress during self-update.
type Progress struct {
	Stage string // "downloading" or "installing"
	Done  int64
	Total int64
}

// ClientOption configures a Client.
type ClientOption func(*Client)

// WithEndpoint overrides the GitHub Releases API endpoint (e.g. for httptest.Server).
func WithEndpoint(endpoint string) ClientOption {
	return func(c *Client) {
		c.Endpoint = endpoint
	}
}

// WithHTTPClient overrides the underlying HTTP client.
func WithHTTPClient(hc *http.Client) ClientOption {
	return func(c *Client) {
		c.HTTPClient = hc
	}
}

// WithUserAgent overrides the User-Agent header sent to the release endpoint.
func WithUserAgent(ua string) ClientOption {
	return func(c *Client) {
		c.UserAgent = ua
	}
}

// Client queries GitHub Releases and downloads update artifacts.
type Client struct {
	Endpoint   string
	HTTPClient *http.Client
	UserAgent  string
}

// NewClient constructs a release updater Client.
func NewClient(opts ...ClientOption) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = platform.NetworkProxy
	c := &Client{
		Endpoint: DefaultEndpoint,
		HTTPClient: &http.Client{
			Transport: transport, Timeout: 20 * time.Second,
		},
		UserAgent: "Kitter-Updater",
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	if c.Endpoint == "" {
		c.Endpoint = DefaultEndpoint
	}
	if c.HTTPClient == nil {
		c.HTTPClient = &http.Client{Timeout: 20 * time.Second}
	}
	return c
}

type githubReleaseResponse struct {
	TagName     string  `json:"tag_name"`
	Name        string  `json:"name"`
	Body        string  `json:"body"`
	HTMLURL     string  `json:"html_url"`
	PublishedAt string  `json:"published_at"`
	Assets      []Asset `json:"assets"`
}

// CheckLatest fetches the latest release metadata and release notes from the configured endpoint.
func (c *Client) CheckLatest(ctx context.Context) (*Release, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("build release check request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%w: %v", domain.ErrCanceled, err)
		}
		return nil, fmt.Errorf("check latest release: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("release endpoint returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}

	var raw githubReleaseResponse
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, fmt.Errorf("decode release response: %w", err)
	}
	version := strings.TrimPrefix(strings.TrimSpace(raw.TagName), "v")
	if version == "" {
		return nil, fmt.Errorf("release response missing tag_name: %w", domain.ErrInvalidArgument)
	}

	return &Release{
		Version:     version,
		TagName:     raw.TagName,
		Name:        raw.Name,
		Notes:       ExtractReleaseNotes(raw.Body),
		HTMLURL:     raw.HTMLURL,
		PublishedAt: raw.PublishedAt,
		Assets:      raw.Assets,
	}, nil
}

// ExtractReleaseNotes normalizes line endings and trims whitespace from a GitHub Release body.
func ExtractReleaseNotes(body string) string {
	normalized := strings.ReplaceAll(body, "\r\n", "\n")
	return strings.TrimSpace(normalized)
}

// HasUpdate reports whether rel is strictly newer than currentVersion.
func HasUpdate(currentVersion string, rel *Release) bool {
	if rel == nil {
		return false
	}
	return IsNewer(rel.Version, currentVersion)
}

// IsNewer reports whether candidate is strictly newer than current.
func IsNewer(candidate, current string) bool {
	cmp, err := CompareVersions(candidate, current)
	return err == nil && cmp > 0
}

// CompareVersions compares two semver-style version strings (with optional leading "v",
// optional "-prerelease", and optional "+build"). Returns -1, 0, or 1.
func CompareVersions(a, b string) (int, error) {
	va, err := parseVersion(a)
	if err != nil {
		return 0, err
	}
	vb, err := parseVersion(b)
	if err != nil {
		return 0, err
	}

	maxLen := len(va.nums)
	if len(vb.nums) > maxLen {
		maxLen = len(vb.nums)
	}
	for i := 0; i < maxLen; i++ {
		var na, nb uint64
		if i < len(va.nums) {
			na = va.nums[i]
		}
		if i < len(vb.nums) {
			nb = vb.nums[i]
		}
		if na < nb {
			return -1, nil
		}
		if na > nb {
			return 1, nil
		}
	}

	// Stable releases outrank pre-releases of the same numeric version.
	if va.prerelease == "" && vb.prerelease == "" {
		return 0, nil
	}
	if va.prerelease == "" {
		return 1, nil
	}
	if vb.prerelease == "" {
		return -1, nil
	}
	return strings.Compare(va.prerelease, vb.prerelease), nil
}

type parsedVersion struct {
	nums       []uint64
	prerelease string
}

func parseVersion(raw string) (parsedVersion, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "v")
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	core := s
	prerelease := ""
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		core = s[:idx]
		prerelease = s[idx+1:]
	}
	if core == "" {
		return parsedVersion{}, fmt.Errorf("invalid version %q: %w", raw, domain.ErrInvalidArgument)
	}
	parts := strings.Split(core, ".")
	nums := make([]uint64, len(parts))
	for i, part := range parts {
		n, err := strconv.ParseUint(part, 10, 64)
		if err != nil {
			return parsedVersion{}, fmt.Errorf("invalid version %q: %w", raw, domain.ErrInvalidArgument)
		}
		nums[i] = n
	}
	return parsedVersion{nums: nums, prerelease: prerelease}, nil
}

// MatchCLIAsset finds the CLI archive asset matching goos and goarch.
func MatchCLIAsset(rel *Release, goos, goarch string) (*Asset, error) {
	if rel == nil {
		return nil, fmt.Errorf("release is nil: %w", domain.ErrInvalidArgument)
	}
	osName, archName, err := normalizePlatform(goos, goarch)
	if err != nil {
		return nil, err
	}
	ext := "tar.gz"
	if osName == "windows" {
		ext = "zip"
	}
	expected := fmt.Sprintf("Kitter-%s-cli-%s-%s.%s", rel.Version, osName, archName, ext)
	if asset, ok := findAssetByName(rel.Assets, expected); ok {
		return asset, nil
	}
	return nil, fmt.Errorf("CLI asset %q not found in release %s: %w", expected, rel.Version, domain.ErrNotFound)
}

// MatchDesktopAsset finds the desktop installer/archive asset matching goos and goarch.
func MatchDesktopAsset(rel *Release, goos, goarch string) (*Asset, error) {
	if rel == nil {
		return nil, fmt.Errorf("release is nil: %w", domain.ErrInvalidArgument)
	}
	osName, archName, err := normalizePlatform(goos, goarch)
	if err != nil {
		return nil, err
	}
	var expected string
	switch osName {
	case "macos":
		expected = fmt.Sprintf("Kitter-%s-macos-%s.dmg", rel.Version, archName)
	case "windows":
		expected = fmt.Sprintf("Kitter-%s-desktop-windows-%s.exe", rel.Version, archName)
	default:
		expected = fmt.Sprintf("Kitter-%s-desktop-%s-%s.tar.gz", rel.Version, osName, archName)
	}
	if asset, ok := findAssetByName(rel.Assets, expected); ok {
		return asset, nil
	}
	return nil, fmt.Errorf("desktop asset %q not found in release %s: %w", expected, rel.Version, domain.ErrNotFound)
}

func normalizePlatform(goos, goarch string) (string, string, error) {
	var osName string
	switch goos {
	case "darwin", "macos":
		osName = "macos"
	case "linux":
		osName = "linux"
	case "windows":
		osName = "windows"
	default:
		return "", "", fmt.Errorf("unsupported OS %q: %w", goos, domain.ErrInvalidArgument)
	}

	var archName string
	switch goarch {
	case "arm64", "aarch64":
		archName = "arm64"
	case "amd64", "x86_64":
		archName = "x86_64"
	default:
		return "", "", fmt.Errorf("unsupported arch %q: %w", goarch, domain.ErrInvalidArgument)
	}
	return osName, archName, nil
}

func findAssetByName(assets []Asset, name string) (*Asset, bool) {
	for i := range assets {
		if assets[i].Name == name {
			cp := assets[i]
			return &cp, true
		}
	}
	for i := range assets {
		if strings.EqualFold(assets[i].Name, name) {
			cp := assets[i]
			return &cp, true
		}
	}
	return nil, false
}

// DownloadAsset downloads asset into destDir, reporting progress and verifying any sha256 digest.
func (c *Client) DownloadAsset(
	ctx context.Context,
	asset *Asset,
	destDir string,
	onProgress func(Progress),
) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if asset == nil || asset.DownloadURL == "" {
		return "", fmt.Errorf("asset download URL is required: %w", domain.ErrInvalidArgument)
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.DownloadURL, nil)
	if err != nil {
		return "", err
	}
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("%w: %v", domain.ErrCanceled, err)
		}
		return "", fmt.Errorf("download %s: %w", asset.Name, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("download %s returned HTTP %d", asset.Name, resp.StatusCode)
	}

	destPath := filepath.Join(destDir, filepath.Base(asset.Name))
	out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return "", err
	}

	total := asset.Size
	if total <= 0 && resp.ContentLength > 0 {
		total = resp.ContentLength
	}
	hasher := sha256.New()
	var done int64
	buf := make([]byte, 32*1024)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, writeErr := out.Write(buf[:n]); writeErr != nil {
				_ = out.Close()
				return "", writeErr
			}
			_, _ = hasher.Write(buf[:n])
			done += int64(n)
			if onProgress != nil {
				onProgress(Progress{Stage: "downloading", Done: done, Total: total})
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = out.Close()
			return "", readErr
		}
	}
	if err := out.Close(); err != nil {
		return "", err
	}

	if expected, ok := strings.CutPrefix(asset.Digest, "sha256:"); ok && expected != "" {
		actual := fmt.Sprintf("%x", hasher.Sum(nil))
		if !strings.EqualFold(actual, expected) {
			_ = os.Remove(destPath)
			return "", fmt.Errorf("checksum mismatch for %s: got %s, want %s", asset.Name, actual, expected)
		}
	}
	return destPath, nil
}
