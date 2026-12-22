// Package router registers every HTTP route and the shared middleware chain.
package router

import (
	"log/slog"

	"github.com/brojyf/keysy/api/internal/auditlog"
	"github.com/brojyf/keysy/api/internal/clilogin"
	"github.com/brojyf/keysy/api/internal/health"
	"github.com/brojyf/keysy/api/internal/inbox"
	"github.com/brojyf/keysy/api/internal/invitation"
	"github.com/brojyf/keysy/api/internal/kms"
	"github.com/brojyf/keysy/api/internal/me"
	"github.com/brojyf/keysy/api/internal/member"
	"github.com/brojyf/keysy/api/internal/middleware"
	"github.com/brojyf/keysy/api/internal/org"
	"github.com/brojyf/keysy/api/internal/profile"
	"github.com/brojyf/keysy/api/internal/secret"
	"github.com/brojyf/keysy/api/internal/session"
	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel"
	"gorm.io/gorm"
)

// Deps holds what the routes need. Session authenticates a request before its handler runs.
type Deps struct {
	DB        *gorm.DB
	Logger    *slog.Logger
	WebAppURL string
	KMS       kms.Client
	Session   gin.HandlerFunc
	// CLICodeKey keys the hashes of CLI login codes.
	CLICodeKey []byte
}

// cliRoutes are the only session routes that accept a CLI token.
var cliRoutes = map[string]bool{
	"GET /v0/me":                         true,
	"GET /v0/orgs":                       true,
	"GET /v0/orgs/:orgId/secrets":        true,
	"GET /v0/orgs/:orgId/secrets/values": true,
	"DELETE /v0/cli/token":               true,
}

// New builds the engine.
func New(d Deps) *gin.Engine {
	router := gin.New()
	// No proxy is trusted, so ClientIP is the TCP peer. A nil list cannot fail.
	if err := router.SetTrustedProxies(nil); err != nil {
		panic(err)
	}
	// Registered before the middleware so probes add no spans, metrics, or logs.
	router.GET("/health", health.Get)
	router.Use(
		middleware.Telemetry(otel.GetTracerProvider(), otel.GetMeterProvider()),
		middleware.Recovery(d.Logger),
		middleware.RequestID(),
		middleware.Log(d.Logger),
		middleware.Timeout(),
		middleware.CORS(d.WebAppURL),
	)

	profiles := profile.Store{DB: d.DB}
	sessions := session.Store{DB: d.DB}
	orgs := org.Store{DB: d.DB}
	members := member.Store{DB: d.DB}
	invitations := invitation.Store{DB: d.DB, WebAppURL: d.WebAppURL}
	secrets := secret.Store{DB: d.DB, KMS: d.KMS}
	cliLogins := clilogin.Store{DB: d.DB, CodeKey: d.CLICodeKey}

	// The CLI has no session yet when it exchanges its code.
	router.POST("/v0/cli/token", clilogin.Exchange(cliLogins))

	// CORS answers every preflight, so routes need no OPTIONS handler.
	v0 := router.Group("/v0", middleware.CLITokenOr(d.Session, cliLogins, cliRoutes))
	v0.POST("/cli/authorize", clilogin.Authorize(cliLogins))
	v0.DELETE("/cli/token", clilogin.SignOut(cliLogins))
	v0.GET("/me", me.Get(profiles))
	v0.PATCH("/me", me.Patch(profiles))
	v0.DELETE("/me", me.Delete(profiles))
	v0.POST("/me/cancel-deletion", me.CancelDeletion(profiles))
	v0.GET("/me/inbox", inbox.List(invitations))
	v0.GET("/me/sessions", session.List(sessions))
	v0.DELETE("/me/sessions/:sessionId", session.Revoke(sessions))
	v0.GET("/orgs", org.List(orgs))
	v0.POST("/orgs", org.Create(orgs))
	v0.PATCH("/orgs/:orgId", org.Rename(orgs))
	v0.DELETE("/orgs/:orgId", org.Delete(orgs))
	v0.GET("/orgs/:orgId/audit-log", (auditlog.Handler{Store: auditlog.Store{DB: d.DB}, Logger: d.Logger}).List)
	v0.GET("/orgs/:orgId/members", member.List(members))
	v0.PATCH("/orgs/:orgId/members/:userId", member.ChangeRole(members))
	v0.DELETE("/orgs/:orgId/members/:userId", member.Remove(members))
	v0.POST("/orgs/:orgId/leave", member.Leave(members))
	v0.POST("/orgs/:orgId/transfer-ownership", member.TransferOwnership(members))
	v0.GET("/orgs/:orgId/secrets", secret.List(secrets))
	v0.GET("/orgs/:orgId/secrets/value", secret.Read(secrets))
	v0.GET("/orgs/:orgId/secrets/values", secret.ReadFolder(secrets))
	v0.PATCH("/orgs/:orgId/secrets", secret.Save(secrets))
	v0.GET("/orgs/:orgId/invitations", invitation.List(invitations))
	v0.POST("/orgs/:orgId/invitations", invitation.Create(invitations))
	v0.PATCH("/orgs/:orgId/invitations/:invitationId", invitation.ChangeRole(invitations))
	v0.DELETE("/orgs/:orgId/invitations/:invitationId", invitation.Cancel(invitations))
	v0.GET("/invitations/:invitationId", invitation.Get(invitations))
	v0.POST("/invitations/:invitationId/accept", invitation.Accept(invitations))
	v0.POST("/orgs/:orgId/invitations/:invitationId/resend", invitation.Resend(invitations))
	return router
}
