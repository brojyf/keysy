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

const maxResponseBytes = 64 << 20

func ParseOrigin(value string) (string, error) {
	u, err := url.Parse(value)
	if err != nil || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" ||
		u.Scheme != "https" && !(u.Scheme == "http" && u.Hostname() == "localhost") {
		return "", fmt.Errorf("%q must be an HTTPS origin, or HTTP on localhost", value)
	}
	return u.Scheme + "://" + u.Host, nil
}

type Client struct {
	Origin     string
	AuthOrigin string
	Token      string
	UserAgent  string
}

type Session struct {
	AccessToken  string
	RefreshToken string
	ExpiresIn    int
}

var httpClient = &http.Client{
	Timeout:       30 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (c Client) ExchangeCode(ctx context.Context, verifier, code string) (Session, error) {
	return c.session(ctx, "/v0/auth/cli/token", map[string]string{"codeVerifier": verifier, "code": code})
}

func (c Client) Refresh(ctx context.Context, refreshToken string) (Session, error) {
	return c.session(ctx, "/v0/auth/cli/refresh", map[string]string{"refreshToken": refreshToken})
}

func (c Client) session(ctx context.Context, path string, body any) (Session, error) {
	var result Session
	err := c.do(ctx, http.MethodPost, c.AuthOrigin+path, "", body, &result)
	if err == nil && (result.AccessToken == "" || result.RefreshToken == "" || result.ExpiresIn <= 0) {
		err = errors.New("Keysy returned an incomplete session")
	}
	return result, err
}

func (c Client) Logout(ctx context.Context, refreshToken string) error {
	return c.do(ctx, http.MethodPost, c.AuthOrigin+"/v0/auth/cli/logout", "", map[string]string{"refreshToken": refreshToken}, nil)
}

func (c Client) Email(ctx context.Context) (string, error) {
	var me struct{ Email string }
	err := c.do(ctx, http.MethodGet, c.Origin+"/v0/me", c.Token, nil, &me)
	return me.Email, err
}

type Org struct{ ID, Name string }

func (c Client) Orgs(ctx context.Context) ([]Org, error) {
	var orgs []Org
	err := c.do(ctx, http.MethodGet, c.Origin+"/v0/orgs", c.Token, nil, &orgs)
	return orgs, err
}

type Service struct {
	ID, Name string
	CanRead  bool
}

func (c Client) Services(ctx context.Context, orgID string) ([]Service, error) {
	var services []Service
	err := c.do(ctx, http.MethodGet, c.Origin+"/v0/orgs/"+url.PathEscape(orgID)+"/services", c.Token, nil, &services)
	return services, err
}

func (c Client) SecretValues(ctx context.Context, orgID, serviceID string) (map[string]string, error) {
	var result struct{ Values map[string]string }
	err := c.do(ctx, http.MethodGet, c.Origin+"/v0/orgs/"+url.PathEscape(orgID)+"/secret-values?serviceId="+url.QueryEscape(serviceID), c.Token, nil, &result)
	if err == nil && len(result.Values) == 0 {
		err = errors.New("this service has no secrets; add one in the dashboard")
	}
	return result.Values, err
}

func (c Client) do(ctx context.Context, method, url, token string, body, result any) error {
	var reader io.Reader
	if body != nil {
		content, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(content)
	}
	request, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", c.UserAgent)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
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
		Error struct{ Message string }
	}
	if json.Unmarshal(content, &body) != nil || body.Error.Message == "" {
		return fmt.Errorf("the Keysy API returned HTTP %d", status)
	}
	return errors.New(body.Error.Message)
}
