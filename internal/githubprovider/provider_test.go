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

	mom "github.com/mindovermachine-dev/mom-core"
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

func TestResolvePrefersRootAndRequiresRootInventory(t *testing.T) {
	server := githubServer(t, []treeEntry{
		{Path: "jobs", Type: "tree"},
		{Path: "jobs/mom.inventory.yml", Type: "blob", SHA: "root"},
		{Path: "mom", Type: "tree"},
		{Path: "mom/jobs", Type: "tree"},
		{Path: "mom/jobs/mom.inventory.yml", Type: "blob", SHA: "fallback"},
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
		{Path: "mom", Type: "tree"},
		{Path: "mom/jobs", Type: "tree"},
		{Path: "mom/jobs/mom.inventory.yml", Type: "blob", SHA: "fallback"},
	}, nil)
	provider = testProvider(server)
	_, err = provider.ResolveRemote(context.Background(), "@@acme/project jobs")
	if err == nil || !strings.Contains(err.Error(), `folder "jobs" exists but does not contain mom.inventory.yml`) {
		t.Fatalf("authoritative root folder error = %v", err)
	}
}

func TestResolveFallsBackToMomAndFetchesDescendants(t *testing.T) {
	inventory := []byte("inventory:\n  - id: one\n    command: echo one\n")
	child := []byte("payload")
	var blobRequests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/commits/main"):
			_ = json.NewEncoder(w).Encode(map[string]string{"sha": commit})
		case strings.HasSuffix(r.URL.Path, "/git/trees/"+commit):
			_ = json.NewEncoder(w).Encode(map[string]any{"tree": []treeEntry{
				{Path: "mom", Type: "tree"},
				{Path: "mom/jobs", Type: "tree"},
				{Path: "mom/jobs/mom.inventory.yml", Type: "blob", SHA: "root"},
				{Path: "mom/jobs/scripts", Type: "tree"},
				{Path: "mom/jobs/scripts/run.sh", Type: "blob", SHA: "child"},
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
	if location.Folder != "mom/jobs" {
		t.Fatalf("selected folder = %q", location.Folder)
	}
	got, err := provider.FetchRemote(context.Background(), location)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(inventory) {
		t.Fatalf("inventory = %q", got)
	}
	if len(blobRequests) != 2 || !contains(blobRequests, "root") || !contains(blobRequests, "child") {
		t.Fatalf("fetched blob SHAs = %v", blobRequests)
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
	if _, err := provider.FetchRemote(context.Background(), mom.RemoteLocation{
		ProviderIdentity: providerIdentity, InventoryIdentity: "acme/project:jobs",
		Folder: "../jobs", Revision: commit,
	}); err == nil {
		t.Fatal("unsafe folder succeeded")
	}
	if _, err := provider.FetchRemote(context.Background(), mom.RemoteLocation{
		ProviderIdentity: providerIdentity, InventoryIdentity: "acme/project:jobs",
		Folder: "jobs", Revision: "branch",
	}); err == nil {
		t.Fatal("mutable revision succeeded")
	}
}

func githubServer(t *testing.T, tree []treeEntry, blobs map[string][]byte) *httptest.Server {
	t.Helper()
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
