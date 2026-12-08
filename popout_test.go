package goapplib

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// tsappkit-dock opens a popout window at /popout.html and moves the panel into it once the page
// loads, so the page has to be HTML with a body, from the app's own origin (#294).
func TestPopoutPageServesAnEmptyHTMLPage(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle(PopoutPagePath, PopoutPage())
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, "/popout.html", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d", method, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("%s: Content-Type %q", method, ct)
		}
		if method == http.MethodGet && !strings.Contains(rec.Body.String(), "<body></body>") {
			t.Errorf("body: %q", rec.Body.String())
		}
	}
}
