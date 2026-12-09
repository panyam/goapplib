package goapplib

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"path"
	"reflect"
	"strings"

	tmplr "github.com/panyam/templar"
)

// App holds app-level shared state and template system.
// AppContext is the application context type defined by your application (e.g., *WeewarApp).
type App[AppContext any] struct {
	Context            AppContext
	Templates          *tmplr.TemplateGroup
	RenderTemplateFunc func(w http.ResponseWriter, templateFileName string, templateBlockName string, view any) error

	// PathPrefix is where the app is mounted when it doesn't own the whole origin, such as
	// "/tools/notes". Empty means the root. Path adds it to the app's own URLs, and templates add it
	// with the path function. The app still strips it from requests itself, with http.StripPrefix.
	PathPrefix string
}

// Path returns the URL of p, a root-relative path inside the app, under PathPrefix. With no prefix it
// returns p unchanged. Use it wherever Go code writes one of the app's URLs into a page or a header:
// a redirect's Location, a navigation item's Href. A p that isn't root-relative comes back unchanged,
// including "//host" and "/\host", which browsers read as another host. Path adds a prefix; it
// doesn't make a URL from the request safe to redirect to.
func (app *App[AppContext]) Path(p string) string {
	return joinPrefix(app.PathPrefix, p)
}

func joinPrefix(prefix, p string) string {
	prefix = strings.TrimRight(prefix, "/")
	if prefix == "" || !strings.HasPrefix(p, "/") || len(p) > 1 && (p[1] == '/' || p[1] == '\\') {
		return p
	}
	return prefix + p
}

// NewApp creates a new App with the given application context and templates.
func NewApp[AppContext any](ctx AppContext, templates *tmplr.TemplateGroup) *App[AppContext] {
	return &App[AppContext]{
		Context:   ctx,
		Templates: templates,
	}
}

// RenderTemplate renders the named template with the given view data.
// The page is rendered in full before any of it is written, so on an error nothing has reached w
// and the caller can still answer with an error status (#108). If RenderTemplateFunc is set, it
// delegates to that function, which is responsible for its own writes.
func (app *App[AppContext]) RenderTemplate(
	w http.ResponseWriter,
	templateFileName string,
	templateBlockName string,
	view any) error {
	if app.RenderTemplateFunc != nil {
		return app.RenderTemplateFunc(w, templateFileName, templateBlockName, view)
	}

	// Default implementation using Templates
	templateFile := templateFileName + ".html"
	tmpl, err := app.Templates.Loader.Load(templateFile, "")
	if err != nil {
		log.Printf("Template load error: %s - %v", templateFile, err)
		return fmt.Errorf("template load error: %s - %w", templateFile, err)
	}

	var buf bytes.Buffer
	err = app.Templates.RenderHtmlTemplate(&buf, tmpl[0], templateBlockName, view, template.FuncMap{"path": app.Path})
	if err != nil {
		log.Printf("Template render error: %s[%s] - %v", templateFileName, templateBlockName, err)
		return fmt.Errorf("template render error: %s[%s] - %w", templateFileName, templateBlockName, err)
	}

	_, err = buf.WriteTo(w)
	return err
}

// NewMux creates a MuxBuilder for fluent route building.
func (app *App[AppContext]) NewMux() *MuxBuilder[AppContext] {
	return &MuxBuilder[AppContext]{
		app: app,
		mux: http.NewServeMux(),
	}
}

// SetupTemplates creates a TemplateGroup with the given paths.
// Paths are checked in order, so put your app's templates first for overrides.
func SetupTemplates(paths ...string) *tmplr.TemplateGroup {
	folders := make([]fs.FS, len(paths))
	for i, path := range paths {
		folders[i] = tmplr.NewLocalFS(path)
	}
	return SetupTemplatesFS(folders...)
}

// SetupTemplatesFS is SetupTemplates over filesystems rather than local directories, for an app
// with no disk to read, such as one built to wasm. Each filesystem's root is a template folder, so
// pass fs.Sub(embedded, "templates") for a subdirectory. goapplib's own templates are
// templates.FS. Folders are checked in order, as in SetupTemplates.
func SetupTemplatesFS(folders ...fs.FS) *tmplr.TemplateGroup {
	templates := tmplr.NewTemplateGroup()

	loader := &tmplr.LoaderList{}
	for _, folder := range folders {
		loader.AddLoader(tmplr.NewFileSystemLoader(tmplr.FSFolder{FS: cleanFS{folder}, Path: "."}))
	}
	templates.Loader = loader

	// Add default functions
	templates.AddFuncs(DefaultFuncMap())

	return templates
}

