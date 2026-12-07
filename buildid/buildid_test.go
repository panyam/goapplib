package buildid

import (
	"os/exec"
	"runtime/debug"
	"strings"
	"testing"
)

func info(settings ...string) *debug.BuildInfo {
	bi := &debug.BuildInfo{}
	for i := 0; i+1 < len(settings); i += 2 {
		bi.Settings = append(bi.Settings, debug.BuildSetting{Key: settings[i], Value: settings[i+1]})
	}
	return bi
}

func TestTheStampedIDWinsOverTheRevision(t *testing.T) {
	if got := resolve("abc.123", info("vcs.revision", "deadbeef", "vcs.modified", "true"), true); got != "abc.123" {
		t.Errorf("resolve with a stamp = %q, want the stamp", got)
	}
}

func TestAnUnstampedBuildIsNamedByItsRevisionOnlyWhenClean(t *testing.T) {
	for _, c := range []struct {
		name string
		bi   *debug.BuildInfo
		ok   bool
		want string
	}{
		{"clean", info("vcs.revision", "deadbeef", "vcs.modified", "false"), true, "deadbeef"},
		{"dirty", info("vcs.revision", "deadbeef", "vcs.modified", "true"), true, ""},
		{"no vcs", info(), true, ""},
		{"no build info", nil, false, ""},
	} {
		if got := resolve("", c.bi, c.ok); got != c.want {
			t.Errorf("%s: resolve = %q, want %q", c.name, got, c.want)
		}
	}
}

// The -X flag the docs give reaches ID in a real binary.
func TestTheLinkerFlagStampsTheID(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a binary")
	}
	out, err := exec.Command("go", "run", "-buildvcs=false", "-ldflags", "-X github.com/panyam/goapplib/buildid.stamped=from-make", "./testdata/printid").CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	if got := strings.TrimSpace(string(out)); got != "from-make" {
		t.Errorf("the stamped binary printed %q, want from-make", got)
	}
}
