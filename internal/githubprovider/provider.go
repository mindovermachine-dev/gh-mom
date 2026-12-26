package githubprovider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"path"
	"regexp"
	"strings"
	"time"

	insitu "github.com/mindovermachine-dev/insitu-core"
)

const providerIdentity = "github.com"

var (
	repositoryPart = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	commitSHA      = regexp.MustCompile(`^[a-fA-F0-9]{40}$`)
)

// Provider resolves and retrieves remote inventories from GitHub.
type Provider struct {
	Client  *http.Client
	BaseURL string
	Token   func() string
}

// New returns a provider that uses gh auth when a token is available.
func New() *Provider {
	return &Provider{
		Client:  &http.Client{Timeout: 30 * time.Second},
		BaseURL: "https://api.github.com",
		Token:   ghToken,
	}
}

// ResolveRemote resolves @@owner/repo[@ref] inventory-name to a locked commit.
func (p *Provider) ResolveRemote(ctx context.Context, reference string) (insitu.RemoteLocation, error) {
	owner, repo, ref, name, err := parseReference(reference)
	if err != nil {
		return insitu.RemoteLocation{}, err
	}
	var commit struct {
		SHA string `json:"sha"`
	}
	if err := p.getJSON(ctx, owner, repo, "commits/"+url.PathEscape(ref), &commit); err != nil {
		return insitu.RemoteLocation{}, fmt.Errorf("resolve GitHub revision %q: %w", ref, err)
	}
	if !commitSHA.MatchString(commit.SHA) {
		return insitu.RemoteLocation{}, fmt.Errorf("GitHub returned an invalid commit for revision %q", ref)
	}
	entries, err := p.tree(ctx, owner, repo, commit.SHA)
	if err != nil {
		return insitu.RemoteLocation{}, err
	}

	var rootFolder string
	for _, folder := range []string{name, path.Join("insitu", name), path.Join("inventory", name)} {
		if hasTree(entries, folder) {
			rootFolder = folder
			break
		}
	}
	if rootFolder == "" {
		return insitu.RemoteLocation{}, fmt.Errorf("GitHub inventory folder %q was not found at revision %s", name, commit.SHA)
	}
	if inventoryName(entries, rootFolder) == "" {
		return insitu.RemoteLocation{}, fmt.Errorf("GitHub inventory folder %q exists but does not contain insitu.inventory.yml or inventory.yml", rootFolder)
	}
	return insitu.RemoteLocation{
		ProviderIdentity:  providerIdentity,
		InventoryIdentity: owner + "/" + repo + ":" + name,
		Folder:            rootFolder,
		Revision:          strings.ToLower(commit.SHA),
	}, nil
}