// cleanFS cleans each name before opening it. templar joins an include such as "./BasePage.html"
// onto its folder as written, and an embed.FS refuses a name with "./" in it.
type cleanFS struct{ fs.FS }

func (c cleanFS) Open(name string) (fs.File, error) { return c.FS.Open(path.Clean(name)) }

// DefaultFuncMap returns the default template functions.
func DefaultFuncMap() template.FuncMap {
	return template.FuncMap{
		// path is replaced at render time by App.Path, which adds the app's PathPrefix. This one
		// returns its argument, so a group that renders outside an App still parses and renders.
		"path": func(p string) string { return p },
		"safeHTML": func(s any) template.HTML {
			if s == nil {
				return ""
			}
			return template.HTML(fmt.Sprintf("%v", s))
		},
		"safeHTMLAttr": func(s any) template.HTMLAttr {
			if s == nil {
				return ""
			}
			return template.HTMLAttr(fmt.Sprintf("%v", s))
		},
		"safeJS": func(s any) template.JS {
			if s == nil {
				return ""
			}
			return template.JS(fmt.Sprintf("%v", s))
		},
		"safeURL": func(s any) template.URL {
			if s == nil {
				return ""
			}
			return template.URL(fmt.Sprintf("%v", s))
		},
		// add and sub are for templates' page arithmetic (Pagination shows a 0-based page as 1-based,
		// SearchFilter finds its last view mode).
		"add": func(a, b int) int { return a + b },
		"sub": func(a, b int) int { return a - b },
		"default": func(defaultVal, val any) any {
			if val == nil {
				return defaultVal
			}
			if s, ok := val.(string); ok && s == "" {
				return defaultVal
			}
			return val
		},
		"dict": func(pairs ...any) map[string]any {
			m := make(map[string]any)
			for i := 0; i < len(pairs); i += 2 {
				if i+1 < len(pairs) {
					key, _ := pairs[i].(string)
					m[key] = pairs[i+1]
				}
			}
			return m
		},
		"list": func(items ...any) []any {
			return items
		},
		"eq": func(a, b any) bool {
			return a == b
		},
		"ne": func(a, b any) bool {
			return a != b
		},
		"or": func(vals ...any) any {
			for _, v := range vals {
				if v != nil {
					if s, ok := v.(string); ok && s != "" {
						return v
					}
					if b, ok := v.(bool); ok && b {
						return v
					}
					if !reflect.ValueOf(v).IsZero() {
						return v
					}
				}
			}
			if len(vals) > 0 {
				return vals[len(vals)-1]
			}
			return nil
		},
		"and": func(vals ...any) any {
			for _, v := range vals {
				if v == nil {
					return nil
				}
				if s, ok := v.(string); ok && s == "" {
					return nil
				}
				if b, ok := v.(bool); ok && !b {
					return nil
				}
			}
			if len(vals) > 0 {
				return vals[len(vals)-1]
			}
			return nil
		},
		"not": func(v any) bool {
			if v == nil {
				return true
			}
			if b, ok := v.(bool); ok {
				return !b
			}
			if s, ok := v.(string); ok {
				return s == ""
			}
			return reflect.ValueOf(v).IsZero()
		},
		// Dict/list mutation helpers
		"dset": func(d map[string]any, key string, value any) map[string]any {
			d[key] = value
			return d
		},
		"lset": func(a []any, index int, value any) []any {
			a[index] = value
			return a
		},
		// Formatting helpers
		"Indented": func(nspaces int, code string) string {
			lines := strings.Split(strings.TrimSpace(code), "\n")
			return strings.Join(lines, "<br/>")
		},
		// Generic ToJson (apps can override with protobuf-aware version)
		"ToJson": func(v any) template.JS {
			if v == nil {
				return template.JS("null")
			}
			jsonBytes, err := json.Marshal(v)
			if err != nil {
				log.Printf("Error marshaling to JSON: %v", err)
				return template.JS("null")
			}
			return template.JS(jsonBytes)
		},
	}
}

// templateNameFromType extracts the template name from a View type.
// For *GameListingPage, returns "GameListingPage".
func templateNameFromType[V any]() string {
	var v V
	t := reflect.TypeOf(v)
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	return t.Name()
}
