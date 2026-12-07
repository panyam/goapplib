package wasmhost

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func recordTwo(t *testing.T) *SeedRecorder {
	t.Helper()
	rec := NewSeedRecorder()
	ctx := context.Background()
	for k, v := range map[string]string{"board": "parsed board", "layers": "drawn layers"} {
		if err := rec.Put(ctx, k, []byte(v)); err != nil {
			t.Fatal(err)
		}
	}
	return rec
}

func TestASeedRestoresWhatTheRecorderKept(t *testing.T) {
	ctx := context.Background()
	rec := recordTwo(t)
	if got, err := rec.Get(ctx, "board"); err != nil || string(got) != "parsed board" {
		t.Fatalf("the recorder's Get = %q, %v; want what was Put", got, err)
	}
	var into MemCache
	n, err := ApplySeed(ctx, &into, rec.Seed("store-1 v1.4.0"), "store-1 v1.4.0")
	if err != nil || n != 2 {
		t.Fatalf("ApplySeed = %d, %v; want 2 entries", n, err)
	}
	for k, want := range map[string]string{"board": "parsed board", "layers": "drawn layers"} {
		if got, err := into.Get(ctx, k); err != nil || string(got) != want {
			t.Errorf("after the seed, Get(%q) = %q, %v; want %q", k, got, err, want)
		}
	}
}

func TestASeedFromAnotherVersionIsRefusedAndRestoresNothing(t *testing.T) {
	ctx := context.Background()
	var into MemCache
	n, err := ApplySeed(ctx, &into, recordTwo(t).Seed("store-1 v1.4.0"), "store-1 v1.4.1")
	var verr *SeedVersionError
	if n != 0 || !errors.Is(err, ErrSeedVersion) || !errors.As(err, &verr) || verr.Got != "store-1 v1.4.0" || verr.Want != "store-1 v1.4.1" {
		t.Fatalf("ApplySeed across versions = %d, %v; want 0 and a SeedVersionError naming both", n, err)
	}
	if _, err := into.Get(ctx, "board"); !errors.Is(err, ErrMiss) {
		t.Errorf("a refused seed left board in the cache (%v)", err)
	}
}

func TestASeedNeedsAVersionOnBothSides(t *testing.T) {
	ctx := context.Background()
	var into MemCache
	if _, err := ApplySeed(ctx, &into, recordTwo(t).Seed("store-1 v1"), ""); !errors.Is(err, ErrSeedVersion) {
		t.Errorf("a worker with no version took a seed (%v); want ErrSeedVersion", err)
	}
	if _, err := ApplySeed(ctx, &into, recordTwo(t).Seed(""), ""); !errors.Is(err, ErrSeedVersion) {
		t.Errorf("a seed with no version was taken by a worker with none (%v); want ErrSeedVersion", err)
	}
}

func TestABrokenSeedIsAnErrorAndRestoresNothing(t *testing.T) {
	ctx := context.Background()
	seed := recordTwo(t).Seed("v1")
	for name, b := range map[string][]byte{
		"truncated": seed[:len(seed)-3],
		"not a seed": []byte("hello"),
		"empty":     nil,
	} {
		var into MemCache
		if _, err := ApplySeed(ctx, &into, b, "v1"); err == nil || errors.Is(err, ErrSeedVersion) {
			t.Errorf("%s: ApplySeed = %v; want a format error", name, err)
		}
		if _, err := into.Get(ctx, "board"); !errors.Is(err, ErrMiss) {
			t.Errorf("%s: a broken seed put board in the cache", name)
		}
	}
}

func TestSeedHandlerAnswersHowManyItPutOrWhyItRefused(t *testing.T) {
	ctx := context.Background()
	var into MemCache
	h := New("seed-test")
	h.Handle(SeedHandler(&into, "v2"))
	res, err := h.Do(ctx, Request{Method: "POST", URL: "/seed", Body: recordTwo(t).Seed("v2")})
	if err != nil || res.Status != 200 || strings.TrimSpace(string(res.Body)) != `{"put":2}` {
		t.Errorf("a matching seed = %d %q, %v; want 200 {\"put\":2}", res.Status, res.Body, err)
	}
	res, err = h.Do(ctx, Request{Method: "POST", URL: "/seed", Body: recordTwo(t).Seed("v1")})
	if err != nil || res.Status != 409 || !strings.Contains(string(res.Body), `built under \"v1\"`) || !strings.Contains(string(res.Body), `\"v2\"`) {
		t.Errorf("a seed from another version = %d %q, %v; want 409 naming both versions", res.Status, res.Body, err)
	}
	if res, _ := h.Do(ctx, Request{Method: "POST", URL: "/seed", Body: []byte("junk")}); res.Status != 400 {
		t.Errorf("a broken seed = %d; want 400", res.Status)
	}
	if res, _ := h.Do(ctx, Request{Method: "GET", URL: "/seed"}); res.Status != 405 {
		t.Errorf("GET = %d; want 405", res.Status)
	}
}

func TestCachedSeedBuildsOncePerKey(t *testing.T) {
	ctx := context.Background()
	var store MemCache
	builds := 0
	build := func(ctx context.Context, rec Cache) error {
		builds++
		return rec.Put(ctx, "board", []byte("parsed board"))
	}
	key := CacheKey([]byte("v1"), []byte("design sha"))
	first, err := CachedSeed(ctx, &store, key, "v1", build)
	if err != nil {
		t.Fatal(err)
	}
	second, err := CachedSeed(ctx, &store, key, "v1", build)
	if err != nil || string(first) != string(second) || builds != 1 {
		t.Errorf("two CachedSeed calls built %d times (%v); want one build and the same seed", builds, err)
	}
	var into MemCache
	if n, err := ApplySeed(ctx, &into, second, "v1"); n != 1 || err != nil {
		t.Errorf("the cached seed applies %d entries, %v; want 1", n, err)
	}
	if _, err := CachedSeed(ctx, &store, CacheKey([]byte("x")), "v1", func(context.Context, Cache) error { return errors.New("boom") }); err == nil {
		t.Error("a failed build returned no error")
	}
}
