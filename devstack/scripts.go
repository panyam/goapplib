package devstack

import (
	"embed"
	"fmt"
	"sort"
)

//go:embed lgtm/lgtm dbs/dbs
var scripts embed.FS

// stacks maps each stack's name to its script's path in scripts.
var stacks = map[string]string{
	"dbs":  "dbs/dbs",
	"lgtm": "lgtm/lgtm",
}

// Stacks returns the name of every stack, sorted.
func Stacks() []string {
	names := make([]string, 0, len(stacks))
	for n := range stacks {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Script returns the shell script that runs the named stack. It returns an error naming every
// stack when there is no stack by that name.
func Script(name string) ([]byte, error) {
	path, ok := stacks[name]
	if !ok {
		return nil, fmt.Errorf("devstack: no stack %q; the stacks are %v", name, Stacks())
	}
	return scripts.ReadFile(path)
}
