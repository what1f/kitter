package platform

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/what1f/kitter/internal/domain"
)

const (
	// DefaultHTTPTimeout is applied when HTTPRequest.Timeout <= 0 and ctx has no deadline.
	DefaultHTTPTimeout = 30 * time.Second
	// DefaultHTTPMaxBytes caps in-memory string response bodies at 20 MiB when HTTPRequest.MaxBytes <= 0.
	DefaultHTTPMaxBytes int64 = 20 << 20
	// DefaultHTTPFileMaxBytes caps streamed SaveTo downloads at 128 MiB when HTTPRequest.MaxBytes <= 0.
	DefaultHTTPFileMaxBytes int64 = 128 << 20
	// maxSaveToErrorBytes caps diagnostic error body read when SaveTo receives a non-2xx response.
	maxSaveToErrorBytes int64 = 64 << 10
)

// HTTPRequest describes a controlled HTTP request initiated by host code or a capability plugin.
type HTTPRequest struct {
	Method             string            `json:"method,omitempty"`
	URL                string            `json:"url"`
	Headers            map[string]string `json:"headers,omitempty"`
	Body               string            `json:"body,omitempty"`
	BodyFile           string            `json:"body_file,omitempty"`
	SaveTo             string            `json:"save_to,omitempty"`
	Timeout            time.Duration     `json:"-"`
	MaxBytes           int64             `json:"max_bytes,omitempty"`
	RequireHTTPS       bool              `json:"require_https,omitempty"`
	FollowRedirects    *bool             `json:"follow_redirects,omitempty"`
	InsecureSkipVerify bool              `json:"insecure_skip_verify,omitempty"`
	ProxyURL           string            `json:"proxy_url,omitempty"`
}

// HTTPResponse holds the bounded result of DoHTTP.
type HTTPResponse struct {
	Status       int               `json:"status"`
	Headers      map[string]string `json:"headers"`
	Body         string            `json:"body"`
	URL          string            `json:"url"`
	BytesWritten int64             `json:"bytesWritten,omitempty"`
}

var defaultHTTPTransport = &http.Transport{
	Proxy:                 NetworkProxy,
	MaxIdleConns:          32,
	IdleConnTimeout:       60 * time.Second,
	TLSHandshakeTimeout:   15 * time.Second,
	ExpectContinueTimeout: 2 * time.Second,
}

func NewUpdateHTTPClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = NetworkProxy
	return &http.Client{Transport: transport, Timeout: 20 * time.Second}
}

// DoHTTP performs a bounded HTTP request with timeout, response size cap, scheme validation,
// and optional explicit proxy support.
func DoHTTP(ctx context.Context, req HTTPRequest) (HTTPResponse, error) {
	rawURL := strings.TrimSpace(req.URL)
	if rawURL == "" {
		return HTTPResponse{}, fmt.Errorf("HTTP request URL is empty: %w", domain.ErrInvalidArgument)
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" {
		return HTTPResponse{}, fmt.Errorf("invalid HTTP URL %q: %w", rawURL, domain.ErrInvalidArgument)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return HTTPResponse{}, fmt.Errorf("unsupported URL scheme %q: %w", parsed.Scheme, domain.ErrInvalidArgument)
	}
	if req.RequireHTTPS && scheme != "https" {
		return HTTPResponse{}, fmt.Errorf("HTTPS is required for %q: %w", rawURL, domain.ErrInvalidArgument)
	}

	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodGet
	}
	maxBytes := req.MaxBytes
	saveTo := strings.TrimSpace(req.SaveTo)
	if maxBytes <= 0 {
		if saveTo != "" {
			maxBytes = DefaultHTTPFileMaxBytes
		} else {
			maxBytes = DefaultHTTPMaxBytes
		}
	}

	if ctx == nil {
		ctx = context.Background()
	}
	var cancel context.CancelFunc
	if req.Timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, req.Timeout)
		defer cancel()
	} else if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		ctx, cancel = context.WithTimeout(ctx, DefaultHTTPTimeout)
		defer cancel()
	}

	transport := defaultHTTPTransport
	proxyStr := strings.TrimSpace(req.ProxyURL)
	if proxyStr != "" || req.InsecureSkipVerify {
		cloned := defaultHTTPTransport.Clone()
		if proxyStr != "" {
			proxyParsed, pErr := url.Parse(proxyStr)
			if pErr != nil {
				return HTTPResponse{}, fmt.Errorf("invalid proxy URL %q: %w", proxyStr, domain.ErrInvalidArgument)
			}
			cloned.Proxy = http.ProxyURL(proxyParsed)
		}
		if req.InsecureSkipVerify {
			if cloned.TLSClientConfig == nil {
				cloned.TLSClientConfig = &tls.Config{}
			} else {
				cloned.TLSClientConfig = cloned.TLSClientConfig.Clone()
			}
			cloned.TLSClientConfig.InsecureSkipVerify = true //nolint:gosec // explicitly requested for self-signed LAN servers
		}
		transport = cloned
	}

	httpReq, closeBodyFile, err := buildHTTPRequest(ctx, method, rawURL, req)
	if err != nil {
		return HTTPResponse{}, err
	}
	if closeBodyFile != nil {
		defer closeBodyFile()
	}
	for k, v := range req.Headers {
		if strings.TrimSpace(k) != "" {
			httpReq.Header.Set(k, v)
		}
	}
	if httpReq.Header.Get("User-Agent") == "" {
		httpReq.Header.Set("User-Agent", "Kitter/2")
	}

	followRedirects := req.FollowRedirects == nil || *req.FollowRedirects
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if !followRedirects {
				return http.ErrUseLastResponse
			}
			if len(via) >= 10 {
				return fmt.Errorf("stopped after 10 redirects")
			}
			if req.RequireHTTPS && !strings.EqualFold(r.URL.Scheme, "https") {
				return fmt.Errorf("redirect to non-HTTPS URL %q blocked", r.URL.String())
			}
			if len(via) > 0 && sameOrigin(via[0].URL, r.URL) {
				if auth := via[0].Header.Get("Authorization"); auth != "" && r.Header.Get("Authorization") == "" {
					r.Header.Set("Authorization", auth)
				}
			}
			return nil
		},
	}

	resp, err := client.Do(httpReq)
	if err != nil {
		if ctx.Err() == context.Canceled {
			return HTTPResponse{}, fmt.Errorf("%w: %v", domain.ErrCanceled, err)
		}
		return HTTPResponse{}, fmt.Errorf("HTTP %s %s: %w", method, rawURL, err)
	}
	defer resp.Body.Close()

	headers := make(map[string]string, len(resp.Header))
	for k, vals := range resp.Header {
		headers[strings.ToLower(k)] = strings.Join(vals, ", ")
	}

	finalURL := rawURL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}

	if saveTo != "" && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		written, err := streamBodyToFile(resp.Body, saveTo, maxBytes)
		if err != nil {
			return HTTPResponse{}, err
		}
		return HTTPResponse{
			Status:       resp.StatusCode,
			Headers:      headers,
			URL:          finalURL,
			BytesWritten: written,
		}, nil
	}

	readLimit := maxBytes
	if saveTo != "" {
		readLimit = min(maxBytes, maxSaveToErrorBytes)
	}
	limited := io.LimitReader(resp.Body, readLimit+1)
	bodyBytes, err := io.ReadAll(limited)
	if err != nil {
		return HTTPResponse{}, fmt.Errorf("read HTTP response body: %w", err)
	}
	if saveTo == "" && int64(len(bodyBytes)) > maxBytes {
		return HTTPResponse{}, fmt.Errorf("HTTP response exceeded max size (%d bytes)", maxBytes)
	}
	if saveTo != "" && int64(len(bodyBytes)) > readLimit {
		bodyBytes = bodyBytes[:readLimit]
	}

	return HTTPResponse{
		Status:  resp.StatusCode,
		Headers: headers,
		Body:    string(bodyBytes),
		URL:     finalURL,
	}, nil
}

