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

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

const WrappedDEKSize = 60

const DEKSize = 32

type WrapItem struct {
	DEK []byte `json:"dek"`
	AAD string `json:"aad"`
}

type Client struct {
	URL     string
	Key     string
	HTTP    *http.Client
	Timeout time.Duration
}

var noRedirects = &http.Client{Transport: otelhttp.NewTransport(http.DefaultTransport), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (c Client) Wrap(ctx context.Context, requestID string, items []WrapItem) ([][]byte, error) {
	response, cancel, err := c.post(ctx, requestID, "/v0/wrap", struct {
		Items []WrapItem `json:"items"`
	}{items})
	if err != nil {
		return nil, err
	}
	defer cancel()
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

func (c Client) post(ctx context.Context, requestID, path string, body any) (*http.Response, context.CancelFunc, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, nil, err
	}
	timeout := c.Timeout
	if timeout == 0 {
		timeout = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL+path, bytes.NewReader(payload))
	if err != nil {
		cancel()
		return nil, nil, err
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
		cancel()
		return nil, nil, err
	}
	return response, cancel, nil
}
