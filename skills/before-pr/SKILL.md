---
name: before-pr
description: "Check FACET record drift locally before opening a pull request: compare the branch with its merge base on the target branch, settle every finding in the branch, and only then open the PR. Use before `gh pr create`, before pushing a branch for review, when asked whether a branch is ready for a PR, or when an agent finishes a change that touched anchored source."
---

# Drift check before a pull request

Run this in the branch's own worktree, after the last code change and before
the PR is opened. It replaces nothing in CI; it is the step that keeps a
merged change from arriving on the target branch with records that did not
follow.

## 1. Compare against the branch's own window

Fetch the target branch and take the merge base, so the window is exactly
what this branch adds — not what other people merged since, and not this
worktree's accepted review baseline (that one belongs to `/facet:catch-up`):

```sh
git fetch origin <target>
base=$(git merge-base "origin/<target>" HEAD)
facet drift --baseline "$base" --json
```

Run it from the registry workspace. Check `baseline.status` first, and every
entry under `repositories` when present; a status other than `ok` is not a
clean result. Commit or stash nothing for this — the comparison covers
committed, staged, unstaged and untracked changes.

## 2. Settle every finding in the branch

Read the output by its two kinds of entry. `drift:` lines (JSON: `drift[]`
without `recordChanged`) are open: the record file did not change in this
branch. `followed:` lines (`recordChanged: true`) have their record's contract file
`<id>.yaml` edited in the branch (an extension file alone does not count);
that is still your check to make, because a record edit proves nothing about
whether it covers the code change.

For each id in `drift` (open or followed), read the record and
`git diff "$base" -- <path>`:

- **Behaviour changed** — update the record in this branch with
  `/facet:authoring`: intent, scenarios, verification ids, invalidated
  Knowledge. A renamed or translated test title is a changed verification id.
- **Behaviour unchanged** (refactor, comments, formatting, a shared file whose
  change concerns another record) — no record edit; write one line for the PR
  body: `<record id> — unchanged: <what changed instead>`.

Repair every entry in `referenceChanges` and `staleReferences`; a deletion or
a removed anchor needs the evidence from `$base`. Do not answer owner-only
Knowledge slots — name them as open questions in the PR body.

**Done state:** every `drift` entry is either `followed` (record contract file
edited in the branch) or still `drift:` with its "unchanged" line written for
the PR body. `Clean: no drift is open` appears only when every entry is
`followed`; an entry you settled with a PR-body line stays `drift:` and keeps
the summary from saying Clean, so the PR-body line is the record of it. The
command exits 0 either way; the summary line and `recordChanged` are the
signal, not the exit code. Do not look for an empty `drift` list: against a
chosen baseline it never empties, because the branch's own record edits do not
remove their entries.

Then rerun `facet drift --baseline "$base"`, and run `facet lint --changed`
once as the end-of-work check while the last edits are still uncommitted: it
reports the errors and warnings of the records and anchored files that
changed since HEAD, and nothing about records this branch did not touch. Every
remaining finding must have either a record change in the branch or a line
for the PR body.

## 3. Open the pull request

Add a section to the PR body listing the outcome per record: updated, or
unchanged with its one-line reason. Do not run `facet drift accept` for this
check — acceptance records a worktree's local review after a pull, not a
branch's readiness.
