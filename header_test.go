package goapplib

import (
	"bytes"
	"strings"
	"testing"
)

func renderTestTemplate(t *testing.T, file, name string, data any) string {
	t.Helper()
	templates := SetupTemplates("./testdata/templates", "./templates")
	loaded, err := templates.Loader.Load(file, "")
	if err != nil {
		t.Fatalf("load %s: %v", file, err)
	}
	var buf bytes.Buffer
	if err := templates.RenderHtmlTemplate(&buf, loaded[0], name, data, nil); err != nil {
		t.Fatalf("render %s: %v", name, err)
	}
	return buf.String()
}

func headerData(loggedIn bool) map[string]any {
	return map[string]any{
		"Header":          map[string]any{"AppName": "App", "IsLoggedIn": loggedIn, "Username": "ada"},
		"NavigationItems": []map[string]any{{"Href": "/a", "Label": "A", "Active": true}},
	}
}

// An app without logins overrides HeaderActions and HeaderDrawerAuth, and then
// neither the header nor the mobile drawer links to /login or /profile.
func TestHeaderWithoutAuthBlocksHasNoAuthLinks(t *testing.T) {
	html := renderTestTemplate(t, "HeaderNoAuth.html", "Page", headerData(false))
	for _, link := range []string{`href="/login"`, `href="/profile"`, `/auth/logout`} {
		if strings.Contains(html, link) {
			t.Errorf("header without auth still has %s:\n%s", link, html)
		}
	}
	if !strings.Contains(html, `href="/a"`) {
		t.Errorf("navigation items missing:\n%s", html)
	}
}

// The default drawer keeps its auth links: Login when signed out, Profile and
// Logout when signed in.
func TestHeaderDrawerDefaultAuthLinks(t *testing.T) {
	out := renderTestTemplate(t, "Header.html", "HeaderActionsDrawer", headerData(false))
	if !strings.Contains(out, `href="/login"`) {
		t.Errorf("signed-out drawer has no Login link:\n%s", out)
	}
	in := renderTestTemplate(t, "Header.html", "HeaderActionsDrawer", headerData(true))
	for _, link := range []string{`href="/profile"`, `<form method="POST" action="/auth/logout?to=/">`} {
		if !strings.Contains(in, link) {
			t.Errorf("signed-in drawer missing %s:\n%s", link, in)
		}
	}
}

// The desktop nav strip and the mobile drawer size themselves from the
// header's height, so the nav sits centred in the header and the drawer
// opens right under it.
func TestHeaderAndDrawerShareHeight(t *testing.T) {
	data := headerData(false)
	header := renderTestTemplate(t, "Header.html", "Header", data["Header"])
	drawer := renderTestTemplate(t, "Header.html", "HeaderActionsDrawer", data)
	if !strings.Contains(header, `height: var(--goal-header-height, 4rem)`) {
		t.Errorf("header height isn't --goal-header-height:\n%s", header)
	}
	for _, want := range []string{
		"height: var(--goal-header-height, 4rem);",
		"top: calc(var(--goal-header-height, 4rem) + 1px);",
	} {
		if !strings.Contains(drawer, want) {
			t.Errorf("drawer CSS missing %q", want)
		}
	}
	if strings.Contains(drawer, "70px") {
		t.Errorf("drawer still assumes a 70px header")
	}
}
