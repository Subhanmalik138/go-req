// Package req implements the core of the req HTTP client: building a
// request from CLI options, sending it, and formatting the response.
package req

import (
	"bytes"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Options is everything the CLI can ask for in one request.
type Options struct {
	Method       string
	URL          string
	Headers      []string // each "Name: Value"
	Data         string   // body; "@path" reads the body from a file
	Form         []string // each "key=value", sent as application/x-www-form-urlencoded
	Query        []string // each "key=value", appended to the URL
	BasicAuth    string   // "user:password"
	Bearer       string
	JSON         bool // set Content-Type: application/json and pretty-print JSON responses
	Raw          bool // never pretty-print the response body
	NoFollow     bool
	MaxRedirects int
	Timeout      time.Duration
	Insecure     bool
}

// Result is what came back from the server, plus how long it took.
type Result struct {
	StatusCode int
	Proto      string
	Headers    http.Header
	Body       []byte
	Elapsed    time.Duration
}

// ParseHeader splits a "Name: Value" header line. The value may contain
// colons; the name must not be empty.
func ParseHeader(raw string) (name, value string, err error) {
	name, value, ok := strings.Cut(raw, ":")
	if !ok {
		return "", "", fmt.Errorf("invalid header %q: expected \"Name: Value\"", raw)
	}
	name = strings.TrimSpace(name)
	value = strings.TrimSpace(value)
	if name == "" {
		return "", "", fmt.Errorf("invalid header %q: empty name", raw)
	}
	return name, value, nil
}

// ParseKeyValue splits a "key=value" pair. The value may contain "=".
func ParseKeyValue(raw string) (key, value string, err error) {
	key, value, ok := strings.Cut(raw, "=")
	if !ok {
		return "", "", fmt.Errorf("invalid pair %q: expected \"key=value\"", raw)
	}
	if strings.TrimSpace(key) == "" {
		return "", "", fmt.Errorf("invalid pair %q: empty key", raw)
	}
	return key, value, nil
}

// BuildRequest turns Options into an *http.Request ready to send.
// It resolves the body source, query parameters and auth headers.
func BuildRequest(opts Options) (*http.Request, error) {
	if opts.URL == "" {
		return nil, errors.New("no URL given")
	}
	if !strings.Contains(opts.URL, "://") {
		opts.URL = "http://" + opts.URL
	}

	method := strings.ToUpper(opts.Method)
	if method == "" {
		method = http.MethodGet
		if opts.Data != "" || len(opts.Form) > 0 {
			method = http.MethodPost
		}
	}

	var body io.Reader
	contentType := ""

	if len(opts.Form) > 0 {
		values := url.Values{}
		for _, f := range opts.Form {
			k, v, err := ParseKeyValue(f)
			if err != nil {
				return nil, err
			}
			values.Add(k, v)
		}
		encoded := values.Encode()
		body = strings.NewReader(encoded)
		contentType = "application/x-www-form-urlencoded"
	} else if opts.Data != "" {
		data := opts.Data
		if strings.HasPrefix(data, "@") {
			raw, err := os.ReadFile(strings.TrimPrefix(data, "@"))
			if err != nil {
				return nil, fmt.Errorf("read body file: %w", err)
			}
			data = string(raw)
		}
		body = strings.NewReader(data)
		if opts.JSON {
			contentType = "application/json"
		}
	}

	// Append query parameters, preserving any already on the URL.
	if len(opts.Query) > 0 {
		parsed, err := url.Parse(opts.URL)
		if err != nil {
			return nil, fmt.Errorf("parse URL: %w", err)
		}
		q := parsed.Query()
		for _, item := range opts.Query {
			k, v, err := ParseKeyValue(item)
			if err != nil {
				return nil, err
			}
			q.Add(k, v)
		}
		parsed.RawQuery = q.Encode()
		opts.URL = parsed.String()
	}

	req, err := http.NewRequest(method, opts.URL, body)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for _, h := range opts.Headers {
		name, value, err := ParseHeader(h)
		if err != nil {
			return nil, err
		}
		req.Header.Add(name, value)
	}
	if opts.BasicAuth != "" {
		user, pass, _ := strings.Cut(opts.BasicAuth, ":")
		req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(user+":"+pass)))
	} else if opts.Bearer != "" {
		req.Header.Set("Authorization", "Bearer "+opts.Bearer)
	}
	req.Header.Set("User-Agent", "req/1.0")
	return req, nil
}

// NewClient builds an *http.Client honouring the timeout, redirect and
// TLS options. MaxRedirects <= 0 means the default of 10; NoFollow stops
// after the first redirect response.
func NewClient(opts Options) *http.Client {
	max := opts.MaxRedirects
	if max <= 0 {
		max = 10
	}
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: opts.Insecure}, //nolint:gosec // user asked for it
	}
	client := &http.Client{
		Timeout:   opts.Timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if opts.NoFollow {
				return http.ErrUseLastResponse
			}
			if len(via) >= max {
				return fmt.Errorf("stopped after %d redirects", max)
			}
			return nil
		},
	}
	return client
}

// Do sends the request and reads the whole response body. The returned
// Result is usable even for error statuses — a 404 is a response, not a
// Go error. Network failures and timeouts are returned as error.
func Do(opts Options) (*Result, error) {
	req, err := BuildRequest(opts)
	if err != nil {
		return nil, err
	}
	client := NewClient(opts)
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response body: %w", err)
	}
	return &Result{
		StatusCode: resp.StatusCode,
		Proto:      resp.Proto,
		Headers:    resp.Header,
		Body:       body,
		Elapsed:    time.Since(start),
	}, nil
}

// IsJSON reports whether the response looks like JSON from its
// Content-Type header.
func (r *Result) IsJSON() bool {
	ct := r.Headers.Get("Content-Type")
	return strings.Contains(ct, "application/json") || strings.HasSuffix(ct, "+json")
}

// PrettyBody returns the response body, JSON-indented when it parses as
// JSON and pretty printing is wanted. Otherwise the raw body is returned.
func (r *Result) PrettyBody(pretty bool) []byte {
	if !pretty || len(r.Body) == 0 {
		return r.Body
	}
	var v any
	dec := json.NewDecoder(bytes.NewReader(r.Body))
	if err := dec.Decode(&v); err != nil {
		return r.Body
	}
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return r.Body
	}
	return out
}

// StatusLine renders "HTTP/1.1 200 OK" the way curl -i does.
func (r *Result) StatusLine() string {
	return fmt.Sprintf("%s %d %s", r.Proto, r.StatusCode, http.StatusText(r.StatusCode))
}
