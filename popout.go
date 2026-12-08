package goapplib

import "net/http"

// PopoutPagePath is where tsappkit-dock opens a popout window by default (its popoutUrl option).
const PopoutPagePath = "/popout.html"

const popoutPage = `<!doctype html><html><head><meta charset="utf-8"><title></title></head><body></body></html>`

// PopoutPage serves the empty page a tsappkit-dock popout window opens at. dockview opens the
// window at a same-origin URL, waits for it to load, then copies the page's stylesheets in and
// moves the panel there, so the page needs no content of its own. Without it an app's catch-all
// route answers the window, with a 404 or with a whole page whose scripts run in the popout. Mount
// it at PopoutPagePath, or at the path given to tsappkit-dock's popoutUrl:
//
//	mux.Handle(goapplib.PopoutPagePath, goapplib.PopoutPage())
func PopoutPage() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		if r.Method == http.MethodHead {
			return
		}
		_, _ = w.Write([]byte(popoutPage))
	})
}
