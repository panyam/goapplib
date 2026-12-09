package main

import (
	"net/http"
	"sync"
)

// cookieJar keeps the cookies the app sets and sends them back on each request, as a browser would.
// The browser can't do it here. A service worker never sees a request's Cookie header, and a
// response it builds drops Set-Cookie. Each demo page runs its own worker, so one jar per worker
// matches one browser. It ignores Path, Domain and Expires, since only this app reads the cookies.
type cookieJar struct {
	mu      sync.Mutex
	cookies map[string]string
}

func (j *cookieJar) wrap(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		j.mu.Lock()
		for name, value := range j.cookies {
			r.AddCookie(&http.Cookie{Name: name, Value: value})
		}
		j.mu.Unlock()
		h.ServeHTTP(w, r)

		j.mu.Lock()
		defer j.mu.Unlock()
		for _, line := range w.Header().Values("Set-Cookie") {
			c, err := http.ParseSetCookie(line)
			if err != nil {
				continue
			}
			if j.cookies == nil {
				j.cookies = map[string]string{}
			}
			if c.MaxAge < 0 || c.Value == "" {
				delete(j.cookies, c.Name)
			} else {
				j.cookies[c.Name] = c.Value
			}
		}
	})
}
