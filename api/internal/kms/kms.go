// Package kms calls the kms service, which wraps DEKs with the KEK.
// api generates every DEK; kms never sees a secret value.
package kms

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// WrappedDEKSize is the 12-byte nonce, 32-byte DEK, and 16-byte GCM tag.
const WrappedDEKSize = 60

// WrapItem is one DEK to wrap. AAD is org_id + "/" + secret id.
type WrapItem struct {
	DEK []byte `json:"dek"`
	AAD string `json:"aad"`
}

type Client struct {
	URL  string
	Key  string
	HTTP *http.Client
	// Timeout is derived from the request context, so the upstream deadline still applies. Zero means 5 s.
	Timeout time.Duration
}

// noRedirects never follows a redirect: Go would send X-Internal-Key to the redirect target.
var noRedirects = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// Wrap sends all items in one request and returns the wrapped DEKs in the same order.
func (c Client) Wrap(ctx context.Context, requestID string, items []WrapItem) ([][]byte, error) {
	body, err := json.Marshal(struct {
		Items []WrapItem `json:"items"`
	}{items})
	if err != nil {
		return nil, err
	}
	timeout := c.Timeout
	if timeout == 0 {
		timeout = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL+"/v0/wrap", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Internal-Key", c.Key)
	request.Header.Set("X-Request-ID", requestID)
	client := c.HTTP
	if client == nil {
		client = noRedirects
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("kms wrap returned status %d", response.StatusCode)
	}
	var result struct {
		Items []struct {
			WrappedDEK []byte `json:"wrapped_dek"`
		} `json:"items"`
	}
	decoder := json.NewDecoder(response.Body)
	if err := decoder.Decode(&result); err != nil {
		return nil, err
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return nil, errors.New("kms wrap returned trailing data")
	}
	if len(result.Items) != len(items) {
		return nil, fmt.Errorf("kms wrap returned %d items for %d", len(result.Items), len(items))
	}
	wrapped := make([][]byte, len(items))
	for i, item := range result.Items {
		if len(item.WrappedDEK) != WrappedDEKSize {
			return nil, fmt.Errorf("kms wrap returned an invalid item length %d at %d", len(item.WrappedDEK), i)
		}
		wrapped[i] = item.WrappedDEK
	}
	return wrapped, nil
}
