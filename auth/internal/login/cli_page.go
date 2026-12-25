package login

import (
	"embed"
	"html/template"
	"io/fs"
	"net/http"

	"github.com/gin-gonic/gin"
)

//go:generate cp ../../../design/tokens/tokens.css assets/tokens.css

//go:embed cli_page.html assets
var cliPageFiles embed.FS

var cliPages = template.Must(template.ParseFS(cliPageFiles, "cli_page.html"))

type cliConsent struct {
	AuthorizeURL string
	CancelURL    string
}

func registerCLIAssets(router *gin.Engine) {
	assets, _ := fs.Sub(cliPageFiles, "assets")
	router.Group("/v0/auth/cli/assets", func(c *gin.Context) {
		c.Header("Cache-Control", "max-age=600")
	}).StaticFS("/", &gin.OnlyFilesFS{FileSystem: http.FS(assets)})
}

func writeCLIPage(c *gin.Context, name string, consent cliConsent) {
	c.Header("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; font-src 'self'; img-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Status(http.StatusOK)
	_ = cliPages.ExecuteTemplate(c.Writer, name, consent)
}
