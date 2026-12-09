package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTheJarSendsBackWhatTheAppSet(t *testing.T) {
	h := (&cookieJar{}).wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/in":
			http.SetCookie(w, &http.Cookie{Name: "user", Value: "ada", Path: "/"})
		case "/out":
			http.SetCookie(w, &http.Cookie{Name: "user", Path: "/", MaxAge: -1})
		}
		if c, err := r.Cookie("user"); err == nil {
			io.WriteString(w, c.Value)
		}
	}))
	get := func(path string) string {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec.Body.String()
	}

	if got := get("/"); got != "" {
		t.Errorf("before logging in, the app saw user %q", got)
	}
	get("/in")
	if got := get("/"); got != "ada" {
		t.Errorf("after logging in, the app saw user %q, want ada", got)
	}
	get("/out")
	if got := get("/"); got != "" {
		t.Errorf("after logging out, the app saw user %q", got)
	}
}
