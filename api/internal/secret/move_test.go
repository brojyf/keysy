package secret

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type fakeMover struct {
	err     error
	called  bool
	request MoveRequest
}

func (f *fakeMover) Move(_ context.Context, callerID, orgID string, request MoveRequest) error {
	f.called, f.request = true, request
	if callerID != "user-1" || orgID != testOrgID {
		return errors.New("unexpected IDs")
	}
	return f.err
}

func serveMove(mover Mover, path, contentType, body string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/v0/orgs/:orgId/secrets/move", func(c *gin.Context) { c.Set("user_id", "user-1") }, Move(mover))
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	request.Header.Set("Content-Type", contentType)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

const (
	movePath = "/v0/orgs/" + testOrgID + "/secrets/move"
	moveBody = `{"keys":["OPENAI_API_KEY"],"folder":"production/api","toFolder":"production/worker"}`
)

func TestMoveSendsTheParsedRequest(t *testing.T) {
	mover := &fakeMover{}
	response := serveMove(mover, movePath, "application/json; charset=utf-8", moveBody)
	if response.Code != http.StatusNoContent || response.Body.Len() != 0 || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status = %d, body %s", response.Code, response.Body.String())
	}
	want := MoveRequest{Keys: []string{"OPENAI_API_KEY"}, Folder: "production/api", ToFolder: "production/worker"}
	if !reflect.DeepEqual(mover.request, want) {
		t.Fatalf("request = %+v", mover.request)
	}
}

func TestMoveRejectsInvalidRequests(t *testing.T) {
	body := func(keys, folder, toFolder string) string {
		return `{"keys":` + keys + `,"folder":"` + folder + `","toFolder":"` + toFolder + `"}`
	}
	many := `["K"` + strings.Repeat(`,"K"`, MaxChanges) + `]`
	for _, tc := range []struct {
		name, path, contentType, body, code string
		status                              int
	}{
		{"org ID", "/v0/orgs/nope/secrets/move", "application/json", moveBody, "INVALID_REQUEST", 400},
		{"query", movePath + "?x=1", "application/json", moveBody, "INVALID_REQUEST", 400},
		{"content type", movePath, "text/plain", moveBody, "UNSUPPORTED_MEDIA_TYPE", 415},
		{"too large", movePath, "application/json", body(`["`+strings.Repeat("A", MaxBodyBytes)+`"]`, "a", "b"), "INVALID_REQUEST", 413},
		{"not json", movePath, "application/json", `{`, "INVALID_REQUEST", 400},
		{"unknown field", movePath, "application/json", `{"keys":["A"],"folder":"a","toFolder":"b","x":1}`, "INVALID_REQUEST", 400},
		{"trailing data", movePath, "application/json", moveBody + ` {}`, "INVALID_REQUEST", 400},
		{"bad folder", movePath, "application/json", body(`["A"]`, "/a", "b"), "INVALID_FOLDER_PATH", 400},
		{"bad target", movePath, "application/json", body(`["A"]`, "a", "B"), "INVALID_FOLDER_PATH", 400},
		{"missing target", movePath, "application/json", `{"keys":["A"],"folder":"a"}`, "INVALID_FOLDER_PATH", 400},
		{"long target", movePath, "application/json", body(`["A"]`, "a", strings.Repeat(strings.Repeat("a", 64)+"/", 8)+"a"), "INVALID_FOLDER_PATH", 400},
		{"no keys", movePath, "application/json", body(`[]`, "a", "b"), "INVALID_REQUEST", 400},
		{"too many keys", movePath, "application/json", body(many, "a", "b"), "INVALID_REQUEST", 400},
		{"bad key", movePath, "application/json", body(`["a"]`, "a", "b"), "INVALID_SECRET_KEY", 400},
		{"duplicate key", movePath, "application/json", body(`["A","A"]`, "a", "b"), "INVALID_REQUEST", 400},
		{"same folder", movePath, "application/json", body(`["A"]`, "a", "a"), "INVALID_REQUEST", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mover := &fakeMover{}
			response := serveMove(mover, tc.path, tc.contentType, tc.body)
			if response.Code != tc.status || errorCode(t, response) != tc.code {
				t.Fatalf("status = %d, body %s", response.Code, response.Body.String())
			}
			if mover.called {
				t.Fatal("the store was called")
			}
		})
	}
}

func TestMoveMapsStoreErrors(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{ErrOrgNotFound, 404, "ORG_NOT_FOUND"},
		{ErrForbidden, 403, "SECRETS_FORBIDDEN"},
		{ErrSecretNotFound, 409, "SECRET_NOT_FOUND"},
		{ErrFolderNotFound, 409, "FOLDER_NOT_FOUND"},
		{keyClashError{[]string{"A", "B"}}, 409, "SECRET_KEY_EXISTS"},
		{ErrFolderHasChildren, 409, "FOLDER_HAS_SUBFOLDERS"},
		{ErrParentHasSecrets, 409, "PARENT_HAS_SECRETS"},
		{errors.New("database down"), 500, "INTERNAL_ERROR"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			response := serveMove(&fakeMover{err: tc.err}, movePath, "application/json", moveBody)
			if response.Code != tc.status || errorCode(t, response) != tc.code {
				t.Fatalf("status = %d, body %s", response.Code, response.Body.String())
			}
		})
	}
}

func TestMoveNamesTheClashingKeys(t *testing.T) {
	response := serveMove(&fakeMover{err: keyClashError{[]string{"A", "B"}}}, movePath, "application/json", moveBody)
	var body struct {
		Error struct{ Message string } `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Message != "The target folder already has these keys: A, B." {
		t.Fatalf("message = %q", body.Error.Message)
	}
}
