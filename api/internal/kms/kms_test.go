package kms

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWrapSendsItemsAndReturnsWrappedDEKsInOrder(t *testing.T) {
	first, second := bytes.Repeat([]byte{1}, 60), bytes.Repeat([]byte{2}, 60)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v0/wrap" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("X-Internal-Key") != "key" || r.Header.Get("X-Request-ID") != "req-1" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("headers = %v", r.Header)
		}
		var body struct {
			Items []WrapItem `json:"items"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if len(body.Items) != 2 || !bytes.Equal(body.Items[0].DEK, []byte{1}) || body.Items[1].AAD != "org/b" {
			t.Errorf("items = %+v", body.Items)
		}
		_, _ = io.WriteString(w, `{"items":[{"wrapped_dek":"`+base64.StdEncoding.EncodeToString(first)+`"},{"wrapped_dek":"`+base64.StdEncoding.EncodeToString(second)+`"}]}`)
	}))
	defer server.Close()
	got, err := Client{URL: server.URL, Key: "key"}.Wrap(context.Background(), "req-1", []WrapItem{{DEK: []byte{1}, AAD: "org/a"}, {DEK: []byte{2}, AAD: "org/b"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !bytes.Equal(got[0], first) || !bytes.Equal(got[1], second) {
		t.Fatalf("wrapped = %v", got)
	}
}

func TestWrapFails(t *testing.T) {
	items := []WrapItem{{DEK: []byte{1}, AAD: "org/a"}}
	for name, body := range map[string]string{
		"status":         "",
		"count mismatch": `{"items":[]}`,
		"short item":     `{"items":[{"wrapped_dek":"` + base64.StdEncoding.EncodeToString(make([]byte, 59)) + `"}]}`,
		"long item":      `{"items":[{"wrapped_dek":"` + base64.StdEncoding.EncodeToString(make([]byte, 61)) + `"}]}`,
		"trailing data":  `{"items":[{"wrapped_dek":"` + base64.StdEncoding.EncodeToString(make([]byte, 60)) + `"}]} {}`,
		"invalid json":   `{`,
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if body == "" {
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				_, _ = io.WriteString(w, body)
			}))
			defer server.Close()
			if _, err := (Client{URL: server.URL, Key: "key"}).Wrap(context.Background(), "req-1", items); err == nil {
				t.Fatal("Wrap succeeded")
			}
		})
	}
}

func TestWrapDoesNotFollowRedirects(t *testing.T) {
	leaked := false
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { leaked = true }))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/v0/wrap", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	if _, err := (Client{URL: server.URL, Key: "key"}).Wrap(context.Background(), "req-1", []WrapItem{{DEK: []byte{1}, AAD: "a"}}); err == nil || !strings.Contains(err.Error(), "307") {
		t.Fatalf("err = %v", err)
	}
	if leaked {
		t.Fatal("the redirect was followed")
	}
}

func TestWrapStopsAtTheTimeout(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer server.Close()
	defer close(release)
	start := time.Now()
	_, err := Client{URL: server.URL, Key: "key", Timeout: 50 * time.Millisecond}.Wrap(context.Background(), "req-1", []WrapItem{{DEK: []byte{1}, AAD: "a"}})
	if err == nil || time.Since(start) > 2*time.Second {
		t.Fatalf("err = %v after %v", err, time.Since(start))
	}
}
