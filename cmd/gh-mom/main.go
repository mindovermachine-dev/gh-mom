package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/mindovermachine-dev/gh-mom/internal/githubprovider"
	mom "github.com/mindovermachine-dev/mom-core"
)

const usage = `Usage:
  gh mom wave <wave-id> [<wave-id>...]
  gh mom task <task-id>
  gh mom fetch [--sync]

Run configured MOM tasks and waves, or refresh/sync remote inventories.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, ".", githubprovider.New()))
}

func run(args []string, stdout, stderr io.Writer, projectDir string, provider mom.RemoteProvider) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprint(stdout, usage)
		return 0
	}
	if containsHelp(args[1:]) {
		fmt.Fprint(stdout, usage)
		return 0
	}

	options := mom.Options{ProjectDir: projectDir, Provider: provider}
	ctx := context.Background()
	switch args[0] {
	case "wave":
		if len(args) < 2 {
			fmt.Fprint(stderr, usage)
			return 2
		}
		project, err := mom.LoadProject(ctx, options)
		if err != nil {
			return reportError(stderr, err)
		}
		result := mom.RunWaves(ctx, project, args[1:]...)
		return reportResult(stdout, stderr, result)
	case "task":
		if len(args) != 2 || args[1] == "" {
			fmt.Fprint(stderr, usage)
			return 2
		}
		project, err := mom.LoadProject(ctx, options)
		if err != nil {
			return reportError(stderr, err)
		}
		return reportResult(stdout, stderr, mom.RunTask(ctx, project, args[1]))
	case "fetch":
		if len(args) > 2 || (len(args) == 2 && args[1] != "--sync") {
			fmt.Fprint(stderr, usage)
			return 2
		}
		var err error
		if len(args) == 2 {
			err = mom.Sync(ctx, options)
		} else {
			err = mom.RefreshLock(ctx, options)
		}
		if err != nil {
			return reportError(stderr, err)
		}
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}

func containsHelp(args []string) bool {
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			return true
		}
	}
	return false
}

func reportResult(stdout, stderr io.Writer, result mom.ExecutionResult) int {
	for _, task := range result.Tasks {
		if task.Stdout != "" {
			_, _ = io.WriteString(stdout, task.Stdout)
		}
		if task.Stderr != "" {
			_, _ = io.WriteString(stderr, task.Stderr)
		}
	}
	if result.Failed() {
		return reportError(stderr, result.Error())
	}
	return 0
}

func reportError(stderr io.Writer, err error) int {
	if err == nil {
		return 0
	}
	var joined interface{ Unwrap() []error }
	if errors.As(err, &joined) {
		parts := make([]string, 0)
		for _, cause := range joined.Unwrap() {
			parts = append(parts, cause.Error())
		}
		fmt.Fprintln(stderr, strings.Join(parts, "\n"))
	} else {
		fmt.Fprintln(stderr, err)
	}
	return 1
}
