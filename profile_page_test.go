package goapplib

import (
	"strings"
	"testing"
)

// An app loads ProfilePage.html as its own page file and renders
// BaseProfilePage, which puts the profile body inside BasePage (#277).
func TestProfilePageLoadsOnItsOwn(t *testing.T) {
	html := renderTestTemplate(t, "ProfilePage.html", "BaseProfilePage", headerData(true))
	for _, want := range []string{"Account Actions", `action="/auth/logout?to=/"`, `href="/a"`} {
		if !strings.Contains(html, want) {
			t.Errorf("profile page missing %s", want)
		}
	}
}
