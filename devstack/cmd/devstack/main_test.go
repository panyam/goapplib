package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestNoArgumentsPrintsUsage(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run(nil, nil, &out, &errb); code != 2 || !strings.Contains(errb.String(), "stacks: dbs, lgtm") {
		t.Fatalf("code %d, stderr %q", code, errb.String())
	}
}

func TestUnknownStackFails(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"nope"}, nil, &out, &errb); code != 2 || !strings.Contains(errb.String(), `no stack "nope"`) {
		t.Fatalf("code %d, stderr %q", code, errb.String())
	}
}

// The lgtm script exits 2 with its usage when given no command, so this runs the embedded script
// without docker and checks its status and output come through.
func TestRunsTheScriptAndPassesItsStatus(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"lgtm"}, nil, &out, &errb); code != 2 || !strings.Contains(errb.String(), "lgtm up") {
		t.Fatalf("code %d, stderr %q", code, errb.String())
	}
}
