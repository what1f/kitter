package platform

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/what1f/kitter/internal/domain"
)

const (
	// DefaultHTTPTimeout is applied when HTTPRequest.Timeout <= 0 and ctx has no deadline.
	DefaultHTTPTimeout = 30 * time.Second
	// DefaultHTTPMaxBytes caps response body size at 20 MiB when HTTPRequest.MaxBytes <= 0.
	DefaultHTTPMaxBytes int64 = 20 << 20
)

// HTTPRequest describes a controlled HTTP request initiated by host code or a capability plugin.
type HTTPRequest struct {
	Method       string            `json:"method,omitempty"`
	URL          string            `json:"url"`
	Headers      map[string]string `json:"headers,omitempty"`
	Body         string            `json:"body,omitempty"`
	Timeout      time.Duration     `json:"-"`
	MaxBytes     int64             `json:"max_bytes,omitempty"`
	RequireHTTPS bool              `json:"require_https,omitempty"`
	ProxyURL     string            `json:"proxy_url,omitempty"`
}

// HTTPResponse holds the bounded result of DoHTTP.
type HTTPResponse struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
	URL     string            `json:"url"`
}

var defaultHTTPTransport = &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	MaxIdleConns:          32,
	IdleConnTimeout:       60 * time.Second,
	TLSHandshakeTimeout:   15 * time.Second,
	ExpectContinueTimeout: 2 * time.Second,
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
	if maxBytes <= 0 {
		maxBytes = DefaultHTTPMaxBytes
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
	if proxyStr := strings.TrimSpace(req.ProxyURL); proxyStr != "" {
		proxyParsed, pErr := url.Parse(proxyStr)
		if pErr != nil {
			return HTTPResponse{}, fmt.Errorf("invalid proxy URL %q: %w", proxyStr, domain.ErrInvalidArgument)
		}
		cloned := defaultHTTPTransport.Clone()
		cloned.Proxy = http.ProxyURL(proxyParsed)
		transport = cloned
	}

	var bodyReader io.Reader
	if req.Body != "" {
		bodyReader = strings.NewReader(req.Body)
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, rawURL, bodyReader)
	if err != nil {
		return HTTPResponse{}, fmt.Errorf("build HTTP request: %w", err)
	}
	for k, v := range req.Headers {
		if strings.TrimSpace(k) != "" {
			httpReq.Header.Set(k, v)
		}
	}
	if httpReq.Header.Get("User-Agent") == "" {
		httpReq.Header.Set("User-Agent", "Kitter/2")
	}

	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return fmt.Errorf("stopped after 10 redirects")
			}
			if req.RequireHTTPS && !strings.EqualFold(r.URL.Scheme, "https") {
				return fmt.Errorf("redirect to non-HTTPS URL %q blocked", r.URL.String())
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

	limited := io.LimitReader(resp.Body, maxBytes+1)
	bodyBytes, err := io.ReadAll(limited)
	if err != nil {
		return HTTPResponse{}, fmt.Errorf("read HTTP response body: %w", err)
	}
	if int64(len(bodyBytes)) > maxBytes {
		return HTTPResponse{}, fmt.Errorf("HTTP response exceeded max size (%d bytes)", maxBytes)
	}

	headers := make(map[string]string, len(resp.Header))
	for k, vals := range resp.Header {
		headers[strings.ToLower(k)] = strings.Join(vals, ", ")
	}

	finalURL := rawURL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}

	return HTTPResponse{
		Status:  resp.StatusCode,
		Headers: headers,
		Body:    string(bodyBytes),
		URL:     finalURL,
	}, nil
}
