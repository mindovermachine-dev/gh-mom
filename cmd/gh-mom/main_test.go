package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	mom "github.com/mindovermachine-dev/mom-core"
)

func TestRunExecutesNamedWaveAndTask(t *testing.T) {
	dir := project(t, `waves:
  - id: selected
    entries:
      - id: wave-task
  - id: later
    entries:
      - id: later-task
`, `inventory:
  - id: wave-task
    command: printf wave-output
  - id: later-task
    command: printf later-output
  - id: standalone
    command: printf task-output
`)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"wave", "selected", "later"}, &stdout, &stderr, dir, nil); code != 0 {
		t.Fatalf("wave exit code = %d, stderr = %q", code, stderr.String())
	}
	if got := stdout.String(); got != "wave-outputlater-output" {
		t.Fatalf("wave output = %q, want selected waves in supplied order", got)
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"task", "standalone"}, &stdout, &stderr, dir, nil); code != 0 {
		t.Fatalf("task exit code = %d, stderr = %q", code, stderr.String())
	}
	if got := stdout.String(); got != "task-output" {
		t.Fatalf("task output = %q, want task-output", got)
	}
}

func TestRunReturnsNonzeroForConfigurationAndExecutionFailures(t *testing.T) {
	dir := project(t, "waves: []\n", `inventory:
  - id: broken
    command: exit 7
`)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"wave", "missing"}, &stdout, &stderr, dir, nil); code == 0 {
		t.Fatal("unknown wave succeeded")
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"task", "broken"}, &stdout, &stderr, dir, nil); code == 0 {
		t.Fatal("failing task succeeded")
	}
	if !strings.Contains(stderr.String(), `task "broken" command "exit 7" failed`) {
		t.Fatalf("execution error missing task context: %q", stderr.String())
	}
}

func TestRefreshSyncAndOfflineCache(t *testing.T) {
	dir := project(t, "waves: []\n", `inventory:
  - "@@owner/repo jobs"
`)
	commandMarker := filepath.Join(dir, "command-ran")
	provider := &testProvider{folder: mom.RemoteFolder{
		"mom.inventory.yml": {Content: []byte("inventory:\n  - id: cached\n    command: printf cached; touch " + commandMarker + "\n")},
	}}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"fetch"}, &stdout, &stderr, dir, provider); code != 0 {
		t.Fatalf("refresh exit code = %d, stderr = %q", code, stderr.String())
	}
	if provider.resolves != 1 || provider.fetches != 1 {
		t.Fatalf("refresh calls = resolve:%d fetch:%d", provider.resolves, provider.fetches)
	}
	if _, err := os.Stat(commandMarker); !os.IsNotExist(err) {
		t.Fatalf("refresh executed imported command, stat error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "mom.inventory.lock")); err != nil {
		t.Fatalf("refresh did not write lock: %v", err)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"fetch", "--sync"}, &stdout, &stderr, dir, provider); code != 0 {
		t.Fatalf("sync exit code = %d, stderr = %q", code, stderr.String())
	}
	if provider.resolves != 1 || provider.fetches != 1 {
		t.Fatalf("sync unexpectedly contacted provider: resolve:%d fetch:%d", provider.resolves, provider.fetches)
	}
	if _, err := os.Stat(commandMarker); !os.IsNotExist(err) {
		t.Fatalf("sync executed imported command, stat error = %v", err)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"task", "cached"}, &stdout, &stderr, dir, nil); code != 0 {
		t.Fatalf("offline task exit code = %d, stderr = %q", code, stderr.String())
	}
	if stdout.String() != "cached" {
		t.Fatalf("offline task output = %q", stdout.String())
	}
	if _, err := os.Stat(commandMarker); err != nil {
		t.Fatalf("task did not execute imported command: %v", err)
	}

	if err := os.WriteFile(filepath.Join(dir, "mom.inventory.yml"), []byte("inventory:\n  - \"@@owner/repo other\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"fetch", "--sync"}, &stdout, &stderr, dir, provider); code == 0 {
		t.Fatal("sync accepted stale lock")
	}
	if !strings.Contains(stderr.String(), "does not match") {
		t.Fatalf("stale-lock error missing: %q", stderr.String())
	}
}

