package deks

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brojyf/keysy/kms/internal/kek"
	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"
)

const internalKey = "internal-key"

var (
	testDEK = bytes.Repeat([]byte{0xD3}, kek.KeySize)
	testAAD = "org-1/secret-1"
)

type fixture struct {
	router *gin.Engine
	logs   *bytes.Buffer
}

func newFixture(t *testing.T, limiter *rate.Limiter) fixture {
	t.Helper()
	keyring, err := kek.New(bytes.Repeat([]byte{0xA1}, kek.KeySize))
	if err != nil {
		t.Fatalf("kek.New: %v", err)
	}
	if limiter == nil {
		limiter = rate.NewLimiter(UnwrapRate, UnwrapBurst)
	}
	logs := &bytes.Buffer{}
	h := Handler{Keyring: keyring, Limiter: limiter, Logger: slog.New(slog.NewJSONHandler(logs, nil)), Key: internalKey}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	v0 := router.Group("/v0", h.RequireKey)
	v0.POST("/wrap", h.Wrap)
	v0.POST("/unwrap", h.Unwrap)
	return fixture{router: router, logs: logs}
}

func (f fixture) post(path, key, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	if key != "" {
		request.Header.Set("X-Internal-Key", key)
	}
	request.Header.Set("X-Request-ID", "req-1")
	response := httptest.NewRecorder()
	f.router.ServeHTTP(response, request)
	return response
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func wrapBody(items ...[2]string) string {
	parts := make([]string, len(items))
	for i, item := range items {
		parts[i] = fmt.Sprintf(`{"dek":%q,"aad":%q}`, item[0], item[1])
	}
	return `{"items":[` + strings.Join(parts, ",") + `]}`
}

func unwrapBody(items ...[2]string) string {
	parts := make([]string, len(items))
	for i, item := range items {
		parts[i] = fmt.Sprintf(`{"wrapped_dek":%q,"aad":%q}`, item[0], item[1])
	}
	return `{"items":[` + strings.Join(parts, ",") + `]}`
}

type wrapResponse struct {
	Items []struct {
		WrappedDEK []byte `json:"wrapped_dek"`
	} `json:"items"`
}

type unwrapResponse struct {
	Items []struct {
		DEK   []byte `json:"dek"`
		Error *struct {
			Code string `json:"code"`
		} `json:"error"`
	} `json:"items"`
}

type errorResponse struct {
	Error struct {
		Code string `json:"code"`
	} `json:"error"`
}

func decode[T any](t *testing.T, response *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(response.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", response.Body.String(), err)
	}
	return v
}

func wantError(t *testing.T, response *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("status = %d, want %d; body %s", response.Code, status, response.Body.String())
	}
	if got := decode[errorResponse](t, response).Error.Code; got != code {
		t.Fatalf("code = %q, want %q", got, code)
	}
}

// wrap returns the wrapped DEKs for the given AADs, all for testDEK.
func (f fixture) wrap(t *testing.T, aads ...string) [][]byte {
	t.Helper()
	items := make([][2]string, len(aads))
	for i, aad := range aads {
		items[i] = [2]string{b64(testDEK), aad}
	}
	response := f.post("/v0/wrap", internalKey, wrapBody(items...))
	if response.Code != http.StatusOK {
		t.Fatalf("wrap status = %d; body %s", response.Code, response.Body.String())
	}
	got := decode[wrapResponse](t, response)
	out := make([][]byte, len(got.Items))
	for i, item := range got.Items {
		out[i] = item.WrappedDEK
	}
	return out
}

func TestUnwrapBurstFitsTheLargestRequest(t *testing.T) {
	if UnwrapBurst < MaxItems {
		t.Fatalf("UnwrapBurst %d < MaxItems %d: a full unwrap request could never pass", UnwrapBurst, MaxItems)
	}
}

func TestRequireKeyRejects(t *testing.T) {
	f := newFixture(t, nil)
	for _, path := range []string{"/v0/wrap", "/v0/unwrap"} {
		for _, key := range []string{"", "wrong"} {
			wantError(t, f.post(path, key, `{"items":[]}`), http.StatusUnauthorized, "UNAUTHORIZED")
		}
	}
}

func TestRequireKeyRejectsEverythingWhenKeyIsEmpty(t *testing.T) {
	h := Handler{Logger: slog.New(slog.DiscardHandler)}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/v0/wrap", h.RequireKey, h.Wrap)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/v0/wrap", strings.NewReader(`{}`)))
	wantError(t, response, http.StatusUnauthorized, "UNAUTHORIZED")
}

