---
description: Explore and shape issues through iterative human-AI collaboration using Frame, Explore, Refine, and Commit. Use when issue exploration is useful or explicitly requested before issue-driven development.
metadata:
    github-path: skills/mom-ferc
    github-ref: refs/heads/main
    github-repo: https://github.com/mindovermachine-dev/how-we-work
    github-repo-id: "1328820090"
    github-tree-sha: d73ae64b7b0584439d174d0c6ea7f3eb0be55b10
    mom-kind: workflow
name: mom-ferc
---
# FERC issue collaboration

FERC, inspired by the Center for Hybrid Intelligence at Aarhus University,
keeps human judgment and authorship in charge. Frame, Explore, and Refine are
human-in-the-loop: work together on the issue before implementation. Commit is
human-on-the-loop: the human remains accountable for the delivered outcome.
Use this workflow when exploration is useful or requested, not automatically
for every issue.

## Prepare the issue

- Work in the repository affected by the issue. If `gh mkissue` is unavailable,
  install it with `gh extension install lakruzz/gh-mkissue`; do not pin it.
- For an existing issue, use `gh mkissue pull ISSUE`. For a new issue, use
  `gh mkissue template`. By default, drafts are in `.issues/` at the repository
  root; respect any configured location.
- Inspect existing local drafts before creating or pulling. Preserve them and
  ask before replacing one. Treat the local Markdown as a collaborative draft,
  not as an issue already published on GitHub.
- For a cross-repository solution, prepare a separate issue in each affected
  repository and identify the relationships and dependencies between them.

## Frame

Ask for the context the AI lacks. Define the problem, who is affected,
constraints, desired value, and criteria for success. Record the developing
understanding in the local issue draft; make uncertainties explicit.

## Explore

Offer multiple meaningfully distinct options where there are genuine choices.
Explore their trade-offs and invite human perspectives rather than anchoring on
the first proposal. Avoid inventing alternatives merely to meet a count.

## Refine

Compare options with the human, revisit criteria, and loop back to Explore
whenever the discussion exposes a new choice or uncertainty. Shape each issue
around:

- **Problem:** the concrete need or risk.
- **Solution:** the agreed approach and relevant constraints.
- **Value:** why the outcome matters to the user.
- **Definition of Done:** observable, testable acceptance criteria.

Aim for the smallest practical changeset that an agent can complete without
further human decisions. Surface unresolved decisions rather than guessing.
An explicit human request to create or push the issue signals readiness to
publish; do not infer that permission from exploration alone.

Publish a new issue with `gh mkissue create -f PATH`, or update an existing
issue with `gh mkissue push ISSUE`. Run these in the relevant repository.
Both commands support `--clean` to remove local representation after
successful publication; use `--clean` as default to prevent GitHub issues and local 
representations to get out of sync. You can always retrieve the GH version of the 
issue using `gh mkissue pull ISSUE`.

Push changes the issue description, and issues with comments require `--force`.
Rather than inspecting and diffing the current remote issue and local draft before 
pushing; rely on using `--clean` as default. To avoid having dual representations 
when not necessary. If remote changes or existing comments create a conflict, discuss it with the human
before overwriting. Never use `--force` merely to bypass the safeguard.

## Implement and Commit

Publication does not itself authorize implementation or delivery. Once the
human authorizes implementation, use the repository's issue-driven workflow.
In TakT repositories, use the `mom-takt` skill: `gh tt workon -i ISSUE`
establishes the issue branch, and an authorized `gh tt wrapup -m MESSAGE`
commits and pushes progress. Follow repository-specific instructions where
TakT is not configured.

If implementation needs a human decision, present the choices, wait for the
decision, and record both the choices and the outcome on the relevant issue
with `gh issue comment ISSUE` before continuing.

Commit is the delivery of the chosen outcome, not issue publication. The human
owns and is accountable for delivery. In TakT, `gh tt deliver` creates and
pushes a collapsed ready branch; the repository's configured quality gate may
then advance main. The human runs delivery unless they explicitly authorize
the agent to do so. Do not bypass the ready workflow or assume it succeeded.