func TestImportedFolderRunsOfflineFromCacheAndProjectTaskUsesProjectDir(t *testing.T) {
	dir := project(t, "waves: []\n", `inventory:
  - id: project-cwd
    command: pwd
  - "@@owner/repo jobs"
`)
	provider := &testProvider{folder: mom.RemoteFolder{
		"mom.inventory.yml": {Content: []byte("inventory:\n  - id: cached\n    command: ./scripts/run.sh\n")},
		"payload.txt":       {Content: []byte("offline payload\n")},
		"scripts/run.sh":    {Content: []byte("printf '%s\\n' \"$PWD\"; cat payload.txt\n"), Executable: true},
	}}

	var stdout, stderr bytes.Buffer
	if code := run([]string{"fetch"}, &stdout, &stderr, dir, provider); code != 0 {
		t.Fatalf("refresh exit code = %d, stderr = %q", code, stderr.String())
	}
	if provider.resolves != 1 || provider.fetches != 1 {
		t.Fatalf("refresh calls = resolve:%d fetch:%d", provider.resolves, provider.fetches)
	}

	cacheDirs, err := filepath.Glob(filepath.Join(dir, ".mom.cache", "imports", "*.folder", "content"))
	if err != nil || len(cacheDirs) != 1 {
		t.Fatalf("cached folder paths = %v, error = %v", cacheDirs, err)
	}
	lockPath := filepath.Join(dir, "mom.inventory.lock")
	lockBeforeSync, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Dir(cacheDirs[0])); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"fetch", "--sync"}, &stdout, &stderr, dir, provider); code != 0 {
		t.Fatalf("sync exit code = %d, stderr = %q", code, stderr.String())
	}
	if provider.resolves != 1 || provider.fetches != 2 {
		t.Fatalf("sync calls = resolve:%d fetch:%d, want locked refetch without resolution", provider.resolves, provider.fetches)
	}
	lockAfterSync, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(lockAfterSync) != string(lockBeforeSync) {
		t.Fatal("sync changed the remote lock")
	}
	cacheDirs, err = filepath.Glob(filepath.Join(dir, ".mom.cache", "imports", "*.folder", "content"))
	if err != nil || len(cacheDirs) != 1 {
		t.Fatalf("synced folder paths = %v, error = %v", cacheDirs, err)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"task", "project-cwd"}, &stdout, &stderr, dir, nil); code != 0 {
		t.Fatalf("project task exit code = %d, stderr = %q", code, stderr.String())
	}
	if got := strings.TrimSpace(stdout.String()); got != dir {
		t.Fatalf("project task cwd = %q, want project directory %q", got, dir)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"task", "cached"}, &stdout, &stderr, dir, nil); code != 0 {
		t.Fatalf("offline imported task exit code = %d, stderr = %q", code, stderr.String())
	}
	want := cacheDirs[0] + "\noffline payload\n"
	if got := stdout.String(); got != want {
		t.Fatalf("offline imported task output = %q, want cached-folder output %q", got, want)
	}
	if provider.resolves != 1 || provider.fetches != 2 {
		t.Fatalf("provider calls after offline execution = resolve:%d fetch:%d", provider.resolves, provider.fetches)
	}
}

func TestRefreshRejectsMalformedRemoteInventoryWithoutWritingLock(t *testing.T) {
	dir := project(t, "waves: []\n", `inventory:
  - "@@owner/repo jobs"
`)
	provider := &testProvider{folder: mom.RemoteFolder{
		"mom.inventory.yml": {Content: []byte("not: [valid")},
	}}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"fetch"}, &stdout, &stderr, dir, provider); code == 0 {
		t.Fatal("refresh accepted malformed inventory content")
	}
	if _, err := os.Stat(filepath.Join(dir, "mom.inventory.lock")); !os.IsNotExist(err) {
		t.Fatalf("malformed refresh left lock file, stat error = %v", err)
	}
}

func TestHelpAndArgumentErrors(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"help"}, &stdout, &stderr, ".", nil); code != 0 || !strings.Contains(stdout.String(), "gh mom wave") {
		t.Fatalf("help result: code=%d stdout=%q", code, stdout.String())
	}
	stdout.Reset()
	if code := run([]string{"task", "--help"}, &stdout, &stderr, ".", nil); code != 0 || !strings.Contains(stdout.String(), "gh mom task") {
		t.Fatalf("task help result: code=%d stdout=%q", code, stdout.String())
	}
	stdout.Reset()
	if code := run([]string{"fetch", "--unknown"}, &stdout, &stderr, ".", nil); code == 0 {
		t.Fatal("invalid fetch argument succeeded")
	}
}

type testProvider struct {
	folder   mom.RemoteFolder
	resolves int
	fetches  int
}

func (p *testProvider) ResolveRemote(_ context.Context, requested string) (mom.RemoteLocation, error) {
	p.resolves++
	return mom.RemoteLocation{
		ProviderIdentity:  "test",
		InventoryIdentity: requested,
		Folder:            "jobs",
		Revision:          "immutable-revision",
	}, nil
}

func (p *testProvider) FetchRemote(_ context.Context, _ mom.RemoteLocation) (mom.RemoteFolder, error) {
	p.fetches++
	return p.folder, nil
}

func project(t *testing.T, config, inventory string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mom.yml"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mom.inventory.yml"), []byte(inventory), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}