func TestWrapThenUnwrapReturnsTheDEKsInOrder(t *testing.T) {
	f := newFixture(t, nil)
	aads := []string{"org-1/secret-1", "org-1/secret-2", "org-1/secret-3"}
	wrapped := f.wrap(t, aads...)
	if len(wrapped) != len(aads) {
		t.Fatalf("got %d wrapped DEKs, want %d", len(wrapped), len(aads))
	}
	items := make([][2]string, len(aads))
	for i, w := range wrapped {
		if len(w) != kek.SealedDEKSize {
			t.Fatalf("wrapped DEK %d is %d bytes, want %d", i, len(w), kek.SealedDEKSize)
		}
		items[i] = [2]string{b64(w), aads[i]}
	}
	response := f.post("/v0/unwrap", internalKey, unwrapBody(items...))
	if response.Code != http.StatusOK {
		t.Fatalf("unwrap status = %d; body %s", response.Code, response.Body.String())
	}
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	for i, item := range decode[unwrapResponse](t, response).Items {
		if item.Error != nil || !bytes.Equal(item.DEK, testDEK) {
			t.Fatalf("item %d = %+v, want the DEK", i, item)
		}
	}
}

func TestWrapRejectsTheWholeBatch(t *testing.T) {
	f := newFixture(t, nil)
	tooMany := make([][2]string, MaxItems+1)
	for i := range tooMany {
		tooMany[i] = [2]string{b64(testDEK), testAAD}
	}
	cases := map[string]string{
		"not JSON":    `not json`,
		"no items":    `{"items":[]}`,
		"too many":    wrapBody(tooMany...),
		"not base64":  wrapBody([2]string{b64(testDEK), testAAD}, [2]string{"not base64!", testAAD}),
		"31-byte DEK": wrapBody([2]string{b64(testDEK), testAAD}, [2]string{b64(testDEK[:31]), testAAD}),
		"empty AAD":   wrapBody([2]string{b64(testDEK), testAAD}, [2]string{b64(testDEK), ""}),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			wantError(t, f.post("/v0/wrap", internalKey, body), http.StatusBadRequest, "INVALID_REQUEST")
		})
	}
}

func TestBodyOverTheCapIsRejected(t *testing.T) {
	f := newFixture(t, nil)
	body := `{"items":[{"dek":"` + strings.Repeat("A", MaxBodyBytes) + `","aad":"a"}]}`
	for _, path := range []string{"/v0/wrap", "/v0/unwrap"} {
		wantError(t, f.post(path, internalKey, body), http.StatusRequestEntityTooLarge, "BODY_TOO_LARGE")
	}
}

func TestBodyMustContainOneJSONValue(t *testing.T) {
	f := newFixture(t, nil)
	wrapped := b64(f.wrap(t, testAAD)[0])
	for path, body := range map[string]string{
		"/v0/wrap":   wrapBody([2]string{b64(testDEK), testAAD}),
		"/v0/unwrap": unwrapBody([2]string{wrapped, testAAD}),
	} {
		t.Run(path, func(t *testing.T) {
			wantError(t, f.post(path, internalKey, body+"x"), http.StatusBadRequest, "INVALID_REQUEST")
			if response := f.post(path, internalKey, body+" \n"); response.Code != http.StatusOK {
				t.Fatalf("trailing whitespace: status = %d, want 200", response.Code)
			}
		})
	}
}

func TestBodyPaddingOverTheCapIsRejected(t *testing.T) {
	f := newFixture(t, nil)
	body := wrapBody([2]string{b64(testDEK), testAAD}) + strings.Repeat(" ", MaxBodyBytes)
	wantError(t, f.post("/v0/wrap", internalKey, body), http.StatusRequestEntityTooLarge, "BODY_TOO_LARGE")
}

func TestUnwrapFailsOnlyTheBadItems(t *testing.T) {
	f := newFixture(t, nil)
	wrapped := f.wrap(t, testAAD)[0]
	tampered := bytes.Clone(wrapped)
	tampered[20] ^= 1
	response := f.post("/v0/unwrap", internalKey, unwrapBody(
		[2]string{b64(wrapped), testAAD},
		[2]string{b64(wrapped), "org-2/secret-1"},
		[2]string{b64(tampered), testAAD},
		[2]string{b64(wrapped[:kek.SealedDEKSize-1]), testAAD},
	))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d; body %s", response.Code, response.Body.String())
	}
	items := decode[unwrapResponse](t, response).Items
	if len(items) != 4 || items[0].Error != nil || !bytes.Equal(items[0].DEK, testDEK) {
		t.Fatalf("first item = %+v, want the DEK", items)
	}
	for i, item := range items[1:] {
		if item.Error == nil || item.Error.Code != "OPEN_FAILED" || item.DEK != nil {
			t.Fatalf("item %d = %+v, want OPEN_FAILED and no DEK", i+1, item)
		}
	}
	if !strings.Contains(f.logs.String(), `"level":"WARN","msg":"kms unwrap"`) || !strings.Contains(f.logs.String(), `"failed":3`) {
		t.Fatalf("logs = %s, want a WARN unwrap line with failed=3", f.logs.String())
	}
}

