---
title: Installation
description: Build and install the GitHub InSitu CLI extension.
sidebar:
  order: 1
---

## Build from a checkout

Requirements: Go 1.24 or newer and GitHub CLI. From the repository root:

```sh
GOWORK=off go build -o gh-insitu ./cmd/gh-insitu
gh extension install .
```

The GitHub CLI links the local extension to the checkout, so keep the generated
`gh-insitu` executable there. Remove it with `rm gh-insitu` when finished.

After a published release is available, the extension can be installed from
GitHub with `gh extension install mindovermachine-dev/gh-insitu`. To install a
specific release, including a prerelease, add `--pin <tag>`.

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
