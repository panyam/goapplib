package goapplib

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/alexedwards/scs/v2"
	"github.com/panyam/oneauth/httpauth"
)

var (
	logoutLinkRe = regexp.MustCompile(`<a[^>]*href="(/auth/logout[^"]*)"`)
	logoutFormRe = regexp.MustCompile(`<form[^>]*method="(\w+)"[^>]*action="(/auth/logout[^"]*)"`)
)

// logoutRequest reads the logout control out of rendered HTML and returns the
// method and URL a browser would send when the user clicks it.
func logoutRequest(t *testing.T, html string) (method, target string) {
	t.Helper()
	if m := logoutFormRe.FindStringSubmatch(html); m != nil {
		return strings.ToUpper(m[1]), strings.ReplaceAll(m[2], "&amp;", "&")
	}
	if m := logoutLinkRe.FindStringSubmatch(html); m != nil {
		return http.MethodGet, m[1]
	}
	t.Fatalf("no logout control in:\n%s", html)
	return "", ""
}

// Each logout control in the templates, clicked against oneauth's real
// logout handler mounted at /auth/, signs the user out and lands them on /.
func TestLogoutControlsSignOutWithOneauth(t *testing.T) {
	oa := &httpauth.OneAuth{Session: scs.New(), InsecureCookies: true}
	oa.Session.Cookie.Secure = false
	mux := http.NewServeMux()
	mux.Handle("/auth/", http.StripPrefix("/auth", oa.Handler()))
	mux.HandleFunc("/signin", func(w http.ResponseWriter, r *http.Request) {
		oa.SetLoggedInSubject("ada", w, r)
	})
	srv := httptest.NewServer(oa.Session.LoadAndSave(mux))
	defer srv.Close()

	controls := map[string]string{
		"HeaderActions":  renderTestTemplate(t, "Header.html", "HeaderActions", headerData(true)["Header"]),
		"drawer":         renderTestTemplate(t, "Header.html", "HeaderActionsDrawer", headerData(true)),
		"ProfileActions": renderTestTemplate(t, "ProfileActions.html", "Page", nil),
	}
	for name, html := range controls {
		t.Run(name, func(t *testing.T) {
			jar, _ := cookiejar.New(nil)
			client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			}}
			if _, err := client.Get(srv.URL + "/signin"); err != nil {
				t.Fatal(err)
			}
			if !hasCookie(jar, srv.URL, "loggedInSubject") {
				t.Fatal("sign-in set no loggedInSubject cookie")
			}

			method, target := logoutRequest(t, html)
			req, _ := http.NewRequest(method, srv.URL+target, nil)
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/" {
				t.Fatalf("%s %s: got %d to %q, want 302 to /", method, target, resp.StatusCode, resp.Header.Get("Location"))
			}
			if hasCookie(jar, srv.URL, "loggedInSubject") {
				t.Errorf("%s %s left the loggedInSubject cookie set", method, target)
			}
		})
	}
}

func hasCookie(jar http.CookieJar, rawURL, name string) bool {
	req, _ := http.NewRequest(http.MethodGet, rawURL, nil)
	for _, c := range jar.Cookies(req.URL) {
		if c.Name == name && c.Value != "" {
			return true
		}
	}
	return false
}
