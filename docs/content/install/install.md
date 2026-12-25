---
title: Installation
description: Build and install the GitHub MOM CLI extension.
sidebar:
  order: 1
---

## Build from a checkout

Requirements: Go 1.24 or newer and GitHub CLI. From the repository root:

```sh
GOWORK=off go build -o gh-mom ./cmd/gh-mom
gh extension install .
```

The GitHub CLI links the local extension to the checkout, so keep the generated
`gh-mom` executable there. Remove it with `rm gh-mom` when finished.

After a published release is available, the extension can be installed from
GitHub with `gh extension install mindovermachine-dev/gh-mom`.
