package router

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestEveryDatabaseFailureLogsItsCause(t *testing.T) {
	const id = "10000000-0000-0000-0000-000000000001"
	bodies := map[string]string{
		"PATCH /v0/me":          `{"displayName":"Sam"}`,
		"POST /v0/orgs":         `{"name":"Acme"}`,
		"PATCH /v0/orgs/:orgId": `{"name":"Acme"}`,
		"PATCH /v0/orgs/:orgId/invitations/:invitationId": `{"role":"admin"}`,
		"PATCH /v0/orgs/:orgId/members/:userId":           `{"role":"admin"}`,
		"PATCH /v0/orgs/:orgId/secrets":                   `{"folder":"app","changes":[{"key":"A","value":"v"}]}`,
		"POST /v0/orgs/:orgId/invitations":                `{"email":"private@example.com","role":"admin"}`,
		"POST /v0/orgs/:orgId/secrets/move":               `{"keys":["A"],"folder":"app","toFolder":"other"}`,
		"POST /v0/orgs/:orgId/transfer-ownership":         `{"userId":"` + id + `"}`,
	}
	queries := map[string]string{"GET /v0/orgs/:orgId/secrets/value": "?folder=app&key=A"}
	connection, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: connection}), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	previous := slog.Default()
	slog.SetDefault(log)
	defer slog.SetDefault(previous)
	gin.SetMode(gin.TestMode)
	engine := New(Deps{DB: db, Logger: log, Session: func(c *gin.Context) { c.Set("user_id", id) }})
	for _, route := range engine.Routes() {
		name := route.Method + " " + route.Path
		if !strings.HasPrefix(route.Path, "/v0/") {
			continue
		}
		t.Run(name, func(t *testing.T) {
			logs.Reset()
			segments := strings.Split(route.Path, "/")
			for i, segment := range segments {
				if strings.HasPrefix(segment, ":") {
					segments[i] = id
				}
			}
			request := httptest.NewRequest(route.Method, strings.Join(segments, "/")+queries[name], strings.NewReader(bodies[name]))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			engine.ServeHTTP(response, request)
			if response.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d, body = %s", response.Code, response.Body)
			}
			if !strings.Contains(logs.String(), `"level":"ERROR"`) || !strings.Contains(logs.String(), "all expectations were already fulfilled") {
				t.Fatalf("no cause in logs: %s", logs.String())
			}
			if strings.Contains(logs.String(), "private@example.com") {
				t.Fatalf("logs contain an email: %s", logs.String())
			}
		})
	}
}