// FetchRemote reads every regular file below the selected immutable folder and
// returns its path relative to that folder with its executable bit preserved.
func (p *Provider) FetchRemote(ctx context.Context, location insitu.RemoteLocation) (insitu.RemoteFolder, error) {
	owner, repo, name, err := parseInventoryIdentity(location.InventoryIdentity)
	if err != nil {
		return nil, err
	}
	if location.ProviderIdentity != providerIdentity {
		return nil, fmt.Errorf("unsupported remote provider %q", location.ProviderIdentity)
	}
	if !commitSHA.MatchString(location.Revision) {
		return nil, fmt.Errorf("invalid immutable GitHub revision %q", location.Revision)
	}
	if !safeFolder(location.Folder) {
		return nil, fmt.Errorf("invalid GitHub inventory folder %q", location.Folder)
	}

	entries, err := p.tree(ctx, owner, repo, location.Revision)
	if err != nil {
		return nil, err
	}
	if !hasTree(entries, location.Folder) {
		return nil, fmt.Errorf("GitHub inventory folder %q is missing at locked revision %s", location.Folder, location.Revision)
	}
	inventoryFile := inventoryName(entries, location.Folder)
	if inventoryFile == "" {
		return nil, fmt.Errorf("GitHub inventory folder %q does not contain insitu.inventory.yml or inventory.yml", location.Folder)
	}

	folder := make(insitu.RemoteFolder)
	prefix := location.Folder + "/"
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Path, prefix) {
			continue
		}
		if !safeTreePath(entry.Path) {
			return nil, fmt.Errorf("GitHub returned unsafe inventory path %q", entry.Path)
		}
		relativePath := strings.TrimPrefix(entry.Path, prefix)
		switch entry.Type {
		case "tree":
			if entry.Mode != "040000" && entry.Mode != "40000" {
				return nil, fmt.Errorf("GitHub inventory directory %q has unsupported mode %q", relativePath, entry.Mode)
			}
			continue
		case "commit":
			return nil, fmt.Errorf("GitHub inventory path %q is a submodule, which is unsupported", relativePath)
		case "blob":
			switch entry.Mode {
			case "100644", "100755":
			case "120000":
				return nil, fmt.Errorf("GitHub inventory path %q is a symlink, which is unsupported", relativePath)
			case "160000":
				return nil, fmt.Errorf("GitHub inventory path %q is a submodule, which is unsupported", relativePath)
			default:
				return nil, fmt.Errorf("GitHub inventory path %q has unsupported file mode %q", relativePath, entry.Mode)
			}
		default:
			return nil, fmt.Errorf("GitHub inventory path %q has unsupported tree entry type %q", relativePath, entry.Type)
		}

		content, err := p.blob(ctx, owner, repo, entry.SHA)
		if err != nil {
			return nil, fmt.Errorf("fetch GitHub inventory file %q: %w", relativePath, err)
		}
		folder[relativePath] = insitu.RemoteFile{Content: content, Executable: entry.Mode == "100755"}
	}
	inventory, exists := folder[inventoryFile]
	if !exists || len(inventory.Content) == 0 {
		return nil, fmt.Errorf("GitHub inventory %q has empty or missing %s content", name, inventoryFile)
	}
	return folder, nil
}

type treeEntry struct {
	Path string `json:"path"`
	Mode string `json:"mode"`
	Type string `json:"type"`
	SHA  string `json:"sha"`
}

func (p *Provider) tree(ctx context.Context, owner, repo, revision string) ([]treeEntry, error) {
	var response struct {
		Truncated bool        `json:"truncated"`
		Tree      []treeEntry `json:"tree"`
	}
	endpoint := "git/trees/" + url.PathEscape(revision) + "?recursive=1"
	if err := p.getJSON(ctx, owner, repo, endpoint, &response); err != nil {
		return nil, fmt.Errorf("read GitHub repository tree: %w", err)
	}
	if response.Truncated {
		return nil, errors.New("GitHub repository tree is truncated; cannot safely select the inventory folder")
	}
	return response.Tree, nil
}

func (p *Provider) blob(ctx context.Context, owner, repo, sha string) ([]byte, error) {
	var response struct {
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
	}
	if err := p.getJSON(ctx, owner, repo, "git/blobs/"+url.PathEscape(sha), &response); err != nil {
		return nil, err
	}
	if response.Encoding != "base64" {
		return nil, fmt.Errorf("unsupported GitHub blob encoding %q", response.Encoding)
	}
	content, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(response.Content, "\n", ""))
	if err != nil {
		return nil, fmt.Errorf("decode GitHub blob: %w", err)
	}
	return content, nil
}

func (p *Provider) getJSON(ctx context.Context, owner, repo, endpoint string, target any) error {
	base := strings.TrimRight(p.BaseURL, "/")
	if base == "" {
		base = "https://api.github.com"
	}
	requestURL := base + "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/" + endpoint
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return fmt.Errorf("create GitHub request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if p.Token != nil {
		if token := p.Token(); token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
	}
	client := p.Client
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("GitHub network request failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		switch response.StatusCode {
		case http.StatusUnauthorized:
			return fmt.Errorf("GitHub authentication failed: %s", strings.TrimSpace(string(body)))
		case http.StatusForbidden:
			return fmt.Errorf("GitHub access denied or API rate limit exceeded: %s", strings.TrimSpace(string(body)))
		case http.StatusNotFound:
			return fmt.Errorf("GitHub resource not found (repository, revision, or inventory path): %s", strings.TrimSpace(string(body)))
		default:
			return fmt.Errorf("GitHub API returned %s: %s", response.Status, strings.TrimSpace(string(body)))
		}
	}
	if err := json.NewDecoder(response.Body).Decode(target); err != nil {
		return fmt.Errorf("decode GitHub response: %w", err)
	}
	return nil
}

