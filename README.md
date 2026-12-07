<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/facet-mark-dark.svg">
    <img src="docs/assets/facet-mark.svg" alt="FACET" width="72">
  </picture>
</p>

<h1 align="center">FACET</h1>

<p align="center">
  Keep your product's features, code and tests from drifting apart.
</p>

<p align="center">
  <a href="https://github.com/facet-framework/core/actions/workflows/ci.yml"><img src="https://github.com/facet-framework/core/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
</p>

<p align="center">
  <a href="https://facet-framework.com">Website</a> ·
  <a href="docs/framework/FACET.md">Specification</a> ·
  <a href="docs/AUTHORING.md">Authoring guide</a> ·
  <a href="CHANGELOG.md">Changelog</a>
</p>

---

FACET describes each named capability of your product in a YAML record and
connects it to the source that implements it with `@facet:` comments. The
`facet` command checks both directions: every active record has code, and
every comment has a record.

Version **0.1.0-rc.7**, specification edition **0.1.0**.
This is a release candidate; commands, flags, Go APIs, MCP tools and schemas
may still change before 0.1.0.

## Quick start

In the root of your project:

```sh
npx facet-framework@0.1.0-rc.7 init
```

`init` writes the record layout, schemas, specification, lint tools and a CI
workflow. Existing files are kept unless you pass `--force`.

Pick one capability your project already has and describe it in
`docs/facets/features/<domain>/<capability>/<feature>.yaml`. Mark the code
that implements it with a `@facet: <domain>/<capability>/<feature>` comment. The
[minimal example](examples/minimal/) shows a complete record and anchor.

Then check it:

```sh
npx facet-framework@0.1.0-rc.7 lint
```

## Install

**npm** (Node.js 18+, Linux, macOS or Windows on x64 or arm64). Core 0.1.0
release candidates are published under the npm tag `latest`. Pin an exact
version for reproducible installs:

```sh
npm install --save-dev facet-framework@0.1.0-rc.7
npx facet lint
```

**Release archives.** Each
[release](https://github.com/facet-framework/core/releases) carries one archive
per platform (`facet_<version>_<os>_<arch>`) and a `checksums.txt`:

```sh
version=0.1.0-rc.7
archive="facet_${version}_linux_amd64.tar.gz"
base="https://github.com/facet-framework/core/releases/download/v${version}"
curl -fsSLO "$base/$archive"
curl -fsSLO "$base/checksums.txt"
grep "  $archive\$" checksums.txt | sha256sum --check   # macOS: shasum -a 256 --check
tar -xzf "$archive" facet
./facet version
```

## Commands

| Command | Purpose |
| --- | --- |
| `facet init` | Set up FACET in a project; `--schemas` refreshes only its schema copies. |
| `facet lint` | Check records against their schema and the source they anchor. |
| `facet drift` | Report anchored source that changed without its record. |
| `facet test` | Run the test commands a project declares. |
| `facet docs site` | Build a documentation site from the registry. |
| `facet mcp` | Serve the registry to agents over MCP (stdio). |
| `facet lsp` | Hover, go-to-definition and diagnostics for `@facet:` anchors. |
| `facet setup` | Report and complete a project's FACET setup. |

`facet --help` lists every command.

## Core updates

Run `facet update` to check GitHub for a newer FACET Core release. It shows
the release and how to install it for your installation type. Stable builds
follow stable releases. Release candidates can also see newer release
candidates. In Codex use `$facet:update`, and in Claude Code use
`/facet:update`.

To enable periodic checks, add this to the project's `.facetrc.yaml`:

```yaml
updates:
  check: true
  interval: 24h
```

Automatic checks are off by default. When enabled, the default interval is
24 hours. An interactive command such as `facet ui` checks at most once per
interval, using the user cache shared across invocations. An available update
is printed on stderr. A failed check also consumes the interval and the
command continues. Automatic checks skip CI, noninteractive and JSON
invocations, development builds, and projects with an exact `requires.core`
pin. Use `facet ui --no-update-check` to skip both update checks during
reader launch. Set `FACET_NO_UPDATE_CHECK=1` to skip automatic Core checks
for a process.

For npm installations, use the project's package manager to install the
version after confirming it is present in the registry. GitHub release
availability and npm package availability can differ. The notification and
manual check leave the executable and package lockfiles intact.

## Browser reader

`facet ui` asks before downloading [FACET Atlas](https://github.com/facet-framework/atlas/releases)
on its first run. Atlas is a separate product licensed under AGPL-3.0.
Use `facet ui --yes` in scripts to authorize the download.

## Claude Code and Codex

One plugin serves both hosts. It adds skills for writing records and placing
anchors, hooks that check records as you edit, and the registry MCP server.

**Claude Code**, inside a session:

```text
/plugin marketplace add facet-framework/core
/plugin install facet@facet-framework
```

**Codex**, from a terminal:

```sh
codex plugin marketplace add facet-framework/core
codex plugin add facet@facet-local
```

Codex starts the registry MCP server from a `facet` CLI on `PATH`; see
[docs/CODEX.md](docs/CODEX.md) for that setup, skill invocation and the
differences between the hosts.

## Documentation

- [Specification](docs/framework/FACET.md) and [JSON schemas](schema/)
- [Authoring guide](docs/AUTHORING.md)
- [Anchor guide](docs/ANCHOR-GUIDE.md)
- [Registries guide](docs/REGISTRIES-GUIDE.md)
- [Spec guide](docs/SPEC-GUIDE.md)
- [Examples](examples/)
- Go library: [`registry`](registry/) (unstable during the release candidates)

## License

[Apache-2.0](LICENSE). Third-party notices are in [NOTICE](NOTICE) and
[THIRD_PARTY.md](THIRD_PARTY.md). See [CONTRIBUTING.md](CONTRIBUTING.md) to
contribute and [SECURITY.md](SECURITY.md) to report a vulnerability.
