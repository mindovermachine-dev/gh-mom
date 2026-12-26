package release_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestReleaseTagValidation(t *testing.T) {
	tests := []struct {
		name    string
		tag     string
		setup   string
		wantErr string
	}{
		{name: "stable", tag: "v1.2.3", setup: "tag"},
		{name: "prerelease", tag: "1.2.3-rc.1+build.2", setup: "tag"},
		{name: "invalid version", tag: "v01.2.3", wantErr: "Invalid semantic version"},
		{name: "invalid prerelease", tag: "v1.2.3-rc.01", wantErr: "Invalid semantic version"},
		{name: "missing tag", tag: "v1.2.3", wantErr: "Release tag does not exist"},
		{name: "wrong checkout", tag: "v1.2.3", setup: "wrong-checkout", wantErr: "Check out release tag"},
		{name: "not on main", tag: "v1.2.3", setup: "not-on-main", wantErr: "is not on origin/main"},
		{name: "dirty checkout", tag: "v1.2.3", setup: "dirty", wantErr: "Release checkout must be clean"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newRepository(t)
			switch tt.setup {
			case "tag":
				git(t, repo, "tag", tt.tag)
			case "wrong-checkout":
				git(t, repo, "tag", tt.tag)
				commitFile(t, repo, "next")
				git(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
			case "not-on-main":
				commitFile(t, repo, "next")
				git(t, repo, "tag", tt.tag)
			case "dirty":
				git(t, repo, "tag", tt.tag)
				writeFile(t, filepath.Join(repo, "untracked"), "change", 0o644)
			}
			output, err := runTask(t, repo, "release-validate-tag", "RELEASE_TAG="+tt.tag)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("validation failed: %v\n%s", err, output)
				}
			} else if err == nil || !strings.Contains(output, tt.wantErr) {
				t.Fatalf("validation error = %v, output = %q; want %q", err, output, tt.wantErr)
			}
		})
	}
}

func TestReleaseValidationIgnoresParentGitEnvironment(t *testing.T) {
	t.Setenv("GIT_DIR", filepath.Join(t.TempDir(), "missing"))
	t.Setenv("GIT_WORK_TREE", t.TempDir())
	t.Setenv("GIT_INDEX_FILE", filepath.Join(t.TempDir(), "index"))
	repo := newRepository(t)
	git(t, repo, "tag", "v1.2.3")
	if output, err := runTask(t, repo, "release-validate-tag", "RELEASE_TAG=v1.2.3"); err != nil {
		t.Fatalf("validation with inherited Git environment: %v\n%s", err, output)
	}
}

func TestPublishReleaseFlagsAndAssets(t *testing.T) {
	tests := []struct {
		name     string
		tag      string
		wantFlag string
		missing  string
		wantErr  string
	}{
		{name: "stable", tag: "v1.2.3"},
		{name: "prerelease", tag: "v1.2.3-rc.1+build.2", wantFlag: "--prerelease"},
		{name: "build metadata", tag: "v1.2.3+build.2", wantFlag: "--draft"},
		{name: "missing Linux asset", tag: "v1.2.3", missing: "gh-insitu-linux-amd64", wantErr: "Missing release binary"},
		{name: "missing Windows asset", tag: "v1.2.3", missing: "gh-insitu-windows-arm64.exe", wantErr: "Missing release binary"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newRepository(t)
			git(t, repo, "tag", tt.tag)
			assets := []string{
				"gh-insitu-linux-amd64", "gh-insitu-linux-arm64",
				"gh-insitu-darwin-amd64", "gh-insitu-darwin-arm64",
				"gh-insitu-windows-amd64.exe", "gh-insitu-windows-arm64.exe",
			}
			for _, asset := range assets {
				if tt.missing == asset {
					continue
				}
				writeFile(t, filepath.Join(repo, "release", asset), "binary", 0o755)
			}
			realGH, err := exec.LookPath("gh")
			if err != nil {
				t.Fatal(err)
			}
			stubDir := t.TempDir()
			capture := filepath.Join(stubDir, "release-args")
			writeFile(t, filepath.Join(stubDir, "gh"), `#!/bin/sh
case "$1" in
  insitu) exec "$REAL_GH" "$@" ;;
  release) printf '%s\n' "$@" > "$GH_CAPTURE" ;;
  *) exit 1 ;;
esac
`, 0o755)
			output, err := runTask(t, repo, "release-publish",
				"RELEASE_TAG="+tt.tag,
				"REAL_GH="+realGH,
				"GH_CAPTURE="+capture,
				"PATH="+stubDir+string(os.PathListSeparator)+os.Getenv("PATH"))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(output, tt.wantErr) {
					t.Fatalf("publish error = %v, output = %q; want %q", err, output, tt.wantErr)
				}
				if _, err := os.Stat(capture); !os.IsNotExist(err) {
					t.Fatalf("release command ran with a missing asset: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("publish failed: %v\n%s", err, output)
			}
			data, err := os.ReadFile(capture)
			if err != nil {
				t.Fatal(err)
			}
			args := "\n" + string(data)
			for _, expected := range append([]string{"release", "create", tt.tag, "--verify-tag", "--generate-notes", "release/version.txt"}, prefixedAssets(assets)...) {
				if !strings.Contains(args, "\n"+expected+"\n") {
					t.Errorf("release arguments missing %q: %s", expected, args)
				}
			}
			for _, flag := range []string{"--draft", "--prerelease"} {
				if got := strings.Contains(args, "\n"+flag+"\n"); got != (tt.wantFlag == flag) {
					t.Errorf("release flag %s present = %t, want %t", flag, got, tt.wantFlag == flag)
				}
			}
			version, err := os.ReadFile(filepath.Join(repo, "release", "version.txt"))
			if err != nil || !strings.Contains(string(version), "Tag: "+tt.tag+"\n") {
				t.Fatalf("version metadata = %q, error = %v", version, err)
			}
		})
	}
}

