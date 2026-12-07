# FACET Anchor Guide

`@facet:` tags are source-level annotations that link code to feature records. They allow the FACET linter to verify that every `active` record has at least one implementing file — and that every tag in source resolves to a known record.

---

## Tag syntax

```
@facet: <domain>/<capability>/<feature>
@facet-role: primary | related | config | data
```

Both tags appear as comments in the language's native style. `@facet:` comes first, `@facet-role:` immediately after on the next line.

### Roles

| Role | When to use |
|------|-------------|
| `primary` | The main implementation file (handler, service, core function) |
| `related` | A file that touches the feature but is not the main implementation |
| `config` | Configuration, feature flags, environment wiring |
| `data` | Data models, schema definitions, migration files |

Use `primary` on the one or two files that are the authoritative implementation. Use `related` freely on supporting files.

---

## Placement per language

### Go

Place the tag in the block comment or line comment immediately before the function, struct, or method that is the primary entry point.

```go
// @facet: payments/checkout/stripe-session
// @facet-role: primary
func CreateCheckoutSession(ctx context.Context, req *CheckoutRequest) (*Session, error) {
    ...
}
```

For a struct that owns the feature:

```go
// @facet: auth/webauthn/credential-registration
// @facet-role: primary
type WebAuthnService struct {
    ...
}
```

### Rust

```rust
// @facet: vault/crypto/double-ratchet
// @facet-role: primary
pub fn ratchet_encrypt(state: &mut RatchetState, plaintext: &[u8]) -> Vec<u8> {
    ...
}
```

For a struct implementation:

```rust
// @facet: vault/crypto/double-ratchet
// @facet-role: primary
impl DoubleRatchet {
    ...
}
```

### TypeScript / TSX

```typescript
// @facet: notifications/email/delivery-status
// @facet-role: primary
export async function getDeliveryStatus(messageId: string): Promise<DeliveryStatus> {
    ...
}
```

React component:

```tsx
// @facet: dashboard/charts/metric-panel
// @facet-role: primary
export function MetricPanel({ metric }: MetricPanelProps) {
    ...
}
```

### Python

```python
# @facet: analytics/pipeline/event-ingestion
# @facet-role: primary
def ingest_event(event: Event) -> None:
    ...
```

### PHP

Docblock or line comment, directly above the declaration. Inside a docblock
the tag line starts with ` * ` like every other line of it, and the closing
`*/` ends the block — the scanner reads the tag, and the private-anchor filter
lifts the tag lines out together with the empty ` *` line that sets them off
from the description, and puts both back:

```php
<?php

namespace App\Billing;

/**
 * Creates an invoice from a closed order.
 *
 * @facet: billing/invoice/create
 * @facet-role: primary
 */
final class CreateInvoice
{
    // @facet: billing/invoice/numbering
    // @facet-role: related
    public function nextNumber(): string { /* … */ }
}
```

`#` comments work the same way. Never place a tag before `<?php`: anything
before the opening tag is output, not code. PHPUnit's `FooTest.php` counts as
test code for `test-only-anchors` and `unanchored-hotspots` wherever it sits.

### SQL (migrations)

```sql
-- @facet: billing/subscriptions/tier-limits
-- @facet-role: data
CREATE TABLE subscription_tiers (
    ...
);
```

### YAML / Terraform / config files

```yaml
# @facet: infra/database/pgbouncer-pooling
# @facet-role: config
pgbouncer:
  pool_mode: transaction
```

```hcl
# @facet: infra/platform/terraform-provisioning
# @facet-role: primary
resource "aws_rds_cluster" "main" {
  ...
}
```

### Shell scripts

```sh
# @facet: infra/cicd/facet-lint-tooling
# @facet-role: primary
validate_schemas() {
    ...
}
```

---

## Where to place tags in a file

**Top of file** — when the entire file implements one feature:

```go
// @facet: payments/checkout/stripe-session
// @facet-role: primary

package checkout
```

