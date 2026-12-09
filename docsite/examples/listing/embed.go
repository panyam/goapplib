package listing

import (
	"embed"
	"io/fs"

	goal "github.com/panyam/goapplib"
	"github.com/panyam/goapplib/templates"
	tmplr "github.com/panyam/templar"
)

//go:embed templates
var embedded embed.FS

// Templates loads the app's templates and goapplib's from the binary, for a build with no disk to
// read, such as the docsite's live demo of this app running as wasm.
func Templates() *tmplr.TemplateGroup {
	own, _ := fs.Sub(embedded, "templates")
	return goal.SetupTemplatesFS(own, templates.FS)
}
