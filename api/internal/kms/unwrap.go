package kms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
)

// UnwrapItem identifies a wrapped DEK and its associated data.
type UnwrapItem struct {
	WrappedDEK []byte `json:"wrapped_dek"`
	AAD        string `json:"aad"`
}

// ErrOpenFailed means KMS could not open an item.
var ErrOpenFailed = errors.New("kms could not open item")

// RateLimitError carries the retry delay in seconds.
type RateLimitError struct{ RetryAfter int }

func (e *RateLimitError) Error() string { return "kms rate limited" }

// Unwrap returns DEKs in request order.
func (c Client) Unwrap(ctx context.Context, requestID string, items []UnwrapItem) ([][]byte, error) {
	resp, cancel, err := c.post(ctx, requestID, "/v0/unwrap", struct {
		Items []UnwrapItem `json:"items"`
	}{items})
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		n, err := strconv.Atoi(resp.Header.Get("Retry-After"))
		if err != nil || n < 0 {
			n = 0
		}
		return nil, &RateLimitError{RetryAfter: n}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("kms unwrap returned status %d", resp.StatusCode)
	}
	var result struct {
		Items []struct {
			DEK   []byte `json:"dek"`
			Error *struct {
				Code string `json:"code"`
			} `json:"error"`
		} `json:"items"`
	}
	success := false
	defer func() {
		if !success {
			for _, item := range result.Items {
				clear(item.DEK)
			}
		}
	}()
	dec := json.NewDecoder(resp.Body)
	if err := dec.Decode(&result); err != nil {
		return nil, err
	}
	if dec.Decode(&struct{}{}) != io.EOF {
		return nil, errors.New("kms unwrap returned trailing data")
	}
	if len(result.Items) != len(items) {
		return nil, fmt.Errorf("kms unwrap returned %d items for %d", len(result.Items), len(items))
	}
	deks := make([][]byte, len(items))
	for i, item := range result.Items {
		if item.Error != nil {
			if item.Error.Code == "OPEN_FAILED" {
				return nil, ErrOpenFailed
			}
			return nil, errors.New("kms unwrap returned item error")
		}
		if len(item.DEK) != DEKSize {
			return nil, errors.New("kms unwrap returned invalid DEK length")
		}
		deks[i] = item.DEK
	}
	success = true
	return deks, nil
}
