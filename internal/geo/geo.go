// Package geo resolves an IP address to coordinates via ipapi.co.
package geo

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

type Result struct {
	IP        string   `json:"ip"`
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}

type Client struct {
	BaseURL string
	HTTP    *http.Client
}

func New() *Client {
	return &Client{BaseURL: "https://ipapi.co", HTTP: &http.Client{Timeout: 5 * time.Second}}
}

// Lookup returns the location of ip. Loopback addresses look up the server's own IP,
// matching the original behavior. Any failure returns an error; callers treat it as "unknown".
func (c *Client) Lookup(ctx context.Context, ip string) (*Result, error) {
	if ip == "::1" || ip == "127.0.0.1" {
		ip = ""
	}
	endpoint := c.BaseURL + "/json/"
	if ip != "" {
		endpoint = c.BaseURL + "/" + url.PathEscape(ip) + "/json/"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "links-shortener")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ipapi: status %d", res.StatusCode)
	}
	var r Result
	if err := json.NewDecoder(res.Body).Decode(&r); err != nil {
		return nil, err
	}
	if r.IP == "" || r.Latitude == nil || r.Longitude == nil {
		return nil, fmt.Errorf("ipapi: incomplete response")
	}
	return &r, nil
}
