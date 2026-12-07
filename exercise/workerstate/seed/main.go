//go:build !js

// The server side of the worker-state exercise's seeded visit (goapplib issue 281). It runs the
// toy service natively over a wasmhost.SeedRecorder, opens the exercise's inputs, and writes what
// the worker would have cached as dist/state.seed, under this binary's build id. It also writes
// dist/stale.seed under another id, which the worker must refuse.
package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"

	"github.com/panyam/goapplib/buildid"
	"github.com/panyam/goapplib/exercise/workerstate/service"
	"github.com/panyam/goapplib/wasmhost"
)

func main() {
	if err := write(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
}

func write(dir string) error {
	ctx := context.Background()
	id := buildid.ID()
	// The same inputs the page opens, as web/main.ts's INGEST.
	ingest := `{"peakMB":256,"resultMB":32}`
	build := func(ctx context.Context, rec wasmhost.Cache) error {
		w := httptest.NewRecorder()
		(&service.Service{Cache: rec}).Handler().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/open", strings.NewReader(ingest)))
		if w.Code != http.StatusOK {
			return fmt.Errorf("/open answered %d: %s", w.Code, w.Body)
		}
		return nil
	}
	var store wasmhost.MemCache
	for name, version := range map[string]string{"state.seed": id, "stale.seed": "not-" + id} {
		seed, err := wasmhost.CachedSeed(ctx, &store, wasmhost.CacheKey([]byte(version), []byte(ingest)), version, build)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, name), seed, 0o600); err != nil {
			return err
		}
	}
	return nil
}