func TestReleaseBuildCreatesPlatformAssets(t *testing.T) {
	repo := newRepository(t)
	stubDir := t.TempDir()
	writeFile(t, filepath.Join(stubDir, "go"), `#!/bin/sh
test "$1" = build || exit 1
shift
while test "$#" -gt 0; do
  if test "$1" = -o; then
    shift
    printf '%s/%s' "$GOOS" "$GOARCH" > "$1"
    exit 0
  fi
  shift
done
exit 1
`, 0o755)
	output, err := runTask(t, repo, "release-build", "PATH="+stubDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err != nil {
		t.Fatalf("release build failed: %v\n%s", err, output)
	}
	for name, target := range map[string]string{
		"gh-insitu-linux-amd64":       "linux/amd64",
		"gh-insitu-linux-arm64":       "linux/arm64",
		"gh-insitu-darwin-amd64":      "darwin/amd64",
		"gh-insitu-darwin-arm64":      "darwin/arm64",
		"gh-insitu-windows-amd64.exe": "windows/amd64",
		"gh-insitu-windows-arm64.exe": "windows/arm64",
	} {
		data, err := os.ReadFile(filepath.Join(repo, "release", name))
		if err != nil || string(data) != target {
			t.Errorf("%s = %q, error = %v; want %q", name, data, err, target)
		}
	}
}

func TestPrereleaseBootstrapDownloadsAndCachesBinary(t *testing.T) {
	dir := t.TempDir()
	script, err := os.ReadFile(filepath.Join("..", "..", "gh-insitu"))
	if err != nil {
		t.Fatal(err)
	}
	bootstrap := filepath.Join(dir, "gh-insitu")
	writeFile(t, bootstrap, string(script), 0o755)
	stubs := filepath.Join(dir, "stubs")
	writeFile(t, filepath.Join(stubs, "git"), "#!/bin/sh\nprintf v0.1.0-alpha2\n", 0o755)
	writeFile(t, filepath.Join(stubs, "uname"), `#!/bin/sh
case "$1" in
  -s) printf Linux ;;
  -m) printf aarch64 ;;
esac
`, 0o755)
	gh := filepath.Join(stubs, "gh")
	writeFile(t, gh, `#!/bin/sh
test "$1" = release && test "$2" = download || exit 1
while test "$#" -gt 0; do
  case "$1" in
    --dir) dir=$2; shift 2 ;;
    --pattern) asset=$2; shift 2 ;;
    *) shift ;;
  esac
done
printf x >> "$BOOTSTRAP_LOG"
printf '#!/bin/sh\nprintf "%%s" "$*"\n' > "$dir/$asset"
`, 0o755)
	log := filepath.Join(dir, "downloads")
	run := func() string {
		t.Helper()
		cmd := exec.Command(bootstrap, "wave", "check")
		cmd.Env = append(isolatedGitEnv(),
			"GH_PATH="+gh,
			"BOOTSTRAP_LOG="+log,
			"XDG_CACHE_HOME="+filepath.Join(dir, "cache"),
			"PATH="+stubs+string(os.PathListSeparator)+os.Getenv("PATH"))
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("bootstrap failed: %v\n%s", err, output)
		}
		return string(output)
	}
	for range 2 {
		if output := run(); output != "wave check" {
			t.Fatalf("bootstrap output = %q", output)
		}
	}
	data, err := os.ReadFile(log)
	if err != nil || string(data) != "x" {
		t.Fatalf("download log = %q, error = %v; want one download", data, err)
	}

	writeFile(t, gh, "#!/bin/sh\nexit 1\n", 0o755)
	cmd := exec.Command(bootstrap, "wave", "check")
	cmd.Env = append(isolatedGitEnv(),
		"GH_PATH="+gh,
		"XDG_CACHE_HOME="+filepath.Join(dir, "failed-cache"),
		"PATH="+stubs+string(os.PathListSeparator)+os.Getenv("PATH"))
	output, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "failed to download gh-insitu-linux-arm64") {
		t.Fatalf("download error = %v, output = %q", err, output)
	}
}

