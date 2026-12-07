# FACET in Codex

FACET ships one plugin for two agent hosts, Codex and Claude Code. Both hosts
share the skills, guides, schemas, hook configuration and registry
implementation. Records use the same format and verification rules on either
host. This page covers installation and use in Codex. The
[README](../README.md#claude-code-and-codex) covers Claude Code.

The plugin shares the FACET release version, starting at 0.1.0-rc.2. Use a
Codex CLI with native plugin and hook support.

## Install

First put a native FACET Core 0.x CLI on `PATH`, then set `FACET_BINARY` to
that native executable as described in
[Binary and fallback setup](#binary-and-fallback-setup). Codex uses this CLI
for the registry MCP server; installing the plugin alone does not supply it.

From a terminal, add the FACET marketplace and install its plugin:

```bash
codex plugin marketplace add facet-framework/core
codex plugin add facet@facet-local
```

For a local checkout of this release, use its absolute path instead:

```bash
codex plugin marketplace add /absolute/path/to/core
codex plugin add facet@facet-local
```

The Codex marketplace is named `facet-local`, including when fetched from
GitHub. To fetch a specific Git ref, use
`codex plugin marketplace add facet-framework/core --ref <ref>`. Use a ref
containing the Codex manifests.

Start a new Codex session in the project you want to document. Open `/hooks`
and review and trust FACET's hook definitions. Codex skips untrusted plugin
hooks and requests another review when their definitions change.
[OpenAI's hook documentation](https://learn.chatgpt.com/docs/hooks) describes
this trust flow.

Invoke `$facet:init` for a new project. For a project with existing FACET
records, invoke `$facet:lint` first and use `$facet:migrate` when a schema
migration is needed.

Install the whole plugin package. Copying a `SKILL.md` file alone loses the
relative guide, schema, profile and script paths it uses.

## Invoke skills

Open `/skills` to select an installed skill, or mention its name directly in a
prompt. For example:

```text
$facet:authoring Document the behavior changed by this patch.
$facet:lint Check the records and resolve the reported findings.
$facet:record-writer Write the record for this feature.
```

Codex exposes every FACET action as a skill, and `/skills` is its native
picker. Each host uses its own invocation syntax for the same skill. Shared
instructions, such as a project's agent guidance, may name either form; use
the one for your host from this table. See
[OpenAI's skill documentation](https://learn.chatgpt.com/docs/build-skills)
for skill discovery and distribution.

| Action | Codex | Claude Code |
|--------|-------|-------------|
| Adopt FACET | `$facet:init` | `/facet:init` |
| Write records | `$facet:authoring` | `/facet:authoring` |
| Place source anchors | `$facet:anchoring` | `/facet:anchoring` |
| Validate records | `$facet:lint` | `/facet:lint` |
| Migrate schemas | `$facet:migrate` | `/facet:migrate` |
| Configure project registries | `$facet:registries` | `/facet:registries` |
| Configure variants | `$facet:variants` | `/facet:variants` |
| Maintain taxonomy | `$facet:taxonomy` | `/facet:taxonomy` |
| Generate user documentation | `$facet:knowledge` | `/facet:knowledge` |
| Open Atlas | `$facet:ui` | `/facet:ui` |
| Write a record from a change | `$facet:record-writer` | `/facet:record-writer` |
| Audit drift | `$facet:drift-auditor` | `/facet:drift-auditor` |
| Check for Core updates | `$facet:update` | `/facet:update` |

`$facet:record-writer` and `$facet:drift-auditor` load the role profiles from
`agents/`. Loading one gives the current agent the role's instructions. It
does not register or start a subagent or choose a model, and Codex's own
sandbox and tool policy apply. Delegate only when the user or project
instructions allow it.

## Hooks and registry access

The `.codex-plugin/plugin.json` manifest points at the shared skills, hooks
and MCP configuration.

| Event | FACET behavior in Codex |
|-------|-------------------------|
| SessionStart | Supplies registry context and working rules; restores context after compaction |
| PostToolUse | Checks records and anchors changed through shell or patch tools |
| PreToolUse | Supplies anchored source context before patches and runs lint before recognized Git commits |
| PreCompact | Runs the shared compaction handler. Codex restores working rules through `SessionStart(source=compact)`. |
| Stop | Reports outstanding drift review |
| SessionEnd | Dispatches the end event to an available native binary. Codex caps this hook at three seconds. |

The hooks run the same scripts and binary on both hosts. Codex shell
operations are normalized to Bash hook input, and `apply_patch` changes to
edit input, before the checks run. The shared hook matchers name
`exec_command` and `apply_patch` explicitly. Before a patch, FACET supplies
the relevant record context for anchored source files. The record-size gate
applies to explicit Read events only, not to patch operations or shell reads.
Hook availability depends on Codex enabling hooks and trusting the current
definitions.

Shared skills resolve bundled guides relative to their installed skill
directory, independently of host environment variables.

Codex's `.mcp-codex.json` starts the native `facet` executable from `PATH`
with `mcp --root .`, preserving the session working directory, including a
Git worktree. Codex does not expand plugin-root macros in MCP commands, so
its MCP server has its own configuration file. The registry server supports
record lookup and validation.

The configuration approves the read-only registry lookups (`feature_find`,
`feature_get`, `read_facet`, `anchor_resolve`, `anchor_list`, `rag_query`,
`source_view_get`, `glossary_get`, `glossary_list`) and the two record edits
`scenario_upsert` and `verification_add`. Each of those changes one existing
record file in the working tree, as a patch to it would, and only after the
changed record passed validation; the change shows up in `git diff` and goes
through review like any other.
Under `approval_policy = "never"`, as in `codex exec`, Codex refuses every
MCP call that needs approval, and an agent falls back to reading the record
files through the shell. Tools that write the glossary still ask, and so does
`registry_validate`: it lints the whole registry, and an agent checks its own
work at the end with `facet lint --changed`, which reports only what the
change touched.

## Binary and fallback setup

A FACET 1.x binary is a previous product line: the dispatcher passes it over,
and it is not a supported CLI for this plugin. Run the plugin's `bin/facet`
dispatcher once. It downloads the Core release archive
`facet_<version>_<os>_<arch>.tar.gz` (`.zip` on Windows) from the `v<version>`
release of `facet-framework/core`, verifies it against that release's
`checksums.txt` before unpacking, and installs it under its cache. Then point
Codex at the binary it installed:

```bash
bin/facet version
base="${CLAUDE_PLUGIN_DATA:-${XDG_CACHE_HOME:-$HOME/.cache}/facet}"
"$base/dist/core/selected/facet" version --json   # must name "product":"core"
export FACET_BINARY="$base/dist/core/selected/facet"
export PATH="$(dirname "$FACET_BINARY"):$PATH"
```

Run `facet ui` to start the browser reader. Core asks before downloading the
separate FACET Atlas distribution on first use.

Start Codex from the target project with this environment. `PATH` provides
the native CLI to MCP, while `FACET_BINARY` selects it for the hooks. Preserve
those settings in your normal shell setup if you want them in later sessions.
Codex's MCP configuration does not call the dispatcher, so it never downloads
a binary by itself.

Hooks do not download or build binaries. Without `FACET_BINARY` or an existing
plugin-cache binary, they use the shell fallback where supported. The patch
fallback requires `jq` for lossless patch decoding, alongside the lint suite's
`yq` and `ajv-cli` dependencies. Missing checks are reported as unavailable;
they are not successful validation. The fallback does not replace the native
CLI required by the MCP configuration.

After installation, confirm the FACET entries appear in `/skills`, review
FACET's entries in `/hooks`, and invoke `$facet:lint` in the target project.
A discovered skill or installed plugin alone does not establish that trusted
hooks and registry MCP access are running in that project.

## Setup checks and status line

Run `facet setup status --host codex` for a Codex-specific report. The MCP row
checks the Core server in-process. Verify the plugin connection and hook trust
in the target session.

The Codex CLI can display FACET feature totals, active features and records
with unanswered Knowledge slots. Enable **Custom status line** in
`/experimental`, restart Codex, then use `/statusline` and select the
**FACET registry** provider. It is shipped through the existing registry MCP
connection and reads the project served by that connection. Beyond 500
feature records, or when the details cannot be read within the refresh budget,
it displays the total only. The footer clears in a project
with no feature records.

## Host differences

Both hosts use the same registry and record rules.

| | Codex | Claude Code |
|-|-------|-------------|
| Plugin manifest | `.codex-plugin/plugin.json` | `.claude-plugin/plugin.json` |
| Marketplace name | `facet-local` | `facet-framework` |
| Skill invocation | `$facet:<skill>` | `/facet:<skill>` |
| MCP configuration | `.mcp-codex.json`, `facet` from `PATH` | `.mcp.json` through `scripts/mcp-launch.sh` and the `bin/facet` dispatcher, which can fetch the binary |
| Role profiles | Loaded into the current agent as a skill | Registered as subagents |
| Anchor language server | Not registered; use `$facet:lint`, the MCP tools or the CLI | `.lsp.json` |
| Status line | FACET registry MCP provider, selected in `/statusline` | `/facet:statusline` |

## Host acceptance

Host compatibility for this Core-versioned plugin has not yet been qualified.
To check it, use a fresh Codex session against a disposable adopted project:
confirm skills, a registry MCP lookup, trusted SessionStart context, feedback
after an invalid record patch, context before changing anchored source,
denial of a commit with a new staged unresolved anchor, and restored working
rules after compaction. Record the CLI and plugin versions and each
observable result.
