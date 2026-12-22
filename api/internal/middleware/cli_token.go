package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// CLIToken is a valid CLI token and its owner.
type CLIToken struct{ ID, UserID, Email string }

type CLITokens interface {
	FindCLIToken(ctx context.Context, token string) (CLIToken, bool, error)
}

// CLITokenOr authenticates a request that has an Authorization header as the CLI, and every other
// request with session. allowed lists the only "METHOD /route" pairs that a CLI token can call.
// Browsers cannot send this header here, because CORS allows only Content-Type.
func CLITokenOr(session gin.HandlerFunc, tokens CLITokens, allowed map[string]bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		headers := c.Request.Header.Values("Authorization")
		if len(headers) == 0 {
			session(c)
			return
		}
		c.Header("Cache-Control", "no-store")
		value, isBearer := strings.CutPrefix(headers[0], "Bearer ")
		var token CLIToken
		found := false
		if len(headers) == 1 && isBearer {
			var err error
			token, found, err = tokens.FindCLIToken(c.Request.Context(), value)
			if c.Request.Context().Err() != nil {
				// Timeout writes the response.
				c.Abort()
				return
			}
			if err != nil {
				Error(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Your sign-in could not be checked. Try again later.")
				return
			}
		}
		if !found {
			Error(c, http.StatusUnauthorized, "UNAUTHENTICATED", "Your CLI sign-in is invalid or has expired. Run `keysy login` again.")
			return
		}
		c.Set("user_id", token.UserID)
		if !allowed[c.Request.Method+" "+c.FullPath()] {
			Error(c, http.StatusForbidden, "CLI_FORBIDDEN", "The CLI cannot do this. Use the dashboard.")
			return
		}
		c.Set("email", token.Email)
		c.Set("cli_token_id", token.ID)
		c.Next()
	}
}
