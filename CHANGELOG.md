# Changelog

All notable changes to this repository are listed here, newest first. The format
follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions
follow [Semantic Versioning](https://semver.org/). Release candidates may still
change any public API, flag or schema.

## 0.1.0-rc.9

### Security
- Release binaries are built with Go 1.27.5, which fixes GO-2026-7052,
  GO-2026-7051, GO-2026-7049 and GO-2026-7038.

### Added
- `.facetrc.yaml` accepts several ADR, BPMN and DMN directories, each with a
  label: `adr.directories`, `bpmn.directories` and `dmn.directories` list
  `{label, path}` entries, and a BPMN or DMN entry may set its own
  `maintained_by`, `tool` and `url` over the section's. `directory` stays the
  short form for one directory; a section sets one form or the other.
  `facet adr propose-status` finds an ADR in any configured directory, and the
  model write guard judges a file by the directory that contains it. Readers
  may show the labels; FACET Atlas reads only the default ADR, BPMN and DMN
  directory until it is built on this Core version.

### Changed
- `facet ui` installs FACET Atlas 0.1.0-rc.7 by default.

## 0.1.0-rc.8

### Breaking
- `.facetrc.yaml` refuses `records`, `schema` and `sources` values that are
  absolute, contain a backslash or any `..` segment, or reach a directory
  outside the repository through a symbolic link. A project that keeps its
  records or sources beside the repository, such as `records: ../shared`,
  fails to load until it moves them into the repository or sets
  `FACET_RECORDS_DIR`, `FACET_SCHEMA_DIR` or `FACET_SOURCE_DIRS` instead; the
  variables may point anywhere.
- A plugin added with `facet plugin add --dev` asks for its grants again. Its
  grant lives beside the link in the plugins directory
  (`<id>.host-grants.json`); an `<id>.grants.json` beside the link is not
  read, and is deleted when the plugin is added again or removed.
- The key named by `embedding.api_key_env` is sent only to an origin the user
  trusts: an origin listed in `FACET_RAG_TRUSTED_ORIGINS` (comma-separated) or
  in `<config dir>/facet/embedding-origins.json`
  (`{"trusted": ["https://host:port"]}`), or a `base_url` set through
  `FACET_EMBEDDING_BASE_URL` or `--embed-url`. No origin is trusted by
  default, hosted APIs and loopback endpoints such as a local Ollama included.
  Any other endpoint is called without the key; when a key is withheld,
  `facet rag index` and `facet rag query` warn on stderr and `rag_query`
  returns a `warning`. A redirect to another origin is refused.

### Security
- Records are read only when they resolve to a regular file inside the
  repository: a record linked out of it, or a FIFO, device or socket named
  like one, stops loading with an error that names the file. Lint, the MCP
  tools, the language server, `facet snapshot` and the docs site share this.
  A record file is at most 1 MiB. Records, extensions, the glossary,
  taxonomy, variant map, `.facetrc.yaml` and the other committed YAML Core
  reads are at most 64 levels deep and one million nodes with every alias
  expanded; anchors, aliases and merge keys within those limits are
  accepted.
- The MCP tools `feature_get`, `read_facet` and `anchor_list` refuse an id
  that is not `domain/capability/feature`, optionally with a registry prefix.
  `anchor_resolve` reads only a regular file inside the repository, refuses
  `..`, backslashes and absolute paths outside it, searches a large file in
  its head only and stops when the call is cancelled.
- Glossary write tools refuse a glossary outside the repository and one whose
  file or parent directory in the branch worktree is a symbolic link, and
  write by replacing the file rather than through it.
- `facet init` refuses, before writing anything, a project in which a
  directory it writes into is a symbolic link, and creates and replaces files
  only below the target directory.
- `bin/facet` keeps a GitHub token off curl and wget command lines and sends
  it only to the origin it was meant for, also when curl follows a redirect.
  The release refuses tag rules that let anyone move a `v*` tag and checks the
  tag again before and after publishing; unsigned Atlas pins
  (`atlas-pin.sh --unsigned`) accept only the Atlas release workflow's
  attestation for the tagged commit.
- A `grants.json` inside the working folder of a `--dev` plugin is never read
  or written, so a change to that folder cannot grant a tool or run a sidecar.
- Checking a plugin folder changes nothing in it. A symlink or other
  non-regular entry in a plugin folder is refused by `facet plugin add`,
  `facet plugin add --dev` and `facet plugin pack`, and `pack` hashes and
  archives the same bytes it read. Only the installed copy of a sidecar is
  made executable.
- `facet plugin remove` and `facet plugin update` accept only a plugin id;
  `.` and `..` are refused.
- Plugin downloads from `https://` and `github:` sources stop at 256 MiB,
  refuse a larger announced length up front, and end after 10 minutes when
  the client sets no deadline of its own.
- Plugin package extraction refuses an archive entry whose path is absolute,
  contains `..`, or otherwise resolves outside the staging directory.
- The language server refuses a message whose `Content-Length` is larger than
  64 MiB before allocating any buffer for it.
- `facet rag index` reads generated documents only inside the repository. A
  generation-manifest subject path that is absolute, contains a `..` segment,
  leads outside the repository through a symlink, or names a FIFO or device is
  skipped like a missing file and never read or sent to the embedding provider.
  Documents larger than 4 MiB are skipped as well. `facet docs check` checks
  manifest subjects and inputs the same way: a path outside the repository,
  a FIFO or device, or a file over 16 MiB is reported as missing or
  unreadable and is not opened.
- A committed `embedding.index` must be a relative path inside the repository;
  an absolute path, `..` or a symlink leading outside stops `facet rag index`,
  `facet rag query` and `rag_query` with an error. `FACET_RAG_INDEX` and
  `--index-path` may place the index anywhere.
- `embedding.dimensions` is limited to 0–16384 and `embedding.batch` to
  0–2048, in the schema and at run time. A chunk is at most 1400 bytes; a
  longer line is cut into parts.
- An index file is refused when its dimensions exceed 16384, when its vectors
  do not fill the rest of the file exactly, or when a vector holds a value
  that is not a finite number.
- `facet serve` checks the size of a response before it builds it:
  `record_get`, `record_sections`, `anchors_list` and `records_search` refuse
  a response over the limit, and `records_find` ends a page early with a
  cursor. Over MCP, a tool result is bounded to 344,064 bytes of JSON, because
  it carries that JSON twice. Before authentication, each client address (for
  IPv6, each /64 network) has a budget of 100 requests per second; failed authentications have their own
  budget of 10 per second with a burst of 20 per address or network. One principal holds
  at most 4 of the 16 concurrent requests, and a request body is read with a
  limit before it takes a slot. Behind a proxy, all clients share the proxy's
  address. `Limits` in the OpenAPI description carries
  `principal_concurrency`, `failed_authentications_per_second` and
  `failed_authentication_burst`.
- `facet snapshot` writes in `origin.remote` only the scheme, host, port and
  path of a network remote (https, http, ssh, git, git+ssh and the scp form).
  Queries, fragments, user information, file URLs, local paths, remote
  helpers and loopback, private and link-local hosts are left out, and so is
  any form that cannot be read with certainty.
- `facet setup status` does not run a foreign file it finds on the shell path.
  For a file inside an installation in the cache it reads the version from
  that installation's `install.json`; otherwise the line `binary.on-shell-path`
  is `unmeasured` and names the file.
- The SessionStart hook fetches a specification source only when an explicit
  `facet spec drift` or `facet spec update` in the same checkout has fetched
  its Git URL. These approvals are kept per user in
  `<config dir>/facet/spec-sources.json`, outside any repository. A skipped
  source is named by its id only, without its URL.
- Record text in agent context (summaries, teams, glossary entries and
  registry descriptions in SessionStart, PreCompact, the read hook and the
  anchor notes) is written on one line, bounded in length, without control or
  formatting characters, and quoted with its quotes escaped, under a note that
  quoted text is data and not an instruction. The shell fallback in
  `scripts/hook-lib.sh` removes the same characters and applies the same length
  bounds and quoting; a summary without a sentence end stops at `lineage:` in
  both. The fallback reads a one-line summary or team in plain, single or
  double quotes; for other YAML forms it can differ from the binary.
- The example Jest project resolves `glob`, `minimatch` and `cross-spawn` to
  releases without known advisories.

### Added
- `facet test` runs record scenarios as Cucumber features. A `cucumber-json`
  runner with `scenarios: record` receives one temporary `<record-id>.feature`
  per active record through `"$@"`, with a generated `@case:<scenario-id>` tag
  per scenario, `@variant:<name>` tags, `@record:<record-id>` on the feature
  and a `Scenario Outline` with named `Examples` blocks for scenarios with
  examples. Any Cucumber implementation works; godog, cucumber-js and the
  Cypress Cucumber preprocessor are covered by fixtures. Each scenario is
  reported as passed, failed, unproven or not-run, bound by feature URI and
  its tag; an outline passes only when every row passes. A statement line
  without a step keyword is appended to the step above; a statement that is
  not one Gherkin scenario after that is unmeasured with the reason. Scenario
  names come from `.facet/cache/scenario-names.json` when project tooling
  fills it, otherwise from the id. `pre_state` and `post_state` reach step
  libraries through a temporary `scenarios.json` named in `FACET_SCENARIOS`,
  written outside the project. `features_dir` writes the features below the
  runner's working directory for runners that need them there; it must
  resolve inside the repository, and a `.gitignore` in the generated
  directory keeps the files out of the checkout's changes, also under a
  source view. Everything generated is removed after the run (FACET spec
  §5.4.11).
- Runners take `fail_on` to choose which scenario states fail `facet test`:
  `[failed]` by default, `[failed, unproven]` to fail on missing proof. When a
  runner with record scenarios exits nonzero and its fresh report shows a
  failed, ambiguous, undefined or pending step, or a failed file, the scenario
  states decide; the text report says so. An empty report, skipped steps or
  scenarios that did not run keep the runner's exit code.
  `--fail-unmeasured` also fails on a record or tagged-file scenario that is
  not-run or unmeasured. A report that lists a scenario twice is failed when
  any listing failed; cucumber-js and the Cypress preprocessor report only a
  retried scenario's last attempt.
- An ignored `.facet/runners.local.yaml` adds runners for one checkout in the
  shape of `.facetrc.yaml`. A name the shared configuration declares, or a
  tracked local file, is an error.
- `facet test` prints a scenario summary line when it reports record
  scenarios or tagged feature files, and `--json` scenario results carry
  `source`, `file` and `runners`.
- Records and contract scenarios take an optional `label`: a short display
  name in the team's language that readers show where they would otherwise
  show the record id or the scenario id. Feature, policy, assumption and
  data-entity records accept it at the top level, and each scenario accepts
  its own. A label is one line of 1 to 120 characters without leading or
  trailing whitespace, Unicode spaces such as a no-break space included, and
  without control characters or line separators; anything else is a schema
  error. The id stays the address: references, anchors, `proves`, test tags
  and URLs use it, and tooling never resolves a reference by label (FACET
  spec §2.2.1). `feature_get` shows the labels in its compact view, and
  `feature_find` matches query words in record and scenario labels, ignoring
  case. The record-editing MCP tools keep labels; `scenario_upsert` takes an
  optional `label` that sets or changes the scenario's label, keeps it when
  left out and removes it when empty. The documentation site's feature
  catalog titles a feature by its label when no `feature_labels` title is
  configured. `schema_version` stays `"0.1"`; existing records stay valid.
  Run `facet init --schemas` to refresh a project's schema copies before
  using it.

### Fixed
- A malformed entry in the `extensions` section of `.facetrc.yaml`, such as
  `media: media` instead of a list, is left out while the configuration
  loads, so every command runs. `facet lint` reports it as a
  `record-extensions` finding on `.facetrc.yaml` that names the entry, and
  the valid suffixes apply.
- A hand-written `.feature` file with `@case:` tags is evidence per scenario:
  each `proves` entry that names the file binds to the scenario tagged with
  its id, and an entry without its tag in the file is unproven.
- Hidden hooks that a Cucumber formatter lists among a scenario's steps count
  as hooks, not as missing source steps, so a complete feature file is
  measured.

## 0.1.0-rc.7

### Added
- `facet lint` warns, under the new check `schema-copies`, about each schema
  file in a registry's schema directory that facet also ships and whose content
  differs, naming the file and this facet's version. The copies `facet init`
  installs stay at the version that wrote them across a Core upgrade, and `facet
  lint` validates against them. Formatting differences, files facet does not
  ship, missing copies, a missing schema directory and a repository that keeps
  its schemas at the root are not reported; the severity follows `lint.rules`
  like any check.
- `facet init --schemas` refreshes only those copies: it replaces each differing
  schema file in the schema directory of every registry, prints the files it
  changed and leaves the specification, lint suite, workflow and configuration
  alone. `-n` previews it; combining it with `--force` is refused. After
  upgrading, run it before using rule options, since `.facetrc.yaml` is checked
  against the project's copy.
- `lint.rules` entries take ESLint's list form beside the bare severity:
  `sizing: [warning, {max_scenarios: 30}]` keeps the severity and a check's
  options in one entry. `sizing` is the first check with an option:
  `max_scenarios` (default `12`) sets how many contract scenarios an active
  record may declare before the check warns. An entry of neither shape, an
  option the check does not accept or a value it cannot take is a `config`
  error, and the entry is ignored as a whole. A second list item for a check
  that takes no options, even `{}`, is a `config` error too. The over-ceiling
  warning names the ceiling and points to the option.
- `lint.rules.glossary-near-miss` takes the options `builtin_inflections`
  (default `true`, switches the built-in inflection rule off) and
  `inflections`, a list of `{term, word}` pairs by which a project declares the
  endings of its language: `{term: "", word: x}` for French `bateau`/`bateaux`,
  `{term: io, word: i}` for Italian `scenario`/`scenari`.
- `lineage.owner.team` accepts `null` for an owner no evidence names; the
  `owner` and `team` keys stay required. `facet lint` reports it as the warning
  `owner-unknown` (configurable under `lint.rules`), and the authoring skill,
  the record-writer agent, the guide and the specification (Lineage) say to
  write `team: null` rather than invent a team. `schema_version` stays `"0.1"`.
- `facet drift` against a chosen baseline prints an entry whose record file
  also changed in that window as `followed`, counts open and followed entries
  apart (`recordChanged` in JSON) and ends in `Clean: no drift is open` when
  none is open. The before-pr skill names that done state.
- `scripts/build-dev.sh` builds a development binary stamped with its own
  checkout's commit.
- Record extensions: a record can be split into its main record `<id>.yaml`
  and extension files `<id>.<suffix>.yaml` next to it. The new `extensions`
  section of `.facetrc.yaml` (also per registry, replacing the project's)
  maps each suffix to the fields it holds: a top-level record property or
  `contract.scenarios.<property>`. Required fields always stay in the main
  record, and a field lives in exactly one place. Without the section nothing
  changes. FACET spec §5.4.10 describes the format.
- Tooling works on the full record (main record merged with its
  extensions); `facet lint` reports a configured field in the main record,
  a field its extension is not assigned, an undeclared suffix, an extension
  without a record, a wrong `extends`, an unknown scenario id and an invalid
  configuration (check `record-extensions`).
- `facet extensions apply` moves every field to its configured file and
  back when a field leaves the configuration, keeping comments; a second run
  changes nothing. A record it cannot rearrange safely is skipped: every other
  record and registry is migrated and listed, and the command then
  exits 1 naming the skipped records.
- The MCP tools `feature_get`, `read_facet`, `feature_find` and `rag_query`
  return main records only and take `include` (a list of suffixes, no
  wildcard) to add extensions; the compact view of `feature_get` lists a
  record's extensions with their sizes. The corpus carries extension files
  in `recordExtensions`, keyed by record path and suffix.
- `facet init` writes a `.facetrc.yaml` with the default extensions
  (`media`, `knowledge`, `provenance`, `defects`) and never replaces an
  existing one, also not with `--force`.
- The MCP tools `scenario_upsert` and `verification_add` adjust an existing
  feature record: the first adds or replaces one contract scenario, the second
  records a test and the scenarios it proves, after checking that the test
  file and the scenarios exist. Both validate the changed record before
  writing, refuse an edit that adds an error, rewrite only the changed lines
  and return a unified diff. Leaving `examples` out keeps an outline's table;
  `examples: []` removes it. Edits are serialised and refused when the file
  changed after it was read, ids are confined to the features directory, and
  CRLF line endings are kept. The Codex plugin runs them without asking.
- Session start and compaction carry a short guide for adjusting an existing
  record: the scenario shape, when a new record is needed, how to record a
  test, and that the authoring skill, `docs/AUTHORING.md` and the schema are
  not needed to add or change a scenario or a test reference. They are the
  path for a new record or record type, lifecycle changes, removing a
  scenario or a verification entry, and edits to intent or knowledge. The
  authoring and record-writer skills cover new records, record types,
  lifecycle changes and edits to intent or knowledge; adding or changing a
  scenario or a test reference uses the MCP tools.
- `facet lint --changed` reports the errors and warnings of what changed since
  HEAD, staged, unstaged or untracked: changed records, changed files, and
  records an anchor in a changed file names before or after the change.
  Findings about records the change did not touch are left out. It cannot be
  combined with `--staged`.
- Contract scenarios may declare `source`: `code-review` when the statement
  was read from the code alone, `owner` when the feature's owner stated or
  confirmed it. A passing test on a `code-review` scenario shows only that the
  code does what the code does. `owner` names nobody; the review of the change
  that writes it is its only attribution. `facet sources [<feature>...]`
  lists every scenario by source, optionally limited to features or id
  prefixes, with the tests that name it, and `--source code-review` gives the
  scenarios an owner has yet to confirm. Nothing fails a run.
- `anchors.required` and `anchors.exempt` in `.facetrc.yaml` declare which
  files must carry an `@facet:` anchor. The check `missing-anchors` warns for
  each required file without one and for a required pattern that matches no
  scanned file. `facet lint` prints how many required files are anchored and
  `--json` reports it under `checked.anchor_coverage`. A declaration replaces
  `unanchored-hotspots` and `undocumented-directories`.
- `facet update` checks GitHub for a newer Core release, with a matching
  skill for Claude Code and Codex. Opt in to periodic Core checks for
  interactive commands such as `facet ui` through `updates` in `.facetrc.yaml`.
  `facet ui --update` updates Atlas. `facet ui --no-update-check`
  skips both automatic checks.
- FACET's registry MCP server offers a Codex CLI status line provider with
  feature counts. Use `facet setup status --host codex` for Codex setup checks.
- The check `surface-refs-tested` holds the `surface-refs` findings about
  scenarios no test claims through `proves`, so it can be configured apart
  from the grammar and existence findings. It is an error by default.
  `--skip surface-refs` does not skip it.
- A static `data-facet-ref` attribute attaches a feature and its scenarios to
  a UI element. For public source with private product metadata, use a random
  `fref_` token and keep its target in the private registry's
  `surface-refs.json`. Readable references work when source and target share
  the same visibility. Markup and script scans classify these as surfaces,
  separate from implementation anchors. The scanner recognizes static
  references split across lines in markup and skips attribute-like text
  outside opening tags.
- `facet surface-ref new <[registry:]feature-id#scenario-id,…>` checks that
  the target's feature and scenarios exist, draws a random 128-bit `fref_`
  token, adds it to the registry's `surface-refs.json` (creating the file if
  absent, keeping existing entries and the file mode) and prints it;
  `--json` and `--registry` are supported. Concurrent runs of the same user
  on the same machine wait for each other through a lock in a directory only
  that user can write (on Unix, checked and restricted to `0700`); runs
  across users, containers or hosts are not serialized, and one of them can
  drop the other's entry.
- With the private mapping, an opaque token is checked like a readable
  reference: `surface-refs` for its feature and scenarios, `surface-refs-tested`
  for test claims through `proves`. Without the mapping, the new check
  `surface-refs-mapping` reports, as info, that only the token format was
  checked; `lint.rules` can raise it to `error` or turn it `off`.
- The `surface-refs` lint check reports a reference that names an unknown
  registry, feature or scenario, or breaks the grammar in a markup file, as an
  error with file and line. A malformed value in a script file, a reference
  without a scenario to an active record, a repeated scenario and a target
  that is neither active nor planned are warnings.
  Lint findings carry an optional `line`, and the text output prints
  `path:line`.
- The corpus and `facet snapshot` list surfaces under `scan.surfaces` with
  path, line, excerpt and either the readable target or the opaque token.
  The MCP tool `anchor_list` and editor navigation resolve opaque refs when
  the private mapping is available. The snapshot leaves the mapping out.
  `docs/ANCHOR-GUIDE.md` describes the attribute.
- Feature records and contract scenarios may list `media`: images and
  videos referenced by paths relative to the project-wide
  `record_media.directory` in `.facetrc.yaml`.
- The SessionStart hook supplies the most frequent project glossary terms
  with their definitions. `hooks.session_glossary_limit` sets the cap per
  registry (default 100, `0` disables it).
- `facet lint` checks that dependency, policy and assumption targets name
  existing records across the project's registries. The specification names
  one field to author per relationship; existing declarations stay valid.
- `facet ui --global` starts Atlas without reading the working directory's
  FACET configuration or applying its Core pin.

### Changed
- The authoring and knowledge skills, the record-writer agent and the session
  guide tell an agent to correct, in the same change, a Knowledge fact that a
  behaviour change made wrong. Only an answer the code cannot settle is left for
  the owner.
- `facet ui` installs FACET Atlas 0.1.0-rc.6 by default.
- `facet-init`, the plugin's script, runs `facet init` of the plugin's pinned
  Core version, so both write the same tree, `.facetrc.yaml` included. It needs
  network access once when no binary of that version is installed yet.
- `facet defects backfill` writes the `defects` block to the file the
  `extensions` configuration names, such as `<id>.defects.yaml`. The
  `scenario_upsert` and `verification_add` tools refuse to write a field the
  configuration places in an extension and name that file.
- The MCP tool `feature_find` matches each word of the query on its own, in
  ids, intent, scenario ids and statements, example cells, knowledge answers,
  test ids and anchor paths. Records matching every word rank first, then by
  where the words matched. Each result names up to three places that matched,
  with a short snippet. A word search returns 10 results by default.
- The MCP tool `feature_get` returns a compact view by default: intent
  summary, each scenario with the first line of its statement, the tests with
  the scenarios they prove, decision records and the size of each section.
  `full: true` returns the whole parsed record; `facets` returns the named
  parts of it.
- The plugin's session rules ask for one `facet lint --changed` when the work
  is done instead of a lint after each edit, for records to be read through
  the MCP tools rather than with `cat` or `sed`, for a decision record only
  when at least two real alternatives were weighed and the choice binds future
  work, and for anchors only on code the change implements. The Stop hook's
  review notice names `facet lint --changed` as the end-of-work check.
- The record write hook reports only the hard errors of the saved record. The
  sizing question comes from `facet lint --changed`.
- Embedded Core reads of registries, corpus and search index can be bound
  to a caller-approved directory, and index loading is bounded.
- The Stop hook lists a checkout under the review locations only when the
  current response carries a notice for it.
- `NOTICE` states that the FACET name and logo are not licensed under
  Apache-2.0; forks and derived works may not use the logo.
- Updated Go module dependencies; `THIRD_PARTY.json` and
  `THIRD_PARTY_LICENSES/` list the compiled versions.

### Fixed
- `glossary-near-miss` does not report an inflected form of a defined term, such
  as `Records` for `Record`, as a misspelling of it. A rule that knows no
  language reads a word as the term when it is the term plus one to three
  letters that do not repeat the term's last letter, or when it replaces the
  last one or two letters of the term, on a stem of at least four letters, by
  one to three others (`Criterion` to `Criteria`, `Phenomenon` to `Phenomena`,
  `bateau` to `bateaux`). `Classs`, `Recordd` and a term cut short are reported,
  and so is a word whose extra letters include a digit (`Record2`). A lower-case
  inflected form is not judged, so derived words in lower-case prose
  (`recorded`, `ordering`) stay unreported; only the plain lower-case term is a
  case variant. The rule hides some typos at the end of a word, such as `Recorx`
  for `Record`; that is the price of having no language in it.
- `bin/facet-statusline` counts an `<id>.<suffix>.yaml` extension file as part
  of its record, not as a record, matching the Codex status line.
- The scaffolded lint suite prints no ajv strict-mode notes per record, and its
  anchor checks, and the schema check of a project that declares registries,
  fail when `awk` is missing.
- The commit gate's escape-hatch text names both agent hosts, Claude Code and
  Codex.

## 0.1.0-rc.6

### Added
- `lint.rules` in `.facetrc.yaml` sets the severity of single lint checks
  (`off`, `warning`, `error`), project-wide. Unlisted checks keep their
  built-in severity, an unknown check name is a `config` error of `facet lint` and ignored elsewhere, and
  `--skip` still wins for one run.
- The experimental check `proves-anchored`, off unless `lint.rules` enables
  it, asks every test file named by a `proves` entry for an
  `@facet-proves:` anchor of that scenario.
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