func TestPrereleaseBootstrapRejectsUntaggedPin(t *testing.T) {
	dir := t.TempDir()
	script, err := os.ReadFile(filepath.Join("..", "..", "gh-insitu"))
	if err != nil {
		t.Fatal(err)
	}
	bootstrap := filepath.Join(dir, "gh-insitu")
	writeFile(t, bootstrap, string(script), 0o755)
	writeFile(t, filepath.Join(dir, ".pin-deadbeef"), "", 0o644)
	stubs := filepath.Join(dir, "stubs")
	writeFile(t, filepath.Join(stubs, "git"), "#!/bin/sh\nexit 1\n", 0o755)
	cmd := exec.Command(bootstrap, "--help")
	cmd.Env = append(isolatedGitEnv(), "PATH="+stubs+string(os.PathListSeparator)+os.Getenv("PATH"))
	output, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "must have a release tag") {
		t.Fatalf("untagged pin error = %v, output = %q", err, output)
	}
}

func TestPrereleaseBootstrapSelectsLatestRelease(t *testing.T) {
	dir := t.TempDir()
	script, err := os.ReadFile(filepath.Join("..", "..", "gh-insitu"))
	if err != nil {
		t.Fatal(err)
	}
	bootstrap := filepath.Join(dir, "gh-insitu")
	writeFile(t, bootstrap, string(script), 0o755)
	stubs := filepath.Join(dir, "stubs")
	writeFile(t, filepath.Join(stubs, "git"), "#!/bin/sh\nexit 1\n", 0o755)
	writeFile(t, filepath.Join(stubs, "uname"), "#!/bin/sh\ncase \"$1\" in -s) echo Linux;; -m) echo x86_64;; esac\n", 0o755)
	gh := filepath.Join(stubs, "gh")
	writeFile(t, gh, "#!/bin/sh\nif [ \"$2\" = list ]; then echo v0.1.0-alpha2; else exit 1; fi\n", 0o755)
	cmd := exec.Command(bootstrap, "--help")
	cmd.Env = append(isolatedGitEnv(),
		"GH_PATH="+gh,
		"XDG_CACHE_HOME="+filepath.Join(dir, "cache"),
		"PATH="+stubs+string(os.PathListSeparator)+os.Getenv("PATH"))
	output, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "failed to download gh-insitu-linux-amd64 for v0.1.0-alpha2") {
		t.Fatalf("latest release error = %v, output = %q", err, output)
	}
}

func prefixedAssets(names []string) []string {
	result := make([]string, len(names))
	for i, name := range names {
		result[i] = "release/" + name
	}
	return result
}

func newRepository(t *testing.T) string {
	t.Helper()
	config, err := os.ReadFile(filepath.Join("..", "..", ".insitu.yml"))
	if err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	git(t, repo, "init", "-b", "main")
	writeFile(t, filepath.Join(repo, ".insitu.yml"), string(config), 0o644)
	writeFile(t, filepath.Join(repo, ".gitignore"), "/release/\n", 0o644)
	commitFile(t, repo, "initial")
	git(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
	return repo
}

func commitFile(t *testing.T, repo, name string) {
	t.Helper()
	writeFile(t, filepath.Join(repo, name), name, 0o644)
	git(t, repo, "add", ".")
	git(t, repo, "-c", "user.name=Release Test", "-c", "user.email=release@example.invalid",
		"-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null", "commit", "-m", name)
}

func git(t *testing.T, repo string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = repo
	cmd.Env = isolatedGitEnv()
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
}

func writeFile(t *testing.T, filename, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filename), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func runTask(t *testing.T, repo, task string, env ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("gh", "insitu", "task", task)
	cmd.Dir = repo
	cmd.Env = append(isolatedGitEnv(), env...)
	output, err := cmd.CombinedOutput()
	return string(output), err
}

func isolatedGitEnv() []string {
	env := make([]string, 0)
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "GIT_") {
			env = append(env, entry)
		}
	}
	return append(env, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
}
