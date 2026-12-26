package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/mindovermachine-dev/gh-insitu/internal/githubprovider"
	insitu "github.com/mindovermachine-dev/insitu-core"
)

const usage = `Usage:
  gh insitu wave <wave-id> [<wave-id>...]
  gh insitu task <task-id>
  gh insitu fetch [--sync]

Run configured InSitu tasks and waves, or refresh/sync remote inventories.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, ".", githubprovider.New()))
}

func run(args []string, stdout, stderr io.Writer, projectDir string, provider insitu.RemoteProvider) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprint(stdout, usage)
		return 0
	}
	if containsHelp(args[1:]) {
		fmt.Fprint(stdout, usage)
		return 0
	}

	ctx := context.Background()
	switch args[0] {
	case "wave":
		if len(args) < 2 {
			fmt.Fprint(stderr, usage)
			return 2
		}
		project, err := loadProject(ctx, projectDir, provider)
		if err != nil {
			return reportError(stderr, err)
		}
		result := insitu.RunWaves(ctx, project, args[1:]...)
		return reportResult(stdout, stderr, result)
	case "task":
		if len(args) != 2 || args[1] == "" {
			fmt.Fprint(stderr, usage)
			return 2
		}
		project, err := loadProject(ctx, projectDir, provider)
		if err != nil {
			return reportError(stderr, err)
		}
		return reportResult(stdout, stderr, insitu.RunTask(ctx, project, args[1]))
	case "fetch":
		if len(args) > 2 || (len(args) == 2 && args[1] != "--sync") {
			fmt.Fprint(stderr, usage)
			return 2
		}
		options, err := projectOptions(projectDir, provider)
		if err != nil {
			return reportError(stderr, err)
		}
		if len(args) == 2 {
			err = insitu.Sync(ctx, options)
		} else {
			err = insitu.RefreshLock(ctx, options)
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

func projectOptions(projectDir string, provider insitu.RemoteProvider) (insitu.Options, error) {
	if strings.TrimSpace(projectDir) == "" {
		return insitu.Options{}, errors.New("project directory must be specified")
	}
	controlDir := filepath.Join(projectDir, ".insitu")
	for _, name := range []string{"insitu.yml", "insitu.inventory.yml", "insitu.inventory.lock"} {
		_, err := os.Stat(filepath.Join(controlDir, name))
		if err == nil {
			return insitu.Options{ProjectDir: controlDir, Provider: provider}, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return insitu.Options{}, fmt.Errorf("inspect control file %q: %w", filepath.Join(controlDir, name), err)
		}
	}
	return insitu.Options{ProjectDir: projectDir, Provider: provider}, nil
}

func loadProject(ctx context.Context, projectDir string, provider insitu.RemoteProvider) (*insitu.Project, error) {
	options, err := projectOptions(projectDir, provider)
	if err != nil {
		return nil, err
	}
	project, err := insitu.LoadProject(ctx, options)
	if err != nil {
		return nil, err
	}
	project.Dir, err = filepath.Abs(projectDir)
	if err != nil {
		return nil, fmt.Errorf("resolve project directory: %w", err)
	}
	return project, nil
}

func containsHelp(args []string) bool {
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			return true
		}
	}
	return false
}

func reportResult(stdout, stderr io.Writer, result insitu.ExecutionResult) int {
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