Leave the empty line. In Go, a comment that touches the `package` clause is the
package's documentation: without the empty line, `go doc` and pkg.go.dev open
the package with `@facet: …` lines, and a real package comment below the tags
is run together with them. If the file also carries the package comment, the
tag block comes first, then the empty line, then the package comment directly
above `package`. The same holds for any language whose tooling reads the
comment directly above a declaration as its documentation: keep the tag block a
paragraph of its own. Above a documented Go symbol, an empty line between the
tag block and the doc comment keeps the tags out of the symbol's documentation
altogether; an empty comment line (`//`) keeps them in it as a separate
paragraph. The linter finds the
tag in either position; the empty line only decides what readers of the
generated documentation see.

**Before the relevant function/struct** — when a file spans multiple features (prefer splitting, but this is valid):

```go
// @facet: payments/checkout/stripe-session
// @facet-role: primary
func CreateSession(...) { ... }

// @facet: payments/checkout/session-expiry
// @facet-role: related
func ExpireSession(...) { ... }
```

---

## Opting a file out of scanning

A file that *shows* the tag syntax rather than using it — a test fixture building sample records, a scaffolding template, a generator that emits tags — would otherwise register anchors for features it does not implement.

Put `@facet-ignore-file` within the first ten lines of such a file and the linter skips it entirely:

```go
// This file builds fixtures containing example @facet: tags.
// @facet-ignore-file

package registry_test
```

Prose formats (`.md`, `.rst`, `.adoc`, `.txt`, and similar) are skipped automatically — an anchor in documentation is always an illustration.

The directive is matched against the first ten lines of file content. A literal there — including in code implementing or checking the marker — opts the file out. Build the string from parts in that case:

```go
var ignoreMarker = []byte("@facet-ignore" + "-file")
```

This is the only place the concession is needed, and FACET's own scanner and language server both use it.

---

## Keeping whole file types out of the scan

`@facet-ignore-file` is a per-file decision and needs somewhere to write the marker, which rules out everything that is not text. A repository is usually a third media by file count — rendered audio, images, fonts, compiled output — and every one of those files is opened and read on every scan to look for a tag it cannot contain.

Put those patterns in `.facetignore` at the repository root:

```
*.mp3
*.png
*.woff2
vendor/
```

Syntax is `.gitignore`'s, one pattern per line, applying to the directory it sits in and everything below. FACET reads it in addition to `.gitignore`.

Three things worth knowing:

- **It is not `.gitignore`.** Excluding a file from the scan says nothing about whether it is versioned, which is the whole point: assets belong in the repository and still never need reading.
- **It is FACET's own file, not `.ignore`.** The walker would read `.ignore` too, but that file belongs to ripgrep and its relatives; following it would tie what FACET scans to a setting somebody made for a search tool.
- **Records are never at risk.** They are loaded by their own directory walk, so no pattern here can hide one, not even `*.yaml`. The failure mode is the opposite: exclude a file that does carry anchors and its records become orphans, which the linter reports.

