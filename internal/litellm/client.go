// Package litellm is a small client for the LiteLLM Proxy admin API.
package litellm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ErrKeyNotFound means no virtual key has the requested name.
var ErrKeyNotFound = errors.New("key not found")

// APIError is a non-2xx response from the gateway.
type APIError struct {
	URL     string // gateway base URL
	Status  int
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("gateway at %s returned %d: %s", e.URL, e.Status, e.Message)
}

// Client calls the admin API with the master key.
type Client struct {
	baseURL   string
	masterKey string
	http      *http.Client
}

func New(baseURL, masterKey string) *Client {
	return &Client{
		baseURL:   strings.TrimRight(baseURL, "/"),
		masterKey: masterKey,
		http:      &http.Client{Timeout: 30 * time.Second},
	}
}

// KeyRequest describes a virtual key to create.
type KeyRequest struct {
	Name   string
	Models []string
	Budget float64 // USD per Period
	Period string  // LiteLLM duration, such as "1d" or "1mo"
}

// CreateKey creates a virtual key and returns its secret, which LiteLLM never
// shows again.
func (c *Client) CreateKey(ctx context.Context, r KeyRequest) (string, error) {
	// LiteLLM reads an empty list as "all models".
	if len(r.Models) == 0 {
		return "", errors.New("at least one model is required")
	}
	body := map[string]any{
		"key_alias":       r.Name,
		"models":          r.Models,
		"max_budget":      r.Budget,
		"budget_duration": r.Period,
		// Model calls only, no admin routes.
		"key_type": "llm_api",
	}
	var out struct {
		Key string `json:"key"`
	}
	if err := c.do(ctx, http.MethodPost, "/key/generate", body, &out); err != nil {
		return "", err
	}
	if out.Key == "" {
		return "", errors.New("gateway response contained no key")
	}
	return out.Key, nil
}

// KeySpend is a key's usage. Spend covers the current budget period only.
type KeySpend struct {
	Name          string     `json:"key_alias"`
	Models        []string   `json:"models"`
	Spend         float64    `json:"spend"`
	TotalSpend    float64    `json:"total_spend"`
	MaxBudget     *float64   `json:"max_budget"` // nil means unlimited
	Period        string     `json:"budget_duration"`
	BudgetResetAt *time.Time `json:"budget_reset_at"`
}

// SpendByName looks a key up by name, so callers never need its secret.
func (c *Client) SpendByName(ctx context.Context, name string) (*KeySpend, error) {
	q := url.Values{"key_alias": {name}, "return_full_object": {"true"}}
	var out struct {
		Keys []KeySpend `json:"keys"`
	}
	if err := c.do(ctx, http.MethodGet, "/key/list?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	for i := range out.Keys {
		if out.Keys[i].Name == name {
			return &out.Keys[i], nil
		}
	}
	return nil, fmt.Errorf("%w: %q", ErrKeyNotFound, name)
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.masterKey)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return c.apiError(resp)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decode gateway response: %w", err)
	}
	return nil
}

func (c *Client) apiError(resp *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	msg := strings.TrimSpace(string(raw))
	if json.Unmarshal(raw, &e) == nil && e.Error.Message != "" {
		msg = e.Error.Message
	}
	return &APIError{URL: c.baseURL, Status: resp.StatusCode, Message: msg}
}
