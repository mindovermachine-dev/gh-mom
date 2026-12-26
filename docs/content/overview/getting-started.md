---
title: GitHub InSitu
description: Run configured InSitu tasks and waves through GitHub CLI.
sidebar:
  order: 1
redirectFrom: /
---

GitHub InSitu is a GitHub CLI extension for running task commands declared in
`insitu.inventory.yml` and named waves in `insitu.yml`.

```sh
gh insitu wave checks deploy
gh insitu task build
gh insitu fetch
gh insitu fetch --sync
```

`wave` runs only the named waves, in argument order. `fetch` resolves current
remote references and refreshes `insitu.inventory.lock`; `fetch --sync` uses the
existing lock without resolving newer revisions. Running a task or wave never
changes the lock.

## Project files

Create `.insitu/insitu.yml` with defaults and waves, and
`.insitu/insitu.inventory.yml` with task definitions and optional imports:

```yaml
# .insitu/insitu.yml
defaults:
  timeout: 5m
  die-on-error: true

waves:
  - id: checks
    entries:
      - id: lint
      - id: test
```

```yaml
# .insitu/insitu.inventory.yml
inventory:
  - id: lint
    command: go vet ./...
  - id: test
    command: go test ./...
```

Run `gh insitu` commands from the project root. If any InSitu control file exists in
`.insitu/`, that directory is used for all of them; incomplete configuration
there is an error. When none exist, root-level control files remain supported.
The lock and cache are stored alongside the selected control files.

Tasks require nonempty `id` and `command`. Waves and tasks share an ID
namespace. A local `@` import resolves relative to `insitu.inventory.yml`. A
GitHub import has the form `@@owner/repo[@ref] inventory-name`; refs default
to `main` and may include `/`. The selected inventory folder is checked at the
repository root first, then under `insitu/`, then under `inventory/`. The first
existing folder must contain `insitu.inventory.yml` or `inventory.yml`; when both
exist, `insitu.inventory.yml` takes precedence.

For example, import the shared GPG setup in `.insitu/insitu.inventory.yml`:

```yaml
inventory:
  - "@@mindovermachine-dev/how-we-work gpg-auth"
```

After `gh insitu fetch`, run `gh insitu task gpg-auth`, or add `gpg-auth` to a wave
in `insitu.yml`. The helper configures Git signing when its GPG variables are set;
its cached script must remain available for subsequent Git signing.

Local-only projects do not need GitHub authentication, a lock file, or a cache.
Remote projects require `insitu.inventory.lock`; downloads are cached under
`.insitu.cache/` in the control-file directory. Refresh explicitly with
`gh insitu fetch`; use `gh insitu fetch --sync` to populate missing cache content at
already locked revisions.

Remote inventories cache all regular files beneath the selected folder,
preserving executable permissions. Imported task commands run with that cached
folder as their working directory, so they can use relative paths to
descendant files while offline. Project-local task commands continue to run
from the project directory. Symlinks and submodules in imported folders are
unsupported.

After upgrading from a Core version that cached only the inventory document,
run `gh insitu fetch --sync` to repopulate folder contents at the locked revisions
before running imported tasks offline. `gh insitu fetch` also refreshes the lock
and cache from the current remote references.

## Trust and cache

Task commands are shell commands. Loading project files, fetching inventories,
and syncing do not execute commands; `gh insitu task` and `gh insitu wave` do. Only
run projects and imported inventories you trust. Imported folder files are
cached as regular files; symlinks and submodules are rejected.

## Development

Use the Go 1.24+ dev container, or run `bash scripts/bootstrap.sh` explicitly
in a cloud sandbox. The bootstrap requires `gh`; checks requiring GitHub access
also require working GitHub authentication and network access. The standard
regression command is `bash scripts/test.sh` and writes coverage output to
`/tmp/gh-insitu-coverage.out` (override with `COVERAGE_FILE`). Run
`gh insitu run trunk-worthy` with the
[older InSitu extension](https://github.com/devx-cafe/gh-insitu) for the full
gate locally and in CI; the Go checks use `GOWORK=off` and the
published Core module. Documentation builds require
`npm ci && npm run build`.

For sibling-checkout development, create a shared workspace outside the
repositories, such as `/workspaces/mom/go.work`, containing both modules. Run
Go commands directly with `GOWORK=/workspaces/mom/go.work` to use the sibling
checkout. The full gate does not require a sibling checkout. Work through the
issue branch and `gh tt wrapup`; the human maintainer runs `gh tt deliver`.
