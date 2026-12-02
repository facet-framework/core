# Changelog

All notable changes to this repository are listed here, newest first. The format
follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions
follow [Semantic Versioning](https://semver.org/). Release candidates may still
change any public API, flag or schema.

## 0.1.0-rc.6

### Added
- `lint.rules` in `.facetrc.yaml` sets the severity of single lint checks
  (`off`, `warning`, `error`), project-wide. Unlisted checks keep their
  built-in severity, an unknown check name is a `config` error of `facet lint` and ignored elsewhere, and
  `--skip` still wins for one run.
- The check `surface-refs-tested` holds the `surface-refs` findings about
  scenarios no test claims through `proves`, so it can be configured apart
  from the grammar and existence findings. It is an error by default, and
  `--skip surface-refs` no longer hides it.
- The experimental check `proves-anchored`, off unless `lint.rules` enables
  it, asks every test file named by a `proves` entry for an
  `@facet-proves:` anchor of that scenario.
- A `data-facet-ref` attribute on a UI element names the feature, and
  optionally the scenarios, it presents:
  `[registry:]feature-id[#scenario-id[,scenario-id…]]`. FACET reads it in
  markup files (HTML, Vue, Svelte, JSX and server templates) and script files
  as an anchor of kind `surface`. It never counts as an implementation
  anchor. Expressions, CSS attribute selectors and commented-out markup are
  skipped.
- The `surface-refs` lint check reports a reference that names an unknown
  registry, feature or scenario, or breaks the grammar in a markup file, as an
  error with file and line. A malformed value in a script file, a reference
  without a scenario to an active record, a repeated scenario and a target
  that is neither active nor planned are warnings.
  Lint findings carry an optional `line`, and the text output prints
  `path:line`.
- The corpus and `facet snapshot` list surfaces under `scan.surfaces` with
  path, line, feature, scenarios and excerpt. The MCP tool `anchor_list`
  returns them under `surfaces`, and the language server answers hover and
  go-to-definition on them. `docs/ANCHOR-GUIDE.md` describes the attribute.
- `facet ui` installs FACET Atlas 0.1.0-rc.5 by default.
- A `workspace` section in `.facetrc.yaml` lists independent product
  checkouts. `facet registries` compares their registries, one column per
  product.
- Schema 0.1 supports BPMN references in `contract.processes` and model
  directory and ownership settings in `.facetrc.yaml`.
- The FACET PreToolUse hook denies writes to modeler-maintained DMN and BPMN
  files and directs the agent to propose the change in the ticket.
- The `spec-authoring` skill helps a product owner write or change a
  `facet-spec`. It asks for the rules as Gherkin scenarios, checks them
  against the existing records and names every statement that no tool
  checks. It ships with a template file.
- `docs/SPEC-GUIDE.md` describes the structure of a `facet-spec`, which
  parts are pinned and which are only read, and how a change travels from
  the spec to lock, records and code.
- `facet spec drift` reports `unpinned` for a unit that an approved file
  gained at the follow branch and that the lock does not pin yet. It applies
  to exact and provenance formats, names the records that reference the
  address or name the file in `lineage.specified_by`, shows the unit's steps
  or text with `--diff`, and fails with `--strict`. The Stop hook reports it
  once per session. New units in draft files are not reported.

### Changed
- The `spec-authoring` skill and `docs/SPEC-GUIDE.md` state that a change to
  an approved spec keeps `status: approved`: merging the change into the
  followed branch is the owner's approval.
- `facet spec update` lists a pin as `changed` only when its steps, context or
  binding changed. Pins that only move to the new follow commit are summarised
  in one `advanced` line per source.
- A project that keeps a copy of the schemas in `docs/facets/schema/` needs
  the new `facet.schema.json` and `facetrc.schema.json` before its records
  use `contract.processes` or its `.facetrc.yaml` uses `maintained_by`.
- The authoring skill, and through it the record-writer, guides agents on
  when to link a DMN decision or BPMN process and how to maintain
  registry-owned models.
- FACET spec §5.4.9 states which parts of a `facet-spec` file are units and
  that nothing outside the `gherkin` blocks is pinned.

### Fixed
- `facet lint` explains the requirement to declare exactly one of `lifecycle`
  or `variants` in a single finding.
- The Stop hook uses the shell tool working directory when routing drift
  notices and names the checkout on each finding.
- Staged lint and the commit gate support tracked symlinks whose targets
  resolve inside the Git snapshot.
- The surface scanner recognizes static references split across lines in
  markup and skips attribute-like text outside opening tags.

## 0.1.0-rc.5

### Added
- `facet ui` installs FACET Atlas 0.1.0-rc.4 by default. It is the first Atlas
  release with a signed manifest.
- `facet ui --update` installs and activates the latest compatible signed
  Atlas release. The launcher checks for updates in the background at most
  once every 24 hours. Use `--no-update-check` for one launch or set
  `FACET_ATLAS_UPDATES=off` to disable background checks. The embedded Atlas
  version remains the minimum and the fallback. `facet ui --atlas-version`
  reports the embedded and active versions and any cached available update.
- `facet lint` reports shared specification cases, Go declarations claimed
  by several records, repeated primary anchors on declarations in different Go files,
  and scenarios with identical normalized steps as informational findings.
  These findings do not affect the exit status and appear under
  `shared_claims` in JSON output.

### Changed
- Core npm packages name https://facet-framework.com/ as their homepage.
- Session hooks and the authoring skill ask for decision records and a separate
  contract scenario for each edge case. SessionStart also shows these rules in
  newly adopted registries without records.

## 0.1.0-rc.4

### Added
- Specification sources: `facet spec lint`, `facet spec update` and
  `facet spec drift` read specification files from
  configured Git sources (FACET Markdown specs, Gherkin `.feature`, Cucumber
  Markdown `.feature.md` and OpenSpec; Spec Kit, Kiro, BMAD and Gauge as
  provenance), compare their scenarios
  with record scenarios, pin them in `docs/facets/spec-lock.yaml` and report
  drift against the followed branch.
- `facet test` runs pinned specification scenarios and reports the execution
  evidence for the record scenarios they specify.
- The Stop hook's drift notice can be switched off with
  `hooks: {drift_notice: off}` in `.facetrc.yaml` or
  `FACET_SKIP_DRIFT_NOTICE=1`. The commit gate refuses an agent's commit that
  sets the config switch.

### Changed
- The Stop hook recommends a work item when specification scenarios drifted.

## 0.1.0-rc.3

### Added
- `facet ui` downloads and verifies the pinned FACET Atlas release on first
  use, then starts the browser reader from the local cache.

## 0.1.0-rc.2

First public release candidate of FACET. Commands, flags, Go APIs, MCP
tools and schemas may still change before 0.1.0.

### Added
- The `facet` command: `init`, `lint`, `drift`, `test`, `docs`, `setup`,
  `mcp`, `lsp`, `version` and the further commands listed by `facet --help`.
- The FACET specification, edition 0.1.0, in `docs/framework/FACET.md`, and
  the JSON schemas in `schema/`.
- An MCP server providing five of the twelve reference tool names in §6.2 of
  the specification (`feature_find`, `feature_get`, `anchor_resolve`,
  `anchor_list`, `registry_validate`) plus record, retrieval, source-view and
  glossary tools.
- A language server for `@facet:` anchors.
- The Go registry library (`registry`) and command assembly (`cli`).
- The Claude Code and Codex plugin, versioned with FACET releases: skills, the `drift-auditor`
  and `record-writer` agent profiles, hooks, MCP and LSP configuration, and the
  `bin/facet` dispatcher, which downloads a release archive and checks it
  against the release's `checksums.txt` before installing it.
- Release archives for Linux, macOS and Windows on amd64 and arm64, with
  SHA-256 checksums and the third-party notices in each archive.
- The npm packages `facet-framework` and `@facet-tools/core` with one platform
  package per binary, published under the npm tag `next`.
- Examples: a minimal Go registry and test-runner projects for Jest, Vitest
  and PHPUnit.
- This repository's FACET registry, linted in CI with the command built from this
  tree.
- Git discovery honours `GIT_CEILING_DIRECTORIES`.
- CONTRIBUTING.md, SECURITY.md, SUPPORT.md and CODE_OF_CONDUCT.md (Contributor
  Covenant 2.1), naming `hello@facet-framework.com` for private reports, CLA
  signing and everything that is not an issue.
- Issue forms with contact links, Dependabot configuration, a CI badge and a
  FACET lint workflow that pins its checkout action by commit.

### Known limitations
- The Go test suite runs on Linux amd64 only. macOS arm64 and Windows amd64
  are built and vetted; all six archives are built and checked to start, but
  the test suite does not run on macOS or Windows.
- The `bin/facet` dispatcher is a POSIX shell script and is not tested on
  Windows.