func buildHTTPRequest(ctx context.Context, method, rawURL string, req HTTPRequest) (*http.Request, func(), error) {
	bodyFile := strings.TrimSpace(req.BodyFile)
	if bodyFile != "" {
		f, err := os.Open(bodyFile)
		if err != nil {
			return nil, nil, fmt.Errorf("open HTTP body file %s: %w", bodyFile, err)
		}
		info, err := f.Stat()
		if err != nil {
			_ = f.Close()
			return nil, nil, fmt.Errorf("stat HTTP body file %s: %w", bodyFile, err)
		}
		if info.IsDir() {
			_ = f.Close()
			return nil, nil, fmt.Errorf("HTTP body file %s is a directory: %w", bodyFile, domain.ErrInvalidArgument)
		}
		httpReq, err := http.NewRequestWithContext(ctx, method, rawURL, f)
		if err != nil {
			_ = f.Close()
			return nil, nil, fmt.Errorf("build HTTP request: %w", err)
		}
		httpReq.ContentLength = info.Size()
		httpReq.GetBody = func() (io.ReadCloser, error) {
			return os.Open(bodyFile)
		}
		return httpReq, func() { _ = f.Close() }, nil
	}

	var bodyReader io.Reader
	if req.Body != "" {
		bodyReader = strings.NewReader(req.Body)
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, rawURL, bodyReader)
	if err != nil {
		return nil, nil, fmt.Errorf("build HTTP request: %w", err)
	}
	return httpReq, nil, nil
}

func streamBodyToFile(r io.Reader, dstPath string, maxBytes int64) (int64, error) {
	dir := filepath.Dir(dstPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, fmt.Errorf("create download parent dir %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".kitter-dl-*")
	if err != nil {
		return 0, fmt.Errorf("create temp download file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	n, copyErr := io.Copy(tmp, io.LimitReader(r, maxBytes+1))
	syncErr := tmp.Sync()
	closeErr := tmp.Close()
	if copyErr != nil {
		return 0, fmt.Errorf("write download %s: %w", dstPath, copyErr)
	}
	if n > maxBytes {
		return 0, fmt.Errorf("HTTP response exceeded max size (%d bytes)", maxBytes)
	}
	if syncErr != nil {
		return 0, fmt.Errorf("sync download %s: %w", dstPath, syncErr)
	}
	if closeErr != nil {
		return 0, fmt.Errorf("close download %s: %w", dstPath, closeErr)
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(tmpPath, 0o644)
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return 0, fmt.Errorf("move download to %s: %w", dstPath, err)
	}
	cleanup = false
	return n, nil
}

func sameOrigin(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}
