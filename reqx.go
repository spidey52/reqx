package reqx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type H map[string]any

// HTTPError represents an HTTP response with a status code >= 400.
type HTTPError struct {
	StatusCode int
	Status     string
	Message    string
	Headers    http.Header
	Body       []byte
	Response   *http.Response
}

func (e *HTTPError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("reqx: HTTP %s: %s", e.Status, e.Message)
	}
	return fmt.Sprintf("reqx: HTTP %s", e.Status)
}

// LogEvent contains all the details of the request lifecycle.
type LogEvent struct {
	Request     *http.Request
	RequestBody []byte    // Safely captured request body
	Response    *Response // Will be nil if network failed
	Error       error
	Duration    time.Duration
	RemoteAddr  string // The actual connected IP address
}

// Client is the reusable HTTP client.
type Client struct {
	HTTPClient *http.Client
	BaseURL    string

	// Logger is an optional hook that fires after every request.
	Logger func(e LogEvent)
}

// New creates a new Client with sensible defaults.
func New() *Client {
	return &Client{
		HTTPClient: &http.Client{Timeout: 30 * time.Second},
	}
}

// Request is a fluent builder for an HTTP request.
type Request struct {
	client      *Client
	method      string
	url         string
	headers     http.Header
	queryParams url.Values

	// bodyProvider delays body creation until Do() is called
	bodyProvider func() (io.Reader, string, error)
}

// Get, Post, Put, Patch, Delete initialize a new request builder.
func (c *Client) Get(u string) *Request    { return c.Req(http.MethodGet, u) }
func (c *Client) Post(u string) *Request   { return c.Req(http.MethodPost, u) }
func (c *Client) Put(u string) *Request    { return c.Req(http.MethodPut, u) }
func (c *Client) Patch(u string) *Request  { return c.Req(http.MethodPatch, u) }
func (c *Client) Delete(u string) *Request { return c.Req(http.MethodDelete, u) }

func (c *Client) Req(method, u string) *Request {
	return &Request{
		client:      c,
		method:      method,
		url:         u,
		headers:     make(http.Header),
		queryParams: url.Values{},
	}
}

// Header adds a single HTTP header.
func (r *Request) Header(key string, value any) *Request {
	r.headers.Add(key, asString(value))
	return r
}

// Headers sets multiple HTTP headers from a map.
func (r *Request) Headers(headers map[string]any) *Request {
	for k, v := range headers {
		r.headers.Set(k, asString(v))
	}
	return r
}

// Param adds a single URL query parameter.
func (r *Request) Param(key string, value any) *Request {
	r.queryParams.Add(key, asString(value))
	return r
}

// Params sets multiple URL query parameters from a map.
func (r *Request) Params(params map[string]any) *Request {
	for k, v := range params {
		r.queryParams.Set(k, asString(v))
	}
	return r
}

// JSON sets the request body to a JSON encoded value.
func (r *Request) JSON(v any) *Request {
	r.bodyProvider = func() (io.Reader, string, error) {
		b, err := json.Marshal(v)
		return bytes.NewReader(b), "application/json", err
	}
	return r
}

// Form sets the request body as URL-encoded form data.
func (r *Request) Form(data map[string]string) *Request {
	r.bodyProvider = func() (io.Reader, string, error) {
		v := url.Values{}
		for key, val := range data {
			v.Set(key, val)
		}
		return strings.NewReader(v.Encode()), "application/x-www-form-urlencoded", nil
	}
	return r
}

// Body sets a raw io.Reader body and an explicit content type.
func (r *Request) Body(reader io.Reader, contentType string) *Request {
	r.bodyProvider = func() (io.Reader, string, error) {
		return reader, contentType, nil
	}
	return r
}

// Multipart sets the request body as multipart/form-data.
// Uses io.Pipe to stream the body directly without buffering into memory.
func (r *Request) Multipart(fields map[string]string, files map[string]io.Reader) *Request {
	r.bodyProvider = func() (io.Reader, string, error) {
		pr, pw := io.Pipe()
		mw := multipart.NewWriter(pw)

		go func() {
			var err error
			defer func() {
				_ = mw.Close()
				_ = pw.CloseWithError(err)
			}()

			for k, v := range fields {
				if err = mw.WriteField(k, v); err != nil {
					return
				}
			}
			for filename, reader := range files {
				part, err := mw.CreateFormFile(filename, filename)
				if err != nil {
					return
				}
				if _, err = io.Copy(part, reader); err != nil {
					return
				}
			}
		}()

		return pr, mw.FormDataContentType(), nil
	}
	return r
}

