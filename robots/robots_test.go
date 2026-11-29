package robots

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestText_DefaultBlocksAIAgents(t *testing.T) {
	txt := Policy{}.Text()
	ai, rest, ok := strings.Cut(txt, "\n\n")
	if !ok {
		t.Fatalf("robots.txt has one group, want two:\n%s", txt)
	}
	for _, a := range AIAgents {
		if !strings.Contains(ai, "User-agent: "+a+"\n") {
			t.Errorf("the AI group doesn't name %s", a)
		}
	}
	if !strings.HasSuffix(ai, "\nDisallow: /") {
		t.Errorf("the AI group doesn't disallow everything:\n%s", ai)
	}
	if want := "User-agent: *\nDisallow:\n"; rest != want {
		t.Errorf("the default group = %q, want %q", rest, want)
	}
}

func TestAIAgents_LeavesPreviewFetchersAndSearchAlone(t *testing.T) {
	for _, a := range []string{"facebookexternalhit", "Slackbot", "Slackbot-LinkExpanding", "Twitterbot", "Discordbot", "WhatsApp", "TelegramBot", "LinkedInBot", "Googlebot", "Bingbot", "Applebot"} {
		if slices.Contains(AIAgents, a) {
			t.Errorf("AIAgents has %s", a)
		}
	}
}

func TestText_AllowAI(t *testing.T) {
	if got, want := (Policy{AllowAI: true}).Text(), "User-agent: *\nDisallow:\n"; got != want {
		t.Errorf("Text() = %q, want %q", got, want)
	}
}

func TestText_BlockedDisallowAndSitemap(t *testing.T) {
	p := Policy{AllowAI: true, Blocked: []string{"BadBot"}, Disallow: []string{"/auth/", "/api/"}, Sitemap: "https://example.com/sitemap.xml"}
	want := "User-agent: BadBot\nDisallow: /\n\nUser-agent: *\nDisallow: /auth/\nDisallow: /api/\n\nSitemap: https://example.com/sitemap.xml\n"
	if got := p.Text(); got != want {
		t.Errorf("Text() = %q, want %q", got, want)
	}
	if got := (Policy{Blocked: []string{"BadBot"}}).Text(); !strings.Contains(got, "User-agent: GPTBot\n") || !strings.Contains(got, "User-agent: BadBot\nDisallow: /\n") {
		t.Errorf("Blocked replaced AIAgents instead of adding to them:\n%s", got)
	}
}

func TestText_NoIndexDisallowsAll(t *testing.T) {
	p := Policy{NoIndex: true, AllowAI: true, Disallow: []string{"/auth/"}, Sitemap: "https://example.com/sitemap.xml"}
	if got, want := p.Text(), "User-agent: *\nDisallow: /\n"; got != want {
		t.Errorf("Text() = %q, want %q", got, want)
	}
}

func TestServeHTTP(t *testing.T) {
	p := Policy{Disallow: []string{"/api/"}}
	mux := http.NewServeMux()
	mux.Handle("GET /robots.txt", p)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/robots.txt", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != p.Text() {
		t.Errorf("GET /robots.txt = %d %q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
}

func TestWrap(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	for _, c := range []struct {
		p    Policy
		want string
	}{{Policy{}, ""}, {Policy{NoIndex: true}, "noindex, nofollow"}} {
		rec := httptest.NewRecorder()
		c.p.Wrap(ok).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if got := rec.Header().Get("X-Robots-Tag"); got != c.want {
			t.Errorf("NoIndex=%v: X-Robots-Tag = %q, want %q", c.p.NoIndex, got, c.want)
		}
	}
}
