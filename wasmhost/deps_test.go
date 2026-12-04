//go:build !js

package wasmhost

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// A worker that serves through wasmhost's own Handler links no net/http. Importing net/http at all
// costs a wasm worker about 1.7 MB, even when nothing calls it (sdl#127).
func TestAWorkerOnTheOwnHandlerLinksNoNetHTTP(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go list")
	}
	cmd := exec.Command("go", "list", "-deps", "./testdata/nohttp")
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, out)
	}
	for _, p := range strings.Fields(string(out)) {
		if p == "net/http" || strings.HasPrefix(p, "net/http/") || p == "net/textproto" {
			t.Errorf("the worker links %s", p)
		}
	}
}
