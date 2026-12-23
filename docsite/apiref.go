package main

import (
	"fmt"
	"html"
	"html/template"
	"path/filepath"
	"sync"

	"github.com/panyam/s3gen/goapi"
)

// apiDirs lists the packages the API reference documents, in page order, relative to the repo
// root. Each package's section and anchors take its package name, so the names must differ.
var apiDirs = []string{
	".", "page", "templates", "wasmhost", "wasmhost/httphost", "immutable", "compress", "buildid", "robots",
	"storage/mounts", "storage/connections", "storage/blobs",
	"storage/mounts/folder", "storage/mounts/github", "storage/mounts/bucket",
	"storage/drivers/s3", "storage/drivers/gcs",
	"storage/backends/gorm", "storage/backends/gae",
	"telemetry", "telemetry/telemetrycli", "telemetry/telemetrytest",
}

// apiGuides links a symbol to the guide page that teaches it, which its entry in the reference
// points to.
var apiGuides = map[string]string{
	"goapplib.View":                 "/guide/views/",
	"goapplib.Loader":               "/guide/concepts/#loaders",
	"goapplib.LoaderFunc":           "/guide/concepts/#loaders",
	"goapplib.LoadAll":              "/guide/concepts/#loaders",
	"goapplib.App":                  "/guide/concepts/#the-app-and-its-context",
	"goapplib.NewApp":               "/guide/concepts/#the-app-and-its-context",
	"goapplib.SetupTemplates":       "/guide/getting-started/#install",
	"goapplib.DefaultFuncMap":       "/guide/templates/#template-functions",
	"goapplib.Register":             "/guide/routing/#register",
	"goapplib.RegisterGroup":        "/guide/routing/#groups",
	"goapplib.PageGroup":            "/guide/routing/#groups",
	"goapplib.MuxBuilder":           "/guide/routing/#muxbuilder",
	"goapplib.WithTemplate":         "/guide/routing/#register",
	"goapplib.WithMiddleware":       "/guide/routing/#register",
	"goapplib.WithFragmentTemplate": "/guide/htmx/#one-route-a-page-or-a-fragment",
	"goapplib.SmartRegister":        "/guide/htmx/#one-route-a-page-or-a-fragment",
	"goapplib.HtmxResponse":         "/guide/htmx/#answering-an-action",
	"goapplib.BasePage":             "/guide/views/#goapplibs-mixins",
	"goapplib.WithPagination":       "/guide/views/#goapplibs-mixins",
	"goapplib.WithFiltering":        "/guide/views/#goapplibs-mixins",
	"goapplib.WithAuth":             "/guide/views/#goapplibs-mixins",
	"goapplib.WithHtmx":             "/guide/htmx/#one-route-a-page-or-a-fragment",
	"goapplib.AuthProvider":         "/guide/views/#goapplibs-mixins",
	"goapplib.EntityListingData":    "/guide/templates/#components",
	"page.Spec":                     "/guide/islands/#the-go-side",
	"page.Island":                   "/guide/islands/#when-each-island-mounts",
	"page.LoadEsbuildMetafile":      "/guide/islands/#lazy-islands-and-preload-links",
	"page.Assets":                   "/guide/islands/#lazy-islands-and-preload-links",
	"page.CheckIslands":             "/guide/islands/#checking-and-debugging",
	"wasmhost.Serve":                "/guide/wasmhost/#the-pieces",
	"wasmhost.ServeRebuild":         "/guide/wasmhost/#fixed-handlers-and-rebuilt-ones",
	"wasmhost.Host":                 "/guide/wasmhost/#testing-it-natively",
	"wasmhost.Handler":              "/guide/wasmhost/#without-nethttp",
	"wasmhost.Header":               "/guide/wasmhost/#without-nethttp",
	"wasmhost.Fetch":                "/guide/wasmhost/#without-nethttp",
	"httphost.Handler":              "/guide/wasmhost/#the-pieces",
	"httphost.Serve":                "/guide/wasmhost/#the-pieces",
	"httphost.ServeRebuild":         "/guide/wasmhost/#fixed-handlers-and-rebuilt-ones",
	"httphost.Build":                "/guide/wasmhost/#fixed-handlers-and-rebuilt-ones",
	"wasmhost.Cache":                "/guide/wasmhost-state/#a-cache-for-state-the-service-can-rebuild",
	"wasmhost.BrowserCache":         "/guide/wasmhost-state/#a-cache-for-state-the-service-can-rebuild",
	"wasmhost.CacheKey":             "/guide/wasmhost-state/#a-cache-for-state-the-service-can-rebuild",
}

var (
	apiOnce  sync.Once
	apiIndex *goapi.Index
	apiErr   error
)

// loadAPI reads the packages in apiDirs once per process, for the apiref function and the link
// pass to share. The reference lives on one page, and each package is a section of it.
func loadAPI() (*goapi.Index, error) {
	apiOnce.Do(func() {
		apiIndex, apiErr = goapi.Load(goapi.Config{
			Root:   filepath.Join(projectRoot, ".."),
			Dirs:   apiDirs,
			Base:   PathPrefix + "/reference/api/",
			Layout: goapi.SinglePage,
		})
	})
	return apiIndex, apiErr
}

// apiHTML is the `apiref` template function: {{ apiref "page" }} renders the exported API of the
// package in that directory of this checkout, read with go/doc when the site is built, so the
// reference can't drift from the code. goapi does the work: it labels a declaration from a file
// with a build constraint (wasmhost's js && wasm files), links names in doc comments, and links
// an entry to the guide that teaches it. A package that doesn't parse fails the build.
func apiHTML(dir string) template.HTML {
	ix, err := loadAPI()
	if err != nil {
		return apiError(dir, err)
	}
	p := apiPackage(ix, dir)
	if p == nil {
		return apiError(dir, fmt.Errorf("not one of apiDirs"))
	}
	guides := map[string]string{}
	for k, v := range apiGuides {
		guides[k] = PathPrefix + v
	}
	out, err := ix.HTML(p.Path, goapi.RenderOptions{Guides: guides})
	if err != nil {
		return apiError(dir, err)
	}
	return template.HTML(out)
}

// apiPackage finds the loaded package in dir, "" or "." for goapplib itself.
func apiPackage(ix *goapi.Index, dir string) *goapi.Package {
	if dir == "." {
		dir = ""
	}
	for _, p := range ix.Packages {
		if p.Dir == dir {
			return p
		}
	}
	return nil
}

func apiError(dir string, err error) template.HTML {
	failDemo("apiref "+dir, err)
	return template.HTML(`<p class="demo-error">` + html.EscapeString(err.Error()) + `</p>`)
}

// attachAPILinks links each inline code span in the built pages that names a goapplib symbol to
// its entry in the reference, after each build. The goapplib package wins when two packages
// export a name. It returns nil when the packages don't load, since apiHTML then fails the build.
func attachAPILinks() *goapi.Report {
	ix, err := loadAPI()
	if err != nil {
		return nil
	}
	return goapi.Attach(Site, ix, goapi.LinkOptions{Prefer: []string{"github.com/panyam/goapplib"}})
}