func TestUnwrapRejectsTheWholeBatch(t *testing.T) {
	f := newFixture(t, nil)
	wrapped := b64(f.wrap(t, testAAD)[0])
	cases := map[string]string{
		"no items":   `{"items":[]}`,
		"not base64": unwrapBody([2]string{wrapped, testAAD}, [2]string{"not base64!", testAAD}),
		"empty AAD":  unwrapBody([2]string{wrapped, testAAD}, [2]string{wrapped, ""}),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			wantError(t, f.post("/v0/unwrap", internalKey, body), http.StatusBadRequest, "INVALID_REQUEST")
		})
	}
}

func TestUnwrapRateLimitCountsDEKs(t *testing.T) {
	f := newFixture(t, rate.NewLimiter(rate.Every(time.Hour), 3))
	wrapped := b64(f.wrap(t, testAAD)[0])
	item := [2]string{wrapped, testAAD}

	// An invalid request spends no tokens.
	wantError(t, f.post("/v0/unwrap", internalKey, unwrapBody(item, [2]string{wrapped, ""})), http.StatusBadRequest, "INVALID_REQUEST")

	if response := f.post("/v0/unwrap", internalKey, unwrapBody(item, item)); response.Code != http.StatusOK {
		t.Fatalf("2 DEKs: status = %d, want 200", response.Code)
	}
	// One token is left, so two DEKs are refused as a whole, and the token stays.
	response := f.post("/v0/unwrap", internalKey, unwrapBody(item, item))
	wantError(t, response, http.StatusTooManyRequests, "RATE_LIMITED")
	if response.Header().Get("Retry-After") == "" {
		t.Fatal("429 without Retry-After")
	}
	if response := f.post("/v0/unwrap", internalKey, unwrapBody(item)); response.Code != http.StatusOK {
		t.Fatalf("1 DEK after a refused request: status = %d, want 200", response.Code)
	}
	// Wrap spends no tokens.
	f.wrap(t, testAAD, testAAD, testAAD, testAAD)
}

func TestConcurrentRateLimitRefusalsKeepTokens(t *testing.T) {
	f := newFixture(t, rate.NewLimiter(rate.Every(time.Hour), 3))
	item := [2]string{b64(f.wrap(t, testAAD)[0]), testAAD}
	if response := f.post("/v0/unwrap", internalKey, unwrapBody(item, item)); response.Code != http.StatusOK {
		t.Fatalf("2 DEKs: status = %d, want 200", response.Code)
	}
	for range 10 {
		var wg sync.WaitGroup
		responses := make([]*httptest.ResponseRecorder, 200)
		for i := range responses {
			wg.Add(1)
			go func() {
				defer wg.Done()
				responses[i] = f.post("/v0/unwrap", internalKey, unwrapBody(item, item))
			}()
		}
		wg.Wait()
		for _, response := range responses {
			wantError(t, response, http.StatusTooManyRequests, "RATE_LIMITED")
			seconds, err := strconv.Atoi(response.Header().Get("Retry-After"))
			if err != nil || seconds < 1 {
				t.Fatalf("Retry-After = %q, want a positive integer", response.Header().Get("Retry-After"))
			}
		}
	}
	if response := f.post("/v0/unwrap", internalKey, unwrapBody(item)); response.Code != http.StatusOK {
		t.Fatalf("1 DEK after refused requests: status = %d, want 200", response.Code)
	}
}

func TestLogsNeverHoldKeyMaterialOrAAD(t *testing.T) {
	f := newFixture(t, nil)
	wrapped := f.wrap(t, testAAD)[0]
	f.post("/v0/unwrap", internalKey, unwrapBody([2]string{b64(wrapped), testAAD}, [2]string{b64(wrapped), "org-2/secret-1"}))
	f.post("/v0/wrap", internalKey, wrapBody([2]string{b64(testDEK[:31]), testAAD}))
	logs := f.logs.String()
	for _, forbidden := range []string{b64(testDEK), b64(testDEK[:31]), b64(wrapped), testAAD, "org-2/secret-1", internalKey} {
		if strings.Contains(logs, forbidden) {
			t.Fatalf("logs contain %q: %s", forbidden, logs)
		}
	}
	if !strings.Contains(logs, `"request_id":"req-1"`) {
		t.Fatalf("logs = %s, want request_id", logs)
	}
}
