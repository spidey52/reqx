package reqx

import (
	"fmt"
	"net/http"
	"net/url"
)

// SetProxy configures the client to route all requests through the provided proxy URL.
func (c *Client) SetProxy(proxyURL string) error {
	if proxyURL == "" {
		return nil
	}

	pURL, err := url.Parse(proxyURL)
	if err != nil {
		return fmt.Errorf("reqx: invalid proxy URL: %w", err)
	}

	// Get the existing transport, or create a copy of the default one
	transport, ok := c.HTTPClient.Transport.(*http.Transport)
	if !ok || transport == nil {
		transport = http.DefaultTransport.(*http.Transport).Clone()
		c.HTTPClient.Transport = transport
	}

	// Set the proxy
	transport.Proxy = http.ProxyURL(pURL)
	return nil
}
