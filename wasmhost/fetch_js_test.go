//go:build js && wasm

package wasmhost

import (
	"context"
	"errors"
	"strings"
	"syscall/js"
	"testing"
	"time"
)

// fakeFetch stands in for the browser's fetch: /ok answers "hi", /missing answers 404, and /hang
// never answers until its signal aborts. It records whether /hang saw the abort.
func fakeFetch(t *testing.T) js.Value {
	t.Helper()
	real := js.Global().Get("fetch")
	f := js.Global().Get("Function").New(`
		const state = {aborted: false};
		const fetch = (url, opts) => {
			if (url === "/ok") return Promise.resolve(new Response("hi"));
			if (url === "/missing") return Promise.resolve(new Response("no", {status: 404}));
			return new Promise((_, reject) => opts.signal.addEventListener("abort", () => {
				state.aborted = true;
				reject(new Error("aborted"));
			}));
		};
		fetch.state = state;
		return fetch;`).Invoke()
	js.Global().Set("fetch", f)
	t.Cleanup(func() { js.Global().Set("fetch", real) })
	return f.Get("state")
}

func TestFetchReturnsTheBody(t *testing.T) {
	fakeFetch(t)
	b, err := Fetch(context.Background(), "/ok")
	if err != nil || string(b) != "hi" {
		t.Fatalf("got %q, %v", b, err)
	}
}

func TestFetchOfA404IsAnError(t *testing.T) {
	fakeFetch(t)
	if _, err := Fetch(context.Background(), "/missing"); err == nil || !strings.Contains(err.Error(), "status 404") {
		t.Fatalf("got %v", err)
	}
}

func TestEndingTheContextAbortsTheFetch(t *testing.T) {
	state := fakeFetch(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := Fetch(ctx, "/hang"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v, want the context's error", err)
	}
	deadline := time.Now().Add(time.Second)
	for !state.Get("aborted").Bool() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !state.Get("aborted").Bool() {
		t.Fatal("the fetch's signal never aborted")
	}
}
