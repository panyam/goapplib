package games

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	goal "github.com/panyam/goapplib"
)

func newApp() *goal.App[*Site] {
	store := NewStore(Game{"1", "Chess"}, Game{"2", "Go"}, Game{"3", "Gomoku"}, Game{"4", "Checkers"})
	site := &Site{Name: "Games", Store: store, Auth: CookieAuth{}}
	return goal.NewApp(site, goal.SetupTemplates("templates", "../../../templates"))
}

func do(h http.Handler, method, path, user string) (int, string, string) {
	r := httptest.NewRequest(method, path, nil)
	if user != "" {
		r.AddCookie(&http.Cookie{Name: "user", Value: user})
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	body, _ := io.ReadAll(rec.Body)
	return rec.Code, rec.Header().Get("Location"), string(body)
}

// post sends form as a POST, and returns the response's Set-Cookie too.
func post(h http.Handler, path string, form url.Values, user string) (code int, loc, setCookie, body string) {
	r := httptest.NewRequest("POST", path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if user != "" {
		r.AddCookie(&http.Cookie{Name: "user", Value: user})
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	b, _ := io.ReadAll(rec.Body)
	return rec.Code, rec.Header().Get("Location"), rec.Header().Get("Set-Cookie"), string(b)
}

// Both ways of building the routes have to answer the same.
func handlers() map[string]func(*goal.App[*Site]) http.Handler {
	return map[string]func(*goal.App[*Site]) http.Handler{"Register": NewHandler, "MuxBuilder": NewHandlerWithBuilder}
}

func TestTheListPagesAndFilters(t *testing.T) {
	for name, build := range handlers() {
		h := build(newApp())
		code, _, body := do(h, "GET", "/games/?pageSize=2", "")
		if code != 200 || !strings.Contains(body, ">Chess<") || !strings.Contains(body, ">Go<") || strings.Contains(body, ">Gomoku<") ||
			!strings.Contains(body, "4 games.") || !strings.Contains(body, "?page=1") {
			t.Errorf("%s: page 0 of 2 is %d:\n%s", name, code, body)
		}
		if _, _, body := do(h, "GET", "/games/?q=go", ""); !strings.Contains(body, ">Go<") || !strings.Contains(body, ">Gomoku<") || strings.Contains(body, ">Chess<") {
			t.Errorf("%s: ?q=go didn't filter:\n%s", name, body)
		}
	}
}

func TestAGameByItsID(t *testing.T) {
	for name, build := range handlers() {
		h := build(newApp())
		if code, _, body := do(h, "GET", "/games/2", ""); code != 200 || !strings.Contains(body, "<h1>Go</h1>") {
			t.Errorf("%s: /games/2 is %d", name, code)
		}
		if code, _, _ := do(h, "GET", "/games/99", ""); code != 404 {
			t.Errorf("%s: /games/99 is %d, want 404", name, code)
		}
	}
}

func TestTheNewGamePageNeedsALogin(t *testing.T) {
	for name, build := range handlers() {
		h := build(newApp())
		if code, loc, _ := do(h, "GET", "/games/new", ""); code != 302 || loc != "/login?next=%2Fgames%2Fnew" {
			t.Errorf("%s: logged out, /games/new is %d to %q", name, code, loc)
		}
		if code, _, body := do(h, "GET", "/games/new", "ada"); code != 200 || !strings.Contains(body, "Signed in as ada.") {
			t.Errorf("%s: logged in, /games/new is %d", name, code)
		}
	}
}

func TestDeleteRemovesAGame(t *testing.T) {
	for name, build := range handlers() {
		h := build(newApp())
		if code, loc, _ := do(h, "DELETE", "/games/2", ""); code != 303 || loc != "/games/" {
			t.Errorf("%s: DELETE is %d to %q", name, code, loc)
		}
		if code, _, _ := do(h, "GET", "/games/2", ""); code != 404 {
			t.Errorf("%s: after DELETE, /games/2 is %d", name, code)
		}
	}
}

// Mounted under a prefix, as the docsite's live demo mounts it, the list links each game under the
// prefix, a game's delete button targets it, and the delete redirects back under it.
func TestTheGamesWorkUnderAPathPrefix(t *testing.T) {
	site := &Site{Name: "Games", Store: NewStore(Game{"1", "Chess"}, Game{"2", "Go"}), Auth: CookieAuth{}}
	app := goal.NewApp(site, Templates())
	app.PathPrefix = "/demo/app"
	h := http.StripPrefix("/demo/app", NewHandler(app))

	_, _, list := do(h, "GET", "/demo/app/games/", "")
	for _, want := range []string{`href="/demo/app/games/1"`, `href="/demo/app/games/"`} {
		if !strings.Contains(list, want) {
			t.Errorf("list under a prefix is missing %s", want)
		}
	}
	_, _, game := do(h, "GET", "/demo/app/games/1", "")
	if !strings.Contains(game, `hx-delete="/demo/app/games/1"`) {
		t.Errorf("game page under a prefix has no delete for /demo/app/games/1")
	}
	if code, loc, _ := do(h, "DELETE", "/demo/app/games/1", ""); code != 303 || loc != "/demo/app/games/" {
		t.Errorf("DELETE under a prefix: %d to %q", code, loc)
	}
	if code, loc, _ := do(h, "GET", "/demo/app/games/new", ""); code != 302 || loc != "/demo/app/login?next=%2Fdemo%2Fapp%2Fgames%2Fnew" {
		t.Errorf("GET /games/new under a prefix: %d to %q", code, loc)
	}
	if _, _, login := do(h, "GET", "/demo/app/login", ""); !strings.Contains(login, `action="/demo/app/login"`) {
		t.Errorf("login under a prefix doesn't post to /demo/app/login")
	}
	if code, loc, _, _ := post(h, "/demo/app/games/", url.Values{"name": {"Tafl"}}, "ada"); code != 303 || loc != "/demo/app/games/3" {
		t.Errorf("POST /games/ under a prefix: %d to %q", code, loc)
	}
}

func TestLoginSetsTheCookieAndGoesBack(t *testing.T) {
	for name, build := range handlers() {
		h := build(newApp())
		code, _, body := do(h, "GET", "/login?next=%2Fgames%2Fnew", "")
		if code != 200 || !strings.Contains(body, `action="/login"`) || !strings.Contains(body, `name="username"`) ||
			!strings.Contains(body, `name="next" value="/games/new"`) {
			t.Errorf("%s: GET /login is %d:\n%s", name, code, body)
		}
		code, loc, cookie, _ := post(h, "/login", url.Values{"username": {"ada"}, "next": {"/games/new"}}, "")
		if code != 303 || loc != "/games/new" || !strings.HasPrefix(cookie, "user=ada;") {
			t.Errorf("%s: POST /login is %d to %q, cookie %q", name, code, loc, cookie)
		}
		for _, next := range []string{"//evil.example/", "/\\evil.example/", "https://evil.example/"} {
			if code, loc, _, _ := post(h, "/login", url.Values{"username": {"ada"}, "next": {next}}, ""); code != 303 || loc != "/games/" {
				t.Errorf("%s: POST /login with next %q is %d to %q", name, next, code, loc)
			}
		}
		if code, _, cookie, _ := post(h, "/login", url.Values{"username": {" "}}, ""); code != 400 || cookie != "" {
			t.Errorf("%s: POST /login with no name is %d, cookie %q", name, code, cookie)
		}
	}
}

func TestLogoutClearsTheCookie(t *testing.T) {
	for name, build := range handlers() {
		h := build(newApp())
		code, loc, cookie, _ := post(h, "/auth/logout?to=%2Fgames%2F", nil, "ada")
		if code != 303 || loc != "/games/" || !strings.HasPrefix(cookie, "user=;") || !strings.Contains(cookie, "Max-Age=0") {
			t.Errorf("%s: POST /auth/logout is %d to %q, cookie %q", name, code, loc, cookie)
		}
	}
}

func TestCreatingAGameNeedsALoginAndAName(t *testing.T) {
	for name, build := range handlers() {
		h := build(newApp())
		if code, _, body := do(h, "GET", "/games/new", "ada"); !strings.Contains(body, `action="/games/"`) || !strings.Contains(body, `name="name"`) {
			t.Errorf("%s: /games/new is %d with no form:\n%s", name, code, body)
		}
		if code, loc, _, _ := post(h, "/games/", url.Values{"name": {"Tafl"}}, ""); code != 303 || loc != "/login?next=%2Fgames%2Fnew" {
			t.Errorf("%s: logged out, POST /games/ is %d to %q", name, code, loc)
		}
		if code, _, _, _ := post(h, "/games/", url.Values{"name": {" "}}, "ada"); code != 400 {
			t.Errorf("%s: POST /games/ with no name is %d", name, code)
		}
		code, loc, _, _ := post(h, "/games/", url.Values{"name": {"Tafl"}}, "ada")
		if code != 303 || loc != "/games/5" {
			t.Errorf("%s: POST /games/ is %d to %q", name, code, loc)
		}
		if code, _, body := do(h, "GET", "/games/5", ""); code != 200 || !strings.Contains(body, "<h1>Tafl</h1>") {
			t.Errorf("%s: /games/5 is %d", name, code)
		}
	}
}

func TestTheHeaderSaysWhoIsSignedIn(t *testing.T) {
	h := NewHandler(newApp())
	if _, _, body := do(h, "GET", "/games/", "ada"); !strings.Contains(body, ">ada</span>") {
		t.Errorf("signed in, the list's header doesn't name ada")
	}
	if _, _, body := do(h, "GET", "/games/", ""); !strings.Contains(body, `href="/login"`) {
		t.Errorf("signed out, the list's header has no login link")
	}
}
