package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mindovermachine-dev/gh-insitu/internal/githubprovider"
)

func TestSharedInventoryRunsTaskAndWaveOffline(t *testing.T) {
	const commit = "0123456789abcdef0123456789abcdef01234567"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/commits/main"):
			_ = json.NewEncoder(w).Encode(map[string]string{"sha": commit})
		case strings.HasSuffix(r.URL.Path, "/git/trees/"+commit):
			_ = json.NewEncoder(w).Encode(map[string]any{"tree": []map[string]string{
				{"path": "inventory", "type": "tree", "mode": "040000"},
				{"path": "inventory/gpg-auth", "type": "tree", "mode": "040000"},
				{"path": "inventory/gpg-auth/inventory.yml", "type": "blob", "mode": "100644", "sha": "inventory"},
				{"path": "inventory/gpg-auth/run", "type": "blob", "mode": "100755", "sha": "script"},
			}})
		case strings.HasSuffix(r.URL.Path, "/git/blobs/inventory"):
			content := "inventory:\n  - id: gpg-auth\n    command: ./run\n"
			_ = json.NewEncoder(w).Encode(map[string]string{"encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(content))})
		case strings.HasSuffix(r.URL.Path, "/git/blobs/script"):
			content := "#!/bin/sh\nprintf shared-inventory\n"
			_ = json.NewEncoder(w).Encode(map[string]string{"encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(content))})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	dir := project(t, "waves:\n  - id: setup\n    entries:\n      - id: gpg-auth\n", "inventory:\n  - \"@@owner/repo gpg-auth\"\n")
	provider := &githubprovider.Provider{Client: server.Client(), BaseURL: server.URL}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"fetch"}, &stdout, &stderr, dir, provider); code != 0 {
		t.Fatalf("fetch exit code = %d, stderr = %q", code, stderr.String())
	}
	server.Close()
	for _, args := range [][]string{{"task", "gpg-auth"}, {"wave", "setup"}} {
		stdout.Reset()
		stderr.Reset()
		if code := run(args, &stdout, &stderr, dir, nil); code != 0 {
			t.Fatalf("%v exit code = %d, stderr = %q", args, code, stderr.String())
		}
		if stdout.String() != "shared-inventory" {
			t.Fatalf("%v output = %q", args, stdout.String())
		}
	}
}
