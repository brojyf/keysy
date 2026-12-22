package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRedirectIsNotFollowed(t *testing.T) {
	followed := false
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed = true }))
	defer target.Close()
	server := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusTemporaryRedirect))
	defer server.Close()
	if _, err := (Client{Origin: server.URL}).ExchangeCode(context.Background(), "verifier", "code", "laptop"); err == nil || followed {
		t.Fatalf("err = %v, followed = %v; want an error and no second request", err, followed)
	}
}
