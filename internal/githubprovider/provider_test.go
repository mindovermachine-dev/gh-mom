package githubprovider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	insitu "github.com/mindovermachine-dev/insitu-core"
)

const commit = "0123456789abcdef0123456789abcdef01234567"

func TestParseReferenceAllowsSlashInRefAndDefaultsMain(t *testing.T) {
	owner, repo, ref, name, err := parseReference("@@acme/project@feature/nested jobs")
	if err != nil {
		t.Fatal(err)
	}
	if owner != "acme" || repo != "project" || ref != "feature/nested" || name != "jobs" {
		t.Fatalf("parsed reference = %q %q %q %q", owner, repo, ref, name)
	}
	_, _, ref, _, err = parseReference("@@acme/project jobs")
	if err != nil || ref != "main" {
		t.Fatalf("default ref = %q, error = %v", ref, err)
	}
	for _, invalid := range []string{"@@acme/project", "@@acme/project ../jobs", "@@acme/project a/b"} {
		if _, _, _, _, err := parseReference(invalid); err == nil {
			t.Errorf("parseReference(%q) succeeded", invalid)
		}
	}
}

func TestResolveEscapesSlashesInReferenceURL(t *testing.T) {
	var escapedCommitPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.EscapedPath(), "/commits/"):
			escapedCommitPath = r.URL.EscapedPath()
			_ = json.NewEncoder(w).Encode(map[string]string{"sha": commit})
		case strings.Contains(r.URL.Path, "/git/trees/"):
			_ = json.NewEncoder(w).Encode(map[string]any{"tree": []treeEntry{
				{Path: "jobs", Type: "tree", Mode: "040000"},
				{Path: "jobs/insitu.inventory.yml", Type: "blob", Mode: "100644", SHA: "inventory"},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider := testProvider(server)
	if _, err := provider.ResolveRemote(context.Background(), "@@acme/project@feature/nested jobs"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(escapedCommitPath, "/commits/feature%2Fnested") {
		t.Fatalf("commit request path = %q, want slash escaped as one ref component", escapedCommitPath)
	}
}

func TestResolvePrefersRootAndRequiresRootInventory(t *testing.T) {
	server := githubServer(t, []treeEntry{
		{Path: "jobs", Type: "tree"},
		{Path: "jobs/insitu.inventory.yml", Type: "blob", SHA: "root"},
		{Path: "insitu", Type: "tree"},
		{Path: "insitu/jobs", Type: "tree"},
		{Path: "insitu/jobs/insitu.inventory.yml", Type: "blob", SHA: "fallback"},
	}, map[string][]byte{})
	provider := testProvider(server)
	location, err := provider.ResolveRemote(context.Background(), "@@acme/project@feature/branch jobs")
	if err != nil {
		t.Fatal(err)
	}
	if location.Folder != "jobs" || location.Revision != commit {
		t.Fatalf("location = %#v", location)
	}

	server = githubServer(t, []treeEntry{
		{Path: "jobs", Type: "tree"},
		{Path: "insitu", Type: "tree"},
		{Path: "insitu/jobs", Type: "tree"},
		{Path: "insitu/jobs/insitu.inventory.yml", Type: "blob", SHA: "fallback"},
	}, nil)
	provider = testProvider(server)
	_, err = provider.ResolveRemote(context.Background(), "@@acme/project jobs")
	if err == nil || !strings.Contains(err.Error(), `folder "jobs" exists but does not contain insitu.inventory.yml`) {
		t.Fatalf("authoritative root folder error = %v", err)
	}
}

func TestResolveFallsBackToInSituAndFetchesDescendants(t *testing.T) {
	inventory := []byte("inventory:\n  - id: one\n    command: echo one\n")
	child := []byte("payload")
	var blobRequests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/commits/main"):
			_ = json.NewEncoder(w).Encode(map[string]string{"sha": commit})
		case strings.HasSuffix(r.URL.Path, "/git/trees/"+commit):
			_ = json.NewEncoder(w).Encode(map[string]any{"tree": []treeEntry{
				{Path: "insitu", Type: "tree"},
				{Path: "insitu/jobs", Type: "tree", Mode: "040000"},
				{Path: "insitu/jobs/insitu.inventory.yml", Type: "blob", Mode: "100644", SHA: "root"},
				{Path: "insitu/jobs/scripts", Type: "tree", Mode: "040000"},
				{Path: "insitu/jobs/scripts/run.sh", Type: "blob", Mode: "100755", SHA: "child"},
			}})
		case strings.Contains(r.URL.Path, "/git/blobs/"):
			sha := r.URL.Path[strings.LastIndexByte(r.URL.Path, '/')+1:]
			blobRequests = append(blobRequests, sha)
			content := inventory
			if sha == "child" {
				content = child
			}
			_ = json.NewEncoder(w).Encode(map[string]string{
				"encoding": "base64",
				"content":  base64.StdEncoding.EncodeToString(content),
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	provider := testProvider(server)
	location, err := provider.ResolveRemote(context.Background(), "@@acme/project jobs")
	if err != nil {
		t.Fatal(err)
	}
	if location.Folder != "insitu/jobs" {
		t.Fatalf("selected folder = %q", location.Folder)
	}
	got, err := provider.FetchRemote(context.Background(), location)
	if err != nil {
		t.Fatal(err)
	}
	if string(got["insitu.inventory.yml"].Content) != string(inventory) {
		t.Fatalf("inventory = %q", got["insitu.inventory.yml"].Content)
	}
	if script, ok := got["scripts/run.sh"]; !ok || string(script.Content) != string(child) || !script.Executable {
		t.Fatalf("script file = %#v, want relative path, contents, and executable bit", script)
	}
	if len(blobRequests) != 2 || !contains(blobRequests, "root") || !contains(blobRequests, "child") {
		t.Fatalf("fetched blob SHAs = %v", blobRequests)
	}
}

func TestResolveInventoryDirectoryAndFetchInventoryYAML(t *testing.T) {
	inventory := []byte("inventory:\n  - id: one\n    command: ./run\n")
	server := githubServer(t, []treeEntry{
		{Path: "inventory", Type: "tree"},
		{Path: "inventory/jobs", Type: "tree"},
		{Path: "inventory/jobs/inventory.yml", Type: "blob", SHA: "inventory"},
		{Path: "inventory/jobs/run", Type: "blob", Mode: "100755", SHA: "script"},
	}, map[string][]byte{"inventory": inventory, "script": []byte("#!/bin/sh\nprintf ok\n")})
	defer server.Close()
	provider := testProvider(server)
	location, err := provider.ResolveRemote(context.Background(), "@@acme/project jobs")
	if err != nil {
		t.Fatal(err)
	}
	if location.Folder != "inventory/jobs" {
		t.Fatalf("selected folder = %q", location.Folder)
	}
	folder, err := provider.FetchRemote(context.Background(), location)
	if err != nil {
		t.Fatal(err)
	}
	if string(folder["inventory.yml"].Content) != string(inventory) || !folder["run"].Executable {
		t.Fatalf("fetched folder = %#v", folder)
	}
}

func TestResolvePrefersInSituDirectoryOverInventoryDirectory(t *testing.T) {
	server := githubServer(t, []treeEntry{
		{Path: "insitu/jobs", Type: "tree"},
		{Path: "insitu/jobs/insitu.inventory.yml", Type: "blob", SHA: "preferred"},
		{Path: "inventory/jobs", Type: "tree"},
		{Path: "inventory/jobs/inventory.yml", Type: "blob", SHA: "new"},
	}, nil)
	defer server.Close()
	location, err := testProvider(server).ResolveRemote(context.Background(), "@@acme/project jobs")
	if err != nil {
		t.Fatal(err)
	}
	if location.Folder != "insitu/jobs" {
		t.Fatalf("selected folder = %q", location.Folder)
	}
}

func TestFetchRejectsSymlinksSubmodulesAndUnsafePaths(t *testing.T) {
	tests := []struct {
		name    string
		entry   treeEntry
		message string
	}{
		{
			name:    "symlink",
			entry:   treeEntry{Path: "jobs/link", Type: "blob", Mode: "120000"},
			message: "is a symlink",
		},
		{
			name:    "submodule",
			entry:   treeEntry{Path: "jobs/vendor/repo", Type: "commit", Mode: "160000"},
			message: "is a submodule",
		},
		{
			name:    "unsafe path",
			entry:   treeEntry{Path: "jobs/../outside", Type: "blob", Mode: "100644"},
			message: "unsafe inventory path",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := githubServer(t, []treeEntry{
				{Path: "jobs", Type: "tree"},
				test.entry,
				{Path: "jobs/insitu.inventory.yml", Type: "blob", SHA: "inventory"},
			}, map[string][]byte{"inventory": []byte("inventory: []\n")})
			provider := testProvider(server)
			_, err := provider.FetchRemote(context.Background(), insitu.RemoteLocation{
				ProviderIdentity: providerIdentity, InventoryIdentity: "acme/project:jobs",
				Folder: "jobs", Revision: commit,
			})
			if err == nil || !strings.Contains(err.Error(), test.message) {
				t.Fatalf("FetchRemote error = %v, want %q", err, test.message)
			}
		})
	}
}

func TestProviderSurfacesAuthenticationNetworkAndMalformedResponses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"message":"Bad credentials"}`)
	}))
	provider := testProvider(server)
	_, err := provider.ResolveRemote(context.Background(), "@@acme/project jobs")
	server.Close()
	if err == nil || !strings.Contains(err.Error(), "authentication failed") {
		t.Fatalf("authentication error = %v", err)
	}

	_, err = provider.ResolveRemote(context.Background(), "@@acme/project jobs")
	if err == nil || !strings.Contains(err.Error(), "network request failed") {
		t.Fatalf("network error = %v", err)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "{")
	}))
	defer bad.Close()
	provider = testProvider(bad)
	_, err = provider.ResolveRemote(context.Background(), "@@acme/project jobs")
	if err == nil || !strings.Contains(err.Error(), "decode GitHub response") {
		t.Fatalf("malformed response error = %v", err)
	}
}

func TestResolveReportsMissingRevisionAndTruncatedTree(t *testing.T) {
	missing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/commits/") {
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
			return
		}
		http.NotFound(w, r)
	}))
	provider := testProvider(missing)
	_, err := provider.ResolveRemote(context.Background(), "@@acme/project@missing jobs")
	missing.Close()
	if err == nil || !strings.Contains(err.Error(), "resource not found") {
		t.Fatalf("missing revision error = %v", err)
	}

	truncated := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/commits/") {
			_ = json.NewEncoder(w).Encode(map[string]string{"sha": commit})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"truncated": true, "tree": []treeEntry{}})
	}))
	defer truncated.Close()
	provider = testProvider(truncated)
	_, err = provider.ResolveRemote(context.Background(), "@@acme/project jobs")
	if err == nil || !strings.Contains(err.Error(), "tree is truncated") {
		t.Fatalf("truncated tree error = %v", err)
	}
}

func TestFetchRejectsUnsafeFoldersAndMissingRevision(t *testing.T) {
	provider := New()
	if _, err := provider.FetchRemote(context.Background(), insitu.RemoteLocation{
		ProviderIdentity: providerIdentity, InventoryIdentity: "acme/project:jobs",
		Folder: "../jobs", Revision: commit,
	}); err == nil {
		t.Fatal("unsafe folder succeeded")
	}
	if _, err := provider.FetchRemote(context.Background(), insitu.RemoteLocation{
		ProviderIdentity: providerIdentity, InventoryIdentity: "acme/project:jobs",
		Folder: "jobs", Revision: "branch",
	}); err == nil {
		t.Fatal("mutable revision succeeded")
	}
}

func githubServer(t *testing.T, tree []treeEntry, blobs map[string][]byte) *httptest.Server {
	t.Helper()
	tree = append([]treeEntry(nil), tree...)
	for i := range tree {
		if tree[i].Mode != "" {
			continue
		}
		switch tree[i].Type {
		case "tree":
			tree[i].Mode = "040000"
		case "blob":
			tree[i].Mode = "100644"
		case "commit":
			tree[i].Mode = "160000"
		}
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/commits/"):
			_ = json.NewEncoder(w).Encode(map[string]string{"sha": commit})
		case strings.Contains(r.URL.Path, "/git/trees/"):
			_ = json.NewEncoder(w).Encode(map[string]any{"tree": tree})
		case strings.Contains(r.URL.Path, "/git/blobs/"):
			sha := r.URL.Path[strings.LastIndexByte(r.URL.Path, '/')+1:]
			_ = json.NewEncoder(w).Encode(map[string]string{"encoding": "base64", "content": base64.StdEncoding.EncodeToString(blobs[sha])})
		default:
			http.NotFound(w, r)
		}
	}))
}

func testProvider(server *httptest.Server) *Provider {
	return &Provider{Client: server.Client(), BaseURL: server.URL, Token: func() string { return "test-token" }}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
