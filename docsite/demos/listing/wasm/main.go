//go:build js && wasm

// The listing demo's worker: docsite/examples/listing, the app the templates and htmx guides walk
// through, served on globalThis.listing. The demo's service worker sends it every request under the
// demo's app/ directory, so the app is mounted there, with PathPrefix set to match.
package main

import (
	"fmt"
	"net/http"
	"path"
	"syscall/js"

	goal "github.com/panyam/goapplib"
	"github.com/panyam/goapplib/docsite/examples/listing"
	"github.com/panyam/goapplib/wasmhost"
	"github.com/panyam/goapplib/wasmhost/httphost"
)

var names = []string{
	"Atlas", "Beacon", "Atrium", "Cobalt", "Delta", "Ember", "Fathom", "Granite", "Harbor", "Iris",
	"Juniper", "Kestrel", "Lattice", "Meridian", "Nimbus", "Orchard", "Pylon", "Quarry", "Raven", "Sextant",
	"Tundra", "Umber", "Vantage", "Willow", "Xenon", "Yarrow", "Zephyr", "Anchor", "Bastion", "Catalyst",
}

func main() {
	// The worker's script sits in the demo's directory, beside app/, and the demo page names its own
	// copy of the app in the worker's URL (?app=<id>, demos/_goalapp/goalapp.ts).
	loc := js.Global().Get("location")
	id := js.Global().Get("URLSearchParams").New(loc.Get("search")).Call("get", "app").String()
	prefix := path.Dir(loc.Get("pathname").String()) + "/app/" + id

	site := &listing.Site{}
	for i, name := range names {
		site.Projects = append(site.Projects, listing.Project{Id: fmt.Sprint(i + 1), Name: name, Description: fmt.Sprintf("Project number %d", i+1)})
	}
	app := goal.NewApp(site, listing.Templates())
	app.PathPrefix = prefix

	mux := http.NewServeMux()
	mux.Handle("/", listing.NewHandler(app))
	mux.Handle("GET /{$}", http.RedirectHandler(app.Path("/projects/"), http.StatusSeeOther))

	h := wasmhost.New("listing")
	h.Serve(httphost.Handler(http.StripPrefix(prefix, mux)))
}
