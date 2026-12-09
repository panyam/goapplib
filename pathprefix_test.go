package goapplib

import (
	"io/fs"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/panyam/goapplib/templates"
)

func TestPathAddsThePrefixToRootRelativePaths(t *testing.T) {
	cases := []struct{ prefix, in, want string }{
		{"", "/login", "/login"},
		{"/tools", "/login", "/tools/login"},
		{"/tools/", "/login", "/tools/login"},
		{"/tools", "/", "/tools/"},
		{"/tools", "/games/?page=2", "/tools/games/?page=2"},
		{"/tools", "?page=2", "?page=2"},
		{"/tools", "https://example.com/x", "https://example.com/x"},
		{"/tools", "//cdn.example.com/x.js", "//cdn.example.com/x.js"},
		{"/tools", `/\evil.example.com`, `/\evil.example.com`},
	}
	for _, c := range cases {
		app := &App[any]{PathPrefix: c.prefix}
		if got := app.Path(c.in); got != c.want {
			t.Errorf("PathPrefix %q: Path(%q) = %q, want %q", c.prefix, c.in, got, c.want)
		}
	}
}

// An app mounted under a prefix renders goapplib's own links under it: the stylesheet, the header's
// home, login and profile links, and the logout form with its return address.
func TestTemplatesRenderTheirLinksUnderPathPrefix(t *testing.T) {
	app := NewApp[any](nil, SetupTemplatesFS(os.DirFS("testdata/templates"), templates.FS))
	app.PathPrefix = "/tools"
	render := func(file, block string, loggedIn bool) string {
		rec := httptest.NewRecorder()
		if err := app.RenderTemplate(rec, file, block, headerData(loggedIn)); err != nil {
			t.Fatalf("render %s: %v", file, err)
		}
		return rec.Body.String()
	}
	out := render("ProfilePage", "BaseProfilePage", false)
	for _, want := range []string{`href="/tools/static/css/tailwind.css"`, `href="/tools/"`, `href="/tools/login"`} {
		if !strings.Contains(out, want) {
			t.Errorf("logged-out page missing %s", want)
		}
	}
	out = render("ProfilePage", "BaseProfilePage", true)
	for _, want := range []string{`href="/tools/profile"`, `action="/tools/auth/logout?to=/tools/"`} {
		if !strings.Contains(out, want) {
			t.Errorf("logged-in page missing %s", want)
		}
	}
	for _, unwanted := range []string{`href="/login"`, `href="/profile"`, `action="/auth/logout`, `href="/static/`} {
		if strings.Contains(out, unwanted) {
			t.Errorf("page still has the unprefixed %s", unwanted)
		}
	}
}

// templates.FS holds the same files as the templates directory, so a wasm build renders what a
// server does.
func TestTemplatesFSMatchesTheDirectory(t *testing.T) {
	disk := os.DirFS("templates")
	err := fs.WalkDir(disk, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".html") {
			return err
		}
		want, _ := fs.ReadFile(disk, p)
		got, err := fs.ReadFile(templates.FS, p)
		if err != nil || string(got) != string(want) {
			t.Errorf("templates.FS %s differs from templates/%s (%v)", p, p, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// htmx sends a control's value only under its name, and WithFiltering reads q and sort. Without the
// names, a search from the listing's box answered with every item.
func TestEntityListingSearchControlsSendQAndSort(t *testing.T) {
	data := NewEntityListingData[struct{ Id, Name, Description string }]("Things", "/things/%s").WithHtmx("/things/")
	data.SortOptions = []SortOption{{Value: "name", Label: "Name"}}
	html := renderTestTemplate(t, "components/EntityListing.html", "EntityListing", data)
	for _, want := range []string{`<input[^>]*id="search-entities"[^>]*name="q"`, `<select[^>]*id="sort-entities"[^>]*name="sort"`} {
		if !regexp.MustCompile(want).MatchString(html) {
			t.Errorf("EntityListing doesn't match %s", want)
		}
	}
}