The scaffold (`facet init`, or the plugin's `facet-init`) writes the file empty, because what is irrelevant is a judgement about the repository rather than something a scaffold can know.

---

## Private anchors — tags that never reach a commit

For a repository you do not own, or whose team has not adopted FACET, the
anchors have to be in the source for the registry to work and cannot be in the
source. `facet filter install` resolves that per clone:

```sh
facet filter install
```

It configures a git clean/smudge filter in `.git/config`, writes `* filter=facet`
to `.git/info/attributes`, and keeps a sidecar under `.git/facet/anchors/`.
Nothing in the repository changes. From then on an `@facet:` block you add on
its own lines is lifted out on the way to the index and put back on the way to
the working copy: `git diff` is empty, no commit or push carries it, and no
merge or rebase can conflict on it, because the lines are never there.

Placement is by content. A block sits above a particular line and follows that
line through a pull that moves it. When a pull removes the line, the block is
kept aside and `facet filter status` names it; restore the line and the block
comes back. Anchors the repository already commits pass through untouched.

Three things to know:

- **`git status` may disagree with `git diff`** right after you add an anchor.
  Git judges a file modified by its size before it runs the filter. `git add
  <file>` or `facet filter refresh` clears it; inside a session the write hook
  does so on its own.
- **Line numbers.** The committed file is shorter than the one in your editor
  by the anchor lines above any point. CI output, stack traces and `git blame`
  refer to the committed file.
- **CI and colleagues have no sidecar.** A record anchored only privately lints
  clean in this clone and reports as unanchored anywhere else. This is a tool
  for documenting code you cannot change, not for a shared registry.

`facet filter uninstall` removes what install wrote. The private anchors stay in
the working copy and are ordinary content from then on.

## Files that must not carry anchors

Do not anchor files that are distributed to be copied into other repositories — vendored tooling, scaffolding templates, example snippets. An anchor is a claim that *this* repository implements *this* record; once the file is copied elsewhere, that claim is false and the receiving project's linter fails on a record it never had.

FACET's own `tools/facet-lint/` scripts are the worked example: they are copied verbatim into every consuming project, so they carry no anchors, even though the linter is a real capability of this repository.

## Declaring where anchors belong

Without a declaration, `facet lint` can only guess where an anchor is missing.
`unanchored-hotspots` names a large unanchored file among anchored neighbours,
and `undocumented-directories` names a directory with no anchor at all once a
quarter of the repository is anchored. A small file, or a repository that has
barely started, stays silent.

Declare the area instead, in `.facetrc.yaml`:

```yaml
anchors:
  required:
    - "src/**/*.ts"
    - backend/
  exempt:
    - src/generated/
    - "src/**/index.ts"
```

- Every scanned file matching a `required` pattern and no `exempt` pattern
  should carry at least one `@facet:` anchor. Each one that does not is a
  `missing-anchors` warning; `lint.rules` can raise it to an error.
- The summary adds one line, for example
  `412 of 431 required file(s) anchored (95%), as declared by anchors.required`,
  and `facet lint --json` carries the numbers under `checked.anchor_coverage`.
- Test code, empty files and files opted out with `@facet-ignore-file` or
  `.facetignore` are never required.
- Patterns are repository-relative globs. `**` spans directories, and a
  trailing `/` names a whole directory.
- `sources` still decides what is scanned. A `required` pattern that selects
  no scanned file is reported, because it is either a typo or points outside
  the scan.
- With a declaration, `unanchored-hotspots` and `undocumented-directories` do
  not run. The declaration replaces their guess.
- In a project with several registries, a file that more than one of them
  scans counts once. `facet lint --registry <name>` counts only that
  registry's files.
- Patterns cover the repository itself. Files a source view reads from
  another checkout are not required.

A file counts as anchored when it carries one anchor anywhere. The number says
which files a record claims, not how much of each file it describes, and not
whether the record is still correct.

---

## Repositories with variants

When a repository declares variants — a web and a native client, or a legacy
system and its rewrite — **the tags do not change**. There is no
`@facet-variant:` annotation. A file's variant comes from its path, via
`docs/facets/variants.yaml`.

That is deliberate: an annotation could contradict the directory a file sits in,
and then two sources disagree about the same file. A path cannot lie about where
it is.

One rule has real consequences for where you put anchors: **shared code proves
no variant.** A variant counts as implemented only when an anchor sits in a path
belonging to exactly one variant. Anchor shared code anyway — it is part of the
feature and resolves for navigation and drift detection — but if a feature is
marked `active` on a client, anchor that client's own code too, or the linter
will ask whether anyone can actually reach it.

Full guidance: [`VARIANTS-GUIDE.md`](VARIANTS-GUIDE.md).

In a monorepo declaring several registries, a tag may name the one it
implements for — `@facet: storefront:billing/checkout/coupons` — which matters
only in code the registries share: [`REGISTRIES-GUIDE.md`](REGISTRIES-GUIDE.md).

---

## UI elements: `data-facet-ref`

An `@facet:` tag says where a feature is **built**. A `data-facet-ref`
attribute identifies the UI element that **shows** it. FACET scans the
attribute as an anchor of kind `surface`.

### Opaque references for public source

If the target record is private, place the opaque token directly on the
element. Frameworks render the static attribute as written.

```html
<button data-facet-ref="fref_3q2-7w8kQYKJc9tUEdXv7A">Search</button>
```

Generate a fresh token for each stable target. If a target changes, issue a
new token. Keep the old mapping for as long as old builds need it. A token
contains a 128-bit random value encoded as unpadded Base64url, with a
`fref_` prefix.

`facet surface-ref new` checks the target, draws the token and adds it to
`surface-refs.json` in the registry's records directory, creating the file
when it is absent. It prints the token; `--json` prints the token, target,
registry and mapping file.

```sh
facet surface-ref new workspace/search/palette#open-from-keyboard,search-records
```

The target must name a feature record and only scenarios its
`contract.scenarios` declares. Every call issues a new token, also for a
target that already has one, and existing entries are kept as written.
Concurrent runs of the same user on the same machine wait for each other
through a lock in that user's cache directory (`facet/locks`). Runs across
users, containers or hosts, such as a devcontainer and its Windows host on
one directory, are not serialized: each write stays atomic, but one run can
drop the entry of the other. Without a user cache directory, the lock lives
in `facet-locks-<uid>` in the temporary directory on Unix; on Windows the
command fails instead. On Unix the lock directory must be a directory of the
current user, not a symlink, in a parent that others cannot write unless it
has the sticky bit; it is created with `0700`, an existing one with a looser
mode is restricted to `0700`, anything else is refused with an error naming
it, and the lock file itself is never opened through a symlink. A rewrite
keeps the file's mode, and a
new mapping is created with `0644`. In a
project with several registries, the registry comes from `--registry`, the
target's `registry:` prefix, or the only registry that has the feature.

The mapping can also be written by hand. Draw the token from a
cryptographically secure source and add the entry to `surface-refs.json` in
the selected registry's records directory:

```sh
python3 -c 'import secrets; print("fref_" + secrets.token_urlsafe(16))'
```

```json
{
  "version": 1,
  "refs": {
    "fref_3q2-7w8kQYKJc9tUEdXv7A": "workspace/search/palette#open-from-keyboard,search-records"
  }
}
```

The file holds exactly the keys `version`, the integer `1`, and `refs`, in
lower case and each once. A token may appear once, and a target names each
scenario once. A file that breaks these rules is a lint error and is never
rewritten by `facet surface-ref new`.

Keep this file and the private records out of the public repository and its
build output. A token can be copied or recognized across builds. Access to
the mapping is governed by access to the registry.

Without the mapping, `facet lint` checks the opaque format and reports that
target validation was unavailable, as an info finding of the check
`surface-refs-mapping`. It does not fail the run. A project that requires the
mapping on every lint run raises the check to `error` in `lint.rules`; one that
does not want the note sets it to `off`. With the mapping, lint checks that
every token has an entry and validates its feature and scenarios
(`surface-refs`) and test claims (`surface-refs-tested`) as for a readable
reference. Findings about a mapped token name the token, so its entry can be
found in the mapping. An unreadable or invalid mapping is a `surface-refs`
error.

Editor navigation and the MCP feature lookup use the locally available
mapping. The corpus and `facet snapshot` preserve the token without adding
its resolved target or the mapping.

### Readable references

For sources and metadata with the same visibility, the attribute can carry
the target directly. Its grammar is
`[registry:]feature-id[#scenario-id[,scenario-id…]]`. The scenario IDs are the
ones declared under `contract.scenarios`.

### When to use it

- On the element a reader points at when they ask "which feature is this?" —
  a button, a panel, a form. A browser overlay reads the attribute to show the
  record and the test status of the named scenarios.
- Set the attribute only once the scenario has a test: every scenario it
  names must be claimed by a test through `proves` in the record's
  `verification.unit_tests[]` or `verification.e2e_tests[]`, and a reference
  to the feature alone needs at least one claimed scenario. Write the test and
  its `proves` first, then mark the element. If a test or its `proves` is
  removed later, lint fails on the element.
- Name the scenarios the element takes part in. A reference without `#…` is
  allowed, but it can only be judged as the whole feature, and lint warns about
  it on an `active` record.
- Keep the `@facet:` tag on the implementing code. A surface never counts as
  an implementation anchor: `orphan-records` and `anchor-roles` ignore it, and
  the linter's anchor count does not include it.

### Where it is read

Surfaces are read in **markup files** (`.html`, `.htm`, `.vue`, `.svelte`,
`.astro`, `.jsx`, `.tsx`, and server templates such as `.erb`, `.ejs`, `.hbs`,
`.njk`, `.twig`, `.php`, `.gohtml`, `.jinja`) and in **script files** (`.js`,
`.mjs`, `.cjs`, `.ts`, `.mts`, `.cts`), where templates such as Lit's live in
strings. Other files — Go, Python, YAML and so on — are not read: an
attribute there is data, not an element. Prose files and files carrying
`@facet-ignore-file` are skipped, as for tags.

| Written as | Read |
|---|---|
| `data-facet-ref="…"`, `data-facet-ref='…'` or unquoted `data-facet-ref=…` (HTML, Vue template) | yes |
| the attribute name in any case, such as `DATA-FACET-REF="…"` (HTML is case-insensitive) | yes |
| `data-facet-ref={"…"}`, `data-facet-ref={'…'}` or ``data-facet-ref={`…`}`` without `${…}` (JSX) | yes |
| `data-facet-ref={id}`, ``data-facet-ref={`…${x}`}`` (JSX expression) | no |
| `:data-facet-ref="…"`, `v-bind:data-facet-ref="…"`, `[attr.data-facet-ref]="…"` | no |
| a value containing `{`, `}`, `$`, `<`, `>`, `%` or a backtick (template interpolation) | no |
| a CSS attribute selector, such as `querySelector('[data-facet-ref="…"]')` | no |
| inside an HTML comment `<!-- … -->` or a JSX comment `{/* … */}` | no |

A value written as an expression is only known at render time. The scanner
skips it and lint reports nothing about it — it is not checked at all, so a
wrong id in it stays unnoticed. Write the value as a literal where the element
is declared.

In markup the attribute value can start on a later line, and findings name
the line of the attribute name. In JSX and TSX, attributes on elements inside
JavaScript expressions are scanned, including elements passed as props.
JavaScript strings and comments in JSX and TSX produce no references.
In plain script files the scan works line by line, so an unclosed `<!--`
in a string does not affect later lines.
Write an unquoted value only when nothing follows it but whitespace or `>`:
`data-facet-ref=a/b/c/>` reads the `/` as part of the value.

### What lint checks (`surface-refs`)

| Finding | Severity |
|---|---|
| the value does not follow the grammar, in a markup file | error |
| the value does not follow the grammar, in a script file | warning |
| the registry prefix is not declared | error |
| the feature has no record | error |
| a scenario is not in the record's `contract.scenarios` | error |
| the same scenario is named twice | warning |
| the record is neither `active` nor `planned` (for example `deprecated` or `sunset`) | warning |
| no scenario, and the record is `active` | warning |

Two findings carry their own check name, `surface-refs-tested`, so a project
can set them apart from the findings above in `lint.rules` (default `error`):

| Finding | Severity |
|---|---|
| a named scenario is declared but no test claims it through `proves` | error |
| no scenario is named and no scenario of the feature is claimed through `proves` | error |

A record that is neither `active` nor `planned` is only warned about; its
tests are not asked to stand behind an element that should go.

A malformed value is only a warning in a script file because the attribute
also appears there in strings that are no element — a test asserting on
rendered HTML, a fixture. In a project with several registries, a malformed
value or an undeclared prefix is reported once, not once per registry
scanning the file.

Each finding names the file and line of the attribute. A superseded record
whose active successor exists counts a surface naming it as a leftover, like
anchored code (`superseded-by`). Skip the checks with `--skip surface-refs`, `--skip surface-refs-tested` and `--skip surface-refs-mapping`.
There is no line-level opt-out; a file that must not be judged carries
`@facet-ignore-file`, which also drops its `@facet:` tags.

### Where it shows up

- `facet snapshot` and the corpus list every surface under `scan.surfaces`
  with `path`, `line`, and the attribute line as `excerpt`. A readable ref
  includes `feature` and `scenarios`. An opaque ref includes `token` and no
  resolved feature or scenarios. `--no-excerpts` drops the excerpt.
- The MCP tool `anchor_list` returns them under `surfaces`. If the private
  mapping cannot be read, opaque tokens stay unresolved and `notes` says why.
- The language server answers hover and go-to-definition on the value.

### Production builds

Lint and the snapshot read **source**, not built HTML. A production build may
strip the attribute — for bundle size, or because the ids are internal —
without changing anything FACET checks. An overlay then works only on builds
that keep it.

---

## Claiming a scenario in the test: `@facet-proves:`

An `@facet-proves:` line directly under an `@facet:` tag names the scenarios
of that record the file's code or tests are about, comma-separated:

```go
// @facet: workspace/search/palette
// @facet-proves: open-from-keyboard, search-records
```

`anchor-proves` checks that every id named there is one of the record's
`contract.scenarios`.

### `proves-anchored` (experimental, off by default)

A `verification.*[].proves` entry names a test file and a scenario, but nothing
in the file says so: delete the one test case and the entry keeps passing for as
long as the file exists. `proves-anchored` closes that gap. For every entry
whose test file exists, the file must carry an `@facet:` tag of the same record
followed by an `@facet-proves:` line naming the scenario. A missing anchor is a
finding naming the record, the scenario and the test file. An entry whose file
is missing is `verification-targets`' finding and stays silent here.

The question is asked per file and scenario, not per test case. The name after
`::` in the entry is not looked at, so an anchor anywhere in the file satisfies
every entry of that record naming the scenario in that file. To catch a deleted
test case, place the anchor directly at the test case it stands for, and keep
one test file per scenario where that is practical.

The file is read directly, wherever it lives: inside or outside the registry's
`sources`, in a directory the scan skips. Two kinds of file cannot carry an
anchor and are reported: a prose file (`.md`, `.txt`, …), which is never read
for anchors, and a file carrying `@facet-ignore-file`, which opts out of
anchor reading altogether.

The check is experimental and runs only when a project opts in:

```yaml
# .facetrc.yaml
lint:
  rules:
    proves-anchored: warning   # or error; off is the default
```

Try it with `warning` first: it asks for an anchor in every claimed test file,
which an existing project does not have yet.

---

## How many tags per feature

- At least **one `primary` tag** is required for a record to be `lifecycle: active`.
- There is no upper limit. A cross-cutting feature (logging, tracing, auth middleware) may have dozens of `related` tags.
- A single file may carry tags for multiple features.

---

## Lint detection

The `check-orphan-ids.sh` script scans the whole repository for `@facet:` tags, skipping build and vendor directories (`node_modules`, `target`, `dist`, `.venv`, and similar). It covers the common source extensions for every language in this guide plus most others.

Two environment variables adjust the scan without editing any script:

| Variable | Effect |
|----------|--------|
| `FACET_SOURCE_DIRS` | Space-separated directories to scan, relative to the repo root. Narrows the sweep in a large monorepo. |
| `FACET_SOURCE_EXTS` | Space-separated file extensions to consider. |

Set the same values in your CI workflow so local runs and CI agree.

The regex requires the three-segment format — single-word tags like `@facet: auth` are silently ignored:

```
@facet:[[:space:]]*[a-z][a-z0-9-]*/[a-z][a-z0-9-]*/[a-z][a-z0-9-]+
```

---

## Transitioning a record from `planned` to `active`

1. Add `@facet: <id>` + `@facet-role: primary` to the implementing file(s).
2. Change `lifecycle: planned` → `lifecycle: active` in the record YAML.
3. Run `sh tools/facet-lint/check-orphan-records.sh` — it should no longer report the record.
4. Include both changes in the same PR.
