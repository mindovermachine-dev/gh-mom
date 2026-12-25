---
title: GitHub MOM
description: Run configured MOM tasks and waves through GitHub CLI.
sidebar:
  order: 1
redirectFrom: /
---

GitHub MOM is a GitHub CLI extension for running task commands declared in
`mom.inventory.yml` and named waves in `mom.yml`.

```sh
gh mom wave checks deploy
gh mom task build
gh mom fetch
gh mom fetch --sync
```

`wave` runs only the named waves, in argument order. `fetch` resolves current
remote references and refreshes `mom.inventory.lock`; `fetch --sync` uses the
existing lock without resolving newer revisions. Running a task or wave never
changes the lock.

## Project files

Create `mom.yml` with defaults and waves, and `mom.inventory.yml` with task
definitions and optional imports:

```yaml
# mom.yml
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
# mom.inventory.yml
inventory:
  - id: lint
    command: go vet ./...
  - id: test
    command: go test ./...
```

Tasks require nonempty `id` and `command`. Waves and tasks share an ID
namespace. A local `@` import resolves relative to `mom.inventory.yml`. A
GitHub import has the form `@@owner/repo[@ref] inventory-name`; refs default
to `main` and may include `/`. The selected inventory folder is checked at the
repository root first, then under `mom/`.

Local-only projects do not need GitHub authentication, a lock file, or a cache.
Remote projects require `mom.inventory.lock`; downloads are cached under
`.mom.cache/`. Refresh explicitly with `gh mom fetch`; use `gh mom fetch
--sync` to populate missing cache content at already locked revisions.

## Trust and cache limits

Task commands are shell commands. Loading project files, fetching inventories,
and syncing do not execute commands; `gh mom task` and `gh mom wave` do. Only
run projects and imported inventories you trust.

The published MOM Core API accepts a single inventory document from the
provider and caches that document. The GitHub adapter fetches every blob below
the selected folder but returns its `mom.inventory.yml` to Core; Core does not
persist other descendant files. Task commands that depend on those files
therefore need a separate Core capability before they can be reliably used
offline.

## Development

Use the Go 1.24+ dev container, or run `bash scripts/bootstrap.sh` explicitly
in a cloud sandbox. The bootstrap requires `gh`; checks requiring GitHub access
also require working GitHub authentication and network access. The standard
regression command is `bash scripts/test.sh` and writes coverage output to
`/tmp/gh-mom-coverage.out` (override with `COVERAGE_FILE`). Run
`GOWORK=off go build ./...` and `npm ci && npm run build` for the Go and docs
builds. `gh insitu run trunk-worthy` runs the full gate locally and in CI.

For sibling-checkout development, create a shared workspace outside the
repositories, such as `/workspaces/mom/go.work`, containing both modules. CI
always uses `GOWORK=off` and the published `mom-core` version; it does not
require a sibling checkout. Work through the issue branch and `gh tt wrapup`;
the human maintainer runs `gh tt deliver`.
