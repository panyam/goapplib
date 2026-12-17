// Command devstack runs one of devstack's stacks by hand, as a stack's .mk runs it:
//
//	go tool devstack lgtm status
//
// It writes the stack's embedded script to a temporary file and runs it with sh, passing the
// remaining arguments, the environment and the standard streams through, and exits with the
// script's status.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/panyam/goapplib/devstack"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintf(stderr, "usage: devstack <stack> <command> [args]\nstacks: %s\n", strings.Join(devstack.Stacks(), ", "))
		return 2
	}
	script, err := devstack.Script(args[0])
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	dir, err := os.MkdirTemp("", "devstack-")
	if err != nil {
		fmt.Fprintln(stderr, "devstack:", err)
		return 1
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, args[0])
	if err := os.WriteFile(path, script, 0o644); err != nil {
		fmt.Fprintln(stderr, "devstack:", err)
		return 1
	}
	cmd := exec.Command("sh", append([]string{path}, args[1:]...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	err = cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exit):
		return exit.ExitCode()
	default:
		fmt.Fprintln(stderr, "devstack:", err)
		return 1
	}
}