func ghToken() string {
	command := exec.Command("gh", "auth", "token", "--hostname", "github.com")
	token, err := command.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(token))
}

func parseReference(reference string) (owner, repo, ref, name string, err error) {
	fields := strings.Fields(strings.TrimSpace(reference))
	if len(fields) != 2 || !strings.HasPrefix(fields[0], "@@") {
		return "", "", "", "", fmt.Errorf("invalid GitHub inventory reference %q; expected @@owner/repo[@ref] inventory-name", reference)
	}
	repositoryRef := strings.TrimPrefix(fields[0], "@@")
	slash := strings.IndexByte(repositoryRef, '/')
	if slash < 1 {
		return "", "", "", "", fmt.Errorf("invalid GitHub repository in reference %q", reference)
	}
	owner = repositoryRef[:slash]
	repoAndRef := repositoryRef[slash+1:]
	if !repositoryPart.MatchString(owner) {
		return "", "", "", "", fmt.Errorf("invalid GitHub owner %q", owner)
	}
	repo = repoAndRef
	ref = "main"
	if at := strings.IndexByte(repoAndRef, '@'); at >= 0 {
		repo = repoAndRef[:at]
		ref = repoAndRef[at+1:]
		if strings.TrimSpace(ref) == "" || strings.ContainsAny(ref, " \t\r\n") {
			return "", "", "", "", fmt.Errorf("invalid GitHub revision in reference %q", reference)
		}
	}
	if !repositoryPart.MatchString(repo) {
		return "", "", "", "", fmt.Errorf("invalid GitHub repository %q", repo)
	}
	name = fields[1]
	if !safeComponent(name) {
		return "", "", "", "", fmt.Errorf("invalid GitHub inventory name %q; expected one directory component", name)
	}
	return owner, repo, ref, name, nil
}

func parseInventoryIdentity(identity string) (owner, repo, name string, err error) {
	repository, name, ok := strings.Cut(identity, ":")
	if !ok || !safeComponent(name) {
		return "", "", "", fmt.Errorf("invalid GitHub inventory identity %q", identity)
	}
	owner, repo, ok = strings.Cut(repository, "/")
	if !ok || !repositoryPart.MatchString(owner) || !repositoryPart.MatchString(repo) {
		return "", "", "", fmt.Errorf("invalid GitHub repository identity %q", repository)
	}
	return owner, repo, name, nil
}

func safeComponent(value string) bool {
	return value != "" && value != "." && value != ".." &&
		!strings.ContainsAny(value, `/\:@`) && !strings.ContainsAny(value, " \t\r\n")
}

func safeFolder(folder string) bool {
	if folder == "" || strings.HasPrefix(folder, "/") || strings.Contains(folder, `\`) {
		return false
	}
	for _, component := range strings.Split(folder, "/") {
		if !safeComponent(component) {
			return false
		}
	}
	return path.Clean(folder) == folder
}

func safeTreePath(value string) bool {
	if value == "" || strings.HasPrefix(value, "/") || strings.Contains(value, `\`) {
		return false
	}
	for _, component := range strings.Split(value, "/") {
		if component == "" || component == "." || component == ".." {
			return false
		}
	}
	return path.Clean(value) == value
}

func hasTree(entries []treeEntry, name string) bool {
	for _, entry := range entries {
		if entry.Path == name && entry.Type == "tree" {
			return true
		}
	}
	return false
}

func hasBlob(entries []treeEntry, name string) bool {
	for _, entry := range entries {
		if entry.Path == name && entry.Type == "blob" {
			return true
		}
	}
	return false
}

func inventoryName(entries []treeEntry, folder string) string {
	for _, name := range []string{"insitu.inventory.yml", "inventory.yml"} {
		if hasBlob(entries, path.Join(folder, name)) {
			return name
		}
	}
	return ""
}
