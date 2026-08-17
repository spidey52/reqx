package reqx

import (
	"encoding/json"
	"io"
	"os"
	"strings"
	"time"
)

// EnableJSONLog turns on structured JSON logging.
func (c *Client) EnableJSONLog(out io.Writer) {
	if out == nil {
		out = os.Stdout
	}

	c.Logger = func(e LogEvent) {
		entry := map[string]any{
			"timestamp":   time.Now().Format(time.RFC3339Nano),
			"method":      e.Request.Method,
			"url":         e.Request.URL.String(),
			"ip":          e.RemoteAddr,
			"duration_ms": e.Duration.Milliseconds(),
		}

		// Flatten params and headers so they aren't arrays
		if len(e.Request.URL.Query()) > 0 {
			entry["req_params"] = flatten(e.Request.URL.Query())
		}
		if len(e.Request.Header) > 0 {
			entry["req_headers"] = flatten(e.Request.Header)
		}

		if len(e.RequestBody) > 0 {
			ct := e.Request.Header.Get("Content-Type")
			entry["req_body"] = parseBodyForLog(e.RequestBody, ct)
		}

		if e.Error != nil {
			entry["error"] = e.Error.Error()
		}

		if e.Response != nil {
			entry["status_code"] = e.Response.StatusCode
			if len(e.Response.Headers) > 0 {
				entry["res_headers"] = flatten(e.Response.Headers)
			}
			if len(e.Response.Body) > 0 {
				ct := e.Response.Headers.Get("Content-Type")
				entry["res_body"] = parseBodyForLog(e.Response.Body, ct)
			}
		}

		// Marshal and print (change to json.MarshalIndent if you want it pretty-printed)
		b, err := json.Marshal(entry)
		if err == nil {
			out.Write(append(b, '\n'))
		}
	}
}

// flatten converts map[string][]string into map[string]string for cleaner logs.
func flatten(m map[string][]string) map[string]string {
	flat := make(map[string]string, len(m))
	for k, v := range m {
		if len(v) > 0 {
			flat[k] = strings.Join(v, ", ") // standard HTTP way to fold multiple values
		}
	}
	return flat
}

// parseBodyForLog ensures JSON is nested natively, text is a string, and binary is skipped.
func parseBodyForLog(body []byte, contentType string) any {
	ct := strings.ToLower(contentType)

	// 1. If it claims to be JSON, try to nest it.
	if strings.Contains(ct, "json") {
		var j any
		if err := json.Unmarshal(body, &j); err == nil {
			return j // Returns as a native JSON object/array
		}
	}

	// 2. If it's text (or if JSON parsing failed above), return as a string.
	if strings.Contains(ct, "text") || strings.Contains(ct, "xml") || strings.Contains(ct, "form") || ct == "" {
		return string(body)
	}

	// 3. For images, PDFs, etc., do not corrupt the log
	return "[binary data omitted]"
}
