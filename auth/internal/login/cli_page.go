package login

import (
	"crypto/rand"
	_ "embed"
	"html/template"
	"net/http"

	"github.com/gin-gonic/gin"
)

//go:embed cli_page.html
var cliPageSource string

var cliPages = template.Must(template.New("").Parse(cliPageSource))

type cliPage struct {
	Nonce        string
	Code         string
	AuthorizeURL string
	CancelURL    string
}

func (p cliPage) write(c *gin.Context, name string) {
	p.Nonce = rand.Text()
	c.Header("Content-Security-Policy", "default-src 'none'; style-src 'nonce-"+p.Nonce+"'; script-src 'nonce-"+p.Nonce+"'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Status(http.StatusOK)
	_ = cliPages.ExecuteTemplate(c.Writer, name, p)
}
