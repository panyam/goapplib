package devstack

import (
	"os"
	"strings"
	"testing"
)

func TestEachStackEmbedsItsScript(t *testing.T) {
	if len(Stacks()) == 0 {
		t.Fatal("no stacks")
	}
	for _, name := range Stacks() {
		got, err := Script(name)
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(stacks[name])
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Errorf("%s: the embedded script differs from %s", name, stacks[name])
		}
	}
}

func TestScriptNamesTheStacksForAnUnknownOne(t *testing.T) {
	_, err := Script("nope")
	if err == nil || !strings.Contains(err.Error(), "lgtm") {
		t.Fatalf("want an error naming the stacks, got %v", err)
	}
}
