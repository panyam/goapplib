//go:build js && wasm

// The games demo's worker: docsite/examples/games, the app the views and routing guides walk through,
// served on globalThis.games. The demo's service worker sends it every request under the demo's app/
// directory, so the app is mounted there, with PathPrefix set to match. The worker keeps the app's
// cookies itself (jar.go), so logging in sticks.
package main

import (
	"fmt"
	"net/http"
	"path"
	"syscall/js"

	goal "github.com/panyam/goapplib"
	"github.com/panyam/goapplib/docsite/examples/games"
	"github.com/panyam/goapplib/wasmhost"
	"github.com/panyam/goapplib/wasmhost/httphost"
)

var names = []string{
	"Chess", "Go", "Gomoku", "Checkers", "Backgammon", "Reversi", "Mancala", "Shogi", "Xiangqi", "Hex",
	"Nine Men's Morris", "Hnefatafl", "Draughts", "Ludo", "Pachisi", "Senet", "Konane", "Fanorona", "Havannah", "Twixt",
	"Amazons", "Arimaa", "Lines of Action", "Quoridor", "Blokus",
}

func main() {
	// The worker's script sits in the demo's directory, beside app/, and the demo page names its own
	// copy of the app in the worker's URL (?app=<id>, demos/_goalapp/goalapp.ts).
	loc := js.Global().Get("location")
	id := js.Global().Get("URLSearchParams").New(loc.Get("search")).Call("get", "app").String()
	prefix := path.Dir(loc.Get("pathname").String()) + "/app/" + id

	var all []games.Game
	for i, name := range names {
		all = append(all, games.Game{ID: fmt.Sprint(i + 1), Name: name})
	}
	app := goal.NewApp(&games.Site{Name: "Games", Store: games.NewStore(all...), Auth: games.CookieAuth{}}, games.Templates())
	app.PathPrefix = prefix

	mux := http.NewServeMux()
	mux.Handle("/", games.NewHandler(app))
	mux.Handle("GET /{$}", http.RedirectHandler(app.Path("/games/"), http.StatusSeeOther))

	h := wasmhost.New("games")
	h.Serve(httphost.Handler(http.StripPrefix(prefix, (&cookieJar{}).wrap(mux))))
}
