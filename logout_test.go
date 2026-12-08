package goapplib

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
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

// An app that wraps /auth in CSRFMiddleware overrides LogoutCsrfField with a
// hidden csrf_token input, and each logout control then gets past the
// middleware and signs the user out (#278).
func TestLogoutControlsCarryCsrfTokenWhenOverridden(t *testing.T) {
	oa := &httpauth.OneAuth{Session: scs.New(), InsecureCookies: true}
	oa.Session.Cookie.Secure = false
	csrf := &httpauth.CSRFMiddleware{}
	templates := SetupTemplates("./testdata/templates", "./templates")

	blocks := map[string]bool{"CsrfHeaderActions": true, "CsrfDrawer": false, "CsrfProfileActions": false}
	mux := http.NewServeMux()
	mux.Handle("/auth/", csrf.Protect(http.StripPrefix("/auth", oa.Handler())))
	mux.Handle("/page/", csrf.Protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		oa.SetLoggedInSubject("ada", w, r)
		name := strings.TrimPrefix(r.URL.Path, "/page/")
		header := map[string]any{"AppName": "App", "IsLoggedIn": true, "Username": "ada", "CsrfToken": httpauth.CSRFToken(r)}
		var data any = map[string]any{"Header": header, "NavigationItems": []map[string]any{}}
		if blocks[name] {
			data = header
		}
		loaded, err := templates.Loader.Load("LogoutCsrf.html", "")
		if err != nil {
			t.Fatal(err)
		}
		if err := templates.RenderHtmlTemplate(w, loaded[0], name, data, nil); err != nil {
			t.Errorf("render %s: %v", name, err)
		}
	})))
	srv := httptest.NewServer(oa.Session.LoadAndSave(mux))
	defer srv.Close()

	for name := range blocks {
		t.Run(name, func(t *testing.T) {
			jar, _ := cookiejar.New(nil)
			client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			}}
			resp, err := client.Get(srv.URL + "/page/" + name)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if !hasCookie(jar, srv.URL, "loggedInSubject") {
				t.Fatal("page set no loggedInSubject cookie")
			}

			method, target := logoutRequest(t, string(body))
			form := url.Values{}
			if m := csrfFieldRe.FindStringSubmatch(string(body)); m != nil {
				form.Set("csrf_token", m[1])
			}
			req, _ := http.NewRequest(method, srv.URL+target, strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			resp, err = client.Do(req)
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

var csrfFieldRe = regexp.MustCompile(`<input type="hidden" name="csrf_token" value="([^"]*)">`)
