package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// ControlClient talks to a running Nero Sandbox HTTP Control API (/api/v1/*).
type ControlClient struct {
	BaseURL   string
	AuthToken string
	HTTP      *http.Client
}

// NewControlClient creates a local or remote Control API client.
func NewControlClient(baseURL string) *ControlClient {
	return NewControlClientWithToken(baseURL, os.Getenv("NERO_AUTH_TOKEN"))
}

// NewControlClientWithToken creates a Control API client with an explicit optional auth token.
func NewControlClientWithToken(baseURL, authToken string) *ControlClient {
	return &ControlClient{
		BaseURL:   strings.TrimRight(baseURL, "/"),
		AuthToken: strings.TrimSpace(authToken),
		HTTP:      &http.Client{Timeout: 40 * time.Second},
	}
}

func (c *ControlClient) DoJSON(ctx context.Context, method, path string, body any) (map[string]any, error) {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, r)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.AuthToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.AuthToken)
		req.Header.Set("X-Nero-Token", c.AuthToken)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, err
	}
	var parsed any
	_ = json.Unmarshal(raw, &parsed)

	if resp.StatusCode >= 400 {
		if m, ok := parsed.(map[string]any); ok {
			if eMsg, ok := m["error"].(string); ok && eMsg != "" {
				return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, eMsg)
			}
		}
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	if m, ok := parsed.(map[string]any); ok {
		return m, nil
	}
	return map[string]any{"result": parsed}, nil
}

func buildQuery(params map[string]string) string {
	v := url.Values{}
	for k, val := range params {
		if val != "" {
			v.Set(k, val)
		}
	}
	enc := v.Encode()
	if enc == "" {
		return ""
	}
	return "?" + enc
}
