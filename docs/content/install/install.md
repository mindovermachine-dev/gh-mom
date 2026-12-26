---
title: Installation
description: Build and install the GitHub InSitu CLI extension.
sidebar:
  order: 1
---

## Build from a checkout

Requirements: Go 1.24 or newer and GitHub CLI. From the repository root, build
and run the current checkout directly:

```sh
mkdir -p release
GOWORK=off go build -o release/gh-insitu ./cmd/gh-insitu
./release/gh-insitu --help
```

Install the prerelease with
`gh extension install mindovermachine-dev/gh-insitu --pin v0.1.0-alpha2`.
Until a stable release is available, GitHub CLI installs a Git-based
bootstrap, which downloads and caches the appropriate precompiled binary on
first use. Git and a POSIX-compatible `sh` are required for that bootstrap.

Precompiled releases support Linux, macOS, and Windows on amd64 and arm64.
Task execution requires a POSIX-compatible `sh` on `PATH`, including on
Windows.

## Building release binaries

Run `gh insitu run release-build` from a prepared checkout to build all six
binaries in `release/`. The same InSitu task is used by the release workflow.
Go 1.24 or newer is required.

After delivery to `main`, pushing a semantic version tag on a `main` commit
triggers the release workflow. It verifies the tag, runs the shared quality
gate, builds the binaries, and creates a GitHub Release. Tags with a
prerelease suffix create prereleases; tags with build metadata and no
prerelease suffix create drafts. To run the workflow manually, select the
release tag as the workflow ref. Publishing requires repository contents and
commit-status permissions.
