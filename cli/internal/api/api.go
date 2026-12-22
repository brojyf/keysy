// Package api calls the Keysy API.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/brojyf/keysy/cli/internal/credential"
)

// maxResponseBytes fits a folder with many large secrets.
const maxResponseBytes = 64 << 20

// Error is a failure that the API reported.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

// IsCode reports whether err is an API error with this code.
func IsCode(err error, code string) bool {
	var apiErr *Error
	return errors.As(err, &apiErr) && apiErr.Code == code
}

// ParseOrigin accepts an HTTPS origin, or HTTP on localhost, because requests carry the token.
func ParseOrigin(value string) (string, error) {
	u, err := url.Parse(value)
	if err != nil || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" ||
		u.Scheme != "https" && !(u.Scheme == "http" && u.Hostname() == "localhost") {
		return "", fmt.Errorf("%q must be an HTTPS origin, or HTTP on localhost", value)
	}
	return u.Scheme + "://" + u.Host, nil
}

type Client struct {
	Origin    string // From ParseOrigin.
	Token     string // Empty before sign-in.
	UserAgent string
}

var httpClient = &http.Client{
	Timeout: 30 * time.Second,
	// The API never redirects. Following a redirect could send a code or token elsewhere.
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// ExchangeCode returns a new token. The API returns CLI_CODE_WRONG when the user can try another code.
func (c Client) ExchangeCode(ctx context.Context, verifier, code, deviceName string) (string, error) {
	var result struct{ Token string }
	err := c.do(ctx, http.MethodPost, "/v0/cli/token", map[string]string{
		"codeVerifier": verifier, "code": code, "deviceName": deviceName,
	}, &result)
	if err == nil && result.Token == "" {
		err = errors.New("the Keysy API returned no token")
	}
	return result.Token, err
}

// RevokeToken makes the client's token stop working.
func (c Client) RevokeToken(ctx context.Context) error {
	return c.do(ctx, http.MethodDelete, "/v0/cli/token", nil, nil)
}

// Email returns the email address of the signed-in user.
func (c Client) Email(ctx context.Context) (string, error) {
	var me struct{ Email string }
	err := c.do(ctx, http.MethodGet, "/v0/me", nil, &me)
	return me.Email, err
}

type Org struct{ ID, Name string }

// Orgs returns the organizations of the signed-in user.
func (c Client) Orgs(ctx context.Context) ([]Org, error) {
	var orgs []Org
	err := c.do(ctx, http.MethodGet, "/v0/orgs", nil, &orgs)
	return orgs, err
}

// Folders returns the paths of the folders that hold secrets.
func (c Client) Folders(ctx context.Context, orgID string) ([]string, error) {
	var folders []struct{ Folder string }
	if err := c.do(ctx, http.MethodGet, "/v0/orgs/"+url.PathEscape(orgID)+"/secrets", nil, &folders); err != nil {
		return nil, err
	}
	paths := make([]string, len(folders))
	for i, folder := range folders {
		paths[i] = folder.Folder
	}
	return paths, nil
}

// Secrets returns all values of a folder by key.
func (c Client) Secrets(ctx context.Context, orgID, folder string) (map[string]string, error) {
	var result struct{ Values map[string]string }
	err := c.do(ctx, http.MethodGet, "/v0/orgs/"+url.PathEscape(orgID)+"/secrets/values?folder="+url.QueryEscape(folder), nil, &result)
	if err == nil && len(result.Values) == 0 {
		err = errors.New("the Keysy API returned no secrets")
	}
	return result.Values, err
}

// do sends body as JSON and decodes the response into result. Both can be nil.
func (c Client) do(ctx context.Context, method, path string, body, result any) error {
	var reader io.Reader
	if body != nil {
		content, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(content)
	}
	request, err := http.NewRequestWithContext(ctx, method, c.Origin+path, reader)
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", c.UserAgent)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		request.Header.Set("Authorization", "Bearer "+c.Token)
	}
	response, err := httpClient.Do(request)
	if err != nil {
		return fmt.Errorf("could not reach Keysy: %w", err)
	}
	defer response.Body.Close()
	content, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return fmt.Errorf("could not read the Keysy response: %w", err)
	}
	if len(content) > maxResponseBytes {
		return errors.New("the Keysy response is too large")
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return responseError(response.StatusCode, content)
	}
	if result == nil {
		return nil
	}
	if err := json.Unmarshal(content, result); err != nil {
		return fmt.Errorf("the Keysy API returned an invalid response: %w", err)
	}
	return nil
}

func responseError(status int, content []byte) error {
	if status == http.StatusUnauthorized {
		return fmt.Errorf("your sign-in has expired or was revoked: %w", credential.ErrNotSignedIn)
	}
	var body struct {
		Error struct{ Code, Message string }
	}
	// A proxy can return a body that is not JSON.
	if json.Unmarshal(content, &body) != nil || body.Error.Message == "" {
		return &Error{Status: status, Message: fmt.Sprintf("the Keysy API returned HTTP %d", status)}
	}
	return &Error{Status: status, Code: body.Error.Code, Message: body.Error.Message}
}