// Do executes the request.
// Do executes the HTTP request, handles logging, and reads the response.
func (r *Request) Do(ctx context.Context) (*Response, error) {
	// 1. Resolve URL
	fullURL, err := r.resolveURL()
	if err != nil {
		return nil, err
	}

	// 2. Prepare Body
	var body io.Reader
	var contentType string
	if r.bodyProvider != nil {
		if body, contentType, err = r.bodyProvider(); err != nil {
			return nil, fmt.Errorf("reqx: build body: %w", err)
		}
	}

	// 3. Create Request
	req, err := http.NewRequestWithContext(ctx, r.method, fullURL, body)
	if err != nil {
		return nil, fmt.Errorf("reqx: create request: %w", err)
	}

	req.Header = r.headers
	if contentType != "" && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", contentType)
	}

	// 4. Capture request body for logging (skips streaming multipart to save memory)
	var reqBodyBytes []byte
	if r.client.Logger != nil && req.Body != nil && !strings.Contains(contentType, "multipart") {
		reqBodyBytes, _ = io.ReadAll(req.Body)
		req.Body = io.NopCloser(bytes.NewReader(reqBodyBytes)) // Restore body for execution
	}

	// 5. Execute Request
	start := time.Now()
	raw, err := r.client.HTTPClient.Do(req)

	if err != nil {
		if r.client.Logger != nil {
			r.client.Logger(LogEvent{Request: req, RequestBody: reqBodyBytes, Error: err, Duration: time.Since(start)})
		}
		return nil, fmt.Errorf("reqx: execute: %w", err)
	}
	defer raw.Body.Close()

	// 6. Read Response
	resBytes, err := io.ReadAll(raw.Body)
	if err != nil {
		if r.client.Logger != nil {
			r.client.Logger(LogEvent{Request: req, RequestBody: reqBodyBytes, Error: err, Duration: time.Since(start)})
		}
		return nil, fmt.Errorf("reqx: read response: %w", err)
	}

	res := &Response{
		StatusCode: raw.StatusCode,
		Headers:    raw.Header,
		Body:       resBytes,
		Raw:        raw,
	}

	// 7. Fire Success Log
	if r.client.Logger != nil {
		r.client.Logger(LogEvent{
			Request:     req,
			RequestBody: reqBodyBytes,
			Response:    res,
			Duration:    time.Since(start),
		})
	}

	// 8. Handle HTTP Errors (Status >= 400)
	if res.StatusCode >= 400 {
		return nil, &HTTPError{
			StatusCode: res.StatusCode,
			Status:     raw.Status,
			Headers:    raw.Header,
			Body:       resBytes,
			Response:   raw,
			Message:    string(resBytes),
		}
	}

	return res, nil
}

// resolveURL builds the final URL including BaseURL and query params.
func (r *Request) resolveURL() (string, error) {
	target, err := url.Parse(r.url)
	if err != nil {
		return "", err
	}
	if !target.IsAbs() && r.client.BaseURL != "" {
		base, _ := url.Parse(r.client.BaseURL)
		target = base.ResolveReference(target)
	}

	q := target.Query()
	for k, v := range r.queryParams {
		for _, val := range v {
			q.Add(k, val)
		}
	}
	target.RawQuery = q.Encode()

	return target.String(), nil
}

// Response wraps the HTTP response.
type Response struct {
	StatusCode int
	Headers    http.Header
	Body       []byte
	Raw        *http.Response
}

// Text returns the body as a string.
func (res *Response) Text() string { return string(res.Body) }

// JSON decodes the response body into a generic interface{} (any).
// Useful when you don't want to define a struct.
func (res *Response) JSON() (any, error) {
	if res == nil || len(res.Body) == 0 {
		return nil, errors.New("reqx: empty response body")
	}
	var data any
	err := json.Unmarshal(res.Body, &data)
	return data, err
}

// Decode unmarshals the JSON response body into the provided pointer.
func (res *Response) Decode(v any) error {
	if res == nil || len(res.Body) == 0 {
		return errors.New("reqx: empty response body")
	}
	return json.Unmarshal(res.Body, v)
}
