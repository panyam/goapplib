package httphost

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"testing"

	"github.com/panyam/goapplib/wasmhost"
)

func host(h http.Handler) *wasmhost.Host {
	wh := wasmhost.New("x")
	wh.Handle(Handler(h))
	return wh
}

func TestAnHTTPHandlerSeesTheRequestAsNetHTTPParsesIt(t *testing.T) {
	h := host(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusTeapot)
		fmt.Fprintf(w, "%s %s q=%s ct=%s len=%d uri=%s body=%s",
			r.Method, r.URL.Path, r.URL.Query().Get("q"), r.Header.Get("Content-Type"), r.ContentLength, r.RequestURI, b)
	}))
	res, err := h.Do(context.Background(), wasmhost.Request{
		Method: "POST", URL: "/svc/M?q=1",
		Header: wasmhost.Header{"content-type": {"application/json"}},
		Body:   []byte(`{"a":1}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `POST /svc/M q=1 ct=application/json len=7 uri=/svc/M?q=1 body={"a":1}`
	if res.Status != http.StatusTeapot || string(res.Body) != want || res.Header["content-type"][0] != "text/plain" {
		t.Errorf("got %d %q %v", res.Status, res.Body, res.Header)
	}
}

func TestAPanicInAnHTTPHandlerIsAnError(t *testing.T) {
	h := host(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }))
	if _, err := h.Do(context.Background(), wasmhost.Request{Method: "GET", URL: "/"}); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("panic not reported: %v", err)
	}
}

func TestAnUnparseableURLIs400(t *testing.T) {
	h := host(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("handler ran") }))
	res, err := h.Do(context.Background(), wasmhost.Request{Method: "GET", URL: "/%zz"})
	if err != nil || res.Status != http.StatusBadRequest || !strings.Contains(string(res.Body), "invalid URL escape") {
		t.Errorf("got %d %q, %v", res.Status, res.Body, err)
	}
}

func TestTheContextReachesTheHTTPRequest(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	h := host(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, r.Context().Err()) }))
	if res, _ := h.Do(ctx, wasmhost.Request{Method: "GET", URL: "/"}); string(res.Body) != "context canceled" {
		t.Errorf("handler saw ctx err %q", res.Body)
	}
}

// A header set after the body started still shows in the buffered Response, as it did when
// wasmhost took an http.Handler.
func TestAHeaderSetAfterWritingIsInTheResponse(t *testing.T) {
	h := host(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("body"))
		w.Header().Set("X-Late", "yes")
	}))
	if res, _ := h.Do(context.Background(), wasmhost.Request{Method: "GET", URL: "/"}); res.Header.Get("X-Late") != "yes" {
		t.Errorf("header %v", res.Header)
	}
}

func TestFlushStreamsChunks(t *testing.T) {
	h := host(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.WriteHeader(http.StatusAccepted)
		for i := 0; i < 3; i++ {
			fmt.Fprintf(w, "line %d\n", i)
			w.(http.Flusher).Flush()
		}
		w.Write([]byte("tail"))
	}))
	var chunks []wasmhost.Chunk
	res, err := h.DoStream(context.Background(), wasmhost.Request{Method: "GET", URL: "/"}, func(c wasmhost.Chunk) { chunks = append(chunks, c) })
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 3 || chunks[0].Status != http.StatusAccepted || chunks[0].Header.Get("Content-Type") != "application/x-ndjson" || chunks[1].Status != 0 {
		t.Fatalf("chunks %+v", chunks)
	}
	var got []string
	for _, c := range chunks {
		got = append(got, string(c.Body))
	}
	if strings.Join(got, "|") != "line 0\n|line 1\n|line 2\n" || string(res.Body) != "tail" || res.Status != http.StatusAccepted {
		t.Fatalf("chunks %q, then %d %q", got, res.Status, res.Body)
	}
}

func TestBuildWrapsEachHandlerAndPassesBuildErrors(t *testing.T) {
	h := wasmhost.New("x")
	h.Rebuild(Build(func(root fs.FS) (http.Handler, error) {
		b, err := fs.ReadFile(root, "cfg/name")
		if err != nil {
			return nil, errors.New("no cfg/name")
		}
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write(b) }), nil
	}))
	if _, err := h.Do(context.Background(), wasmhost.Request{Method: "GET", URL: "/"}); err == nil || !strings.Contains(err.Error(), "no cfg/name") {
		t.Errorf("Do after a failed build: %v", err)
	}
	if err := h.Mount("cfg", map[string][]byte{"name": []byte("built")}); err != nil {
		t.Fatal(err)
	}
	if res, _ := h.Do(context.Background(), wasmhost.Request{Method: "GET", URL: "/"}); string(res.Body) != "built" {
		t.Errorf("after a good build: %q", res.Body)
	}
}
