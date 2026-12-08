// Package acceptenc reads a request's Accept-Encoding header, for blobs.Handler. It is a copy of
// the root module's internal/acceptenc, since the storage module doesn't import the root module
// (#297). Keep the two in step.
package acceptenc

import (
	"strconv"
	"strings"
)

// Allowed returns the names that header allows, in the order of names, which is the server's order
// of preference. A coding the header gives q=0 is refused. A coding the header leaves out is refused
// too, unless the header has "*" with a q above 0. An empty header allows nothing, so the caller
// sends the plain bytes.
func Allowed(header string, names []string) []string {
	q := map[string]float64{}
	for _, part := range strings.Split(header, ",") {
		token, params, _ := strings.Cut(part, ";")
		token = strings.ToLower(strings.TrimSpace(token))
		if token == "" {
			continue
		}
		q[token] = qvalue(params)
	}
	var out []string
	for _, n := range names {
		v, ok := q[n]
		if !ok {
			v, ok = q["*"]
		}
		if ok && v > 0 {
			out = append(out, n)
		}
	}
	return out
}

// qvalue reads the q parameter of one Accept-Encoding entry. An entry with no q, or one that doesn't
// parse, counts as q=1.
func qvalue(params string) float64 {
	for _, p := range strings.Split(params, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(p), "=")
		if !ok || strings.ToLower(strings.TrimSpace(k)) != "q" {
			continue
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return 1
		}
		return f
	}
	return 1
}
