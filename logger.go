package reqx

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// LogEntry is the raw, structured map containing all HTTP request/response data.
// Returning a map gives the user total flexibility to format it, mask fields,
// or pass it into modern loggers like slog or zap without JSON-escaping issues.
type LogEntry map[string]any

// SetLogHandler registers a custom hook and turns logging ON globally.
func (c *Client) SetLogHandler(handler func(entry LogEntry)) {
	if handler != nil {
		c.LogHandler = handler
	}
	c.LogEnabled = true
}

// EnableLog simply flips the global logging switch ON.
// If no custom LogHandler was set, it defaults to printing JSON to os.Stdout.
func (c *Client) EnableLog() {
	c.LogEnabled = true
}

// DisableLog turns off global logging entirely.
func (c *Client) DisableLog() {
	c.LogEnabled = false
}

// fireLog extracts the HTTP data, structures it into a map, and hands it to the user's hook.
func (r *Request) fireLog(req *http.Request, reqBody []byte, res *Response, err error, d time.Duration) {
	if !r.logEnabled || r.client.LogHandler == nil {
		return
	}

	entry := LogEntry{
		"timestamp":   time.Now().Format(time.RFC3339Nano),
		"method":      req.Method,
		"url":         req.URL.String(),
		"duration_ms": d.Milliseconds(),
	}

	// Flatten params and headers so they aren't messy arrays
	if len(req.URL.Query()) > 0 {
		entry["req_params"] = flatten(req.URL.Query())
	}
	if len(req.Header) > 0 {
		entry["req_headers"] = flatten(req.Header)
	}

	if len(reqBody) > 0 {
		ct := req.Header.Get("Content-Type")
		entry["req_body"] = parseBodyForLog(reqBody, ct)
	}

	if err != nil {
		entry["error"] = err.Error()
	}

	if res != nil && res.Raw != nil {
		entry["status_code"] = res.StatusCode
		if len(res.Headers) > 0 {
			entry["res_headers"] = flatten(res.Headers)
		}
		if len(res.Body) > 0 {
			ct := res.Headers.Get("Content-Type")
			entry["res_body"] = parseBodyForLog(res.Body, ct)
		}
	}

	// Hand the pure, structured map straight to the user!
	r.client.LogHandler(entry)
}

// flatten converts map[string][]string into map[string]string for cleaner logs.
func flatten(m map[string][]string) map[string]string {
	flat := make(map[string]string, len(m))
	for k, v := range m {
		if len(v) > 0 {
			flat[k] = strings.Join(v, ", ")
		}
	}
	return flat
}

// parseBodyForLog ensures JSON is nested natively, text is a string, and binary is safely omitted.
func parseBodyForLog(body []byte, contentType string) any {
	ct := strings.ToLower(contentType)

	// 1. If it claims to be JSON, try to nest it cleanly.
	if strings.Contains(ct, "json") {
		var j any
		if err := json.Unmarshal(body, &j); err == nil {
			return j // Returns as a native JSON object/array
		}
	}

	// 2. If it's readable text, return as a string.
	if strings.Contains(ct, "text") || strings.Contains(ct, "xml") || strings.Contains(ct, "form") || ct == "" {
		return string(body)
	}

	// 3. For images, PDFs, files, etc., do not corrupt the terminal or logger.
	return "[binary data omitted]"
}
