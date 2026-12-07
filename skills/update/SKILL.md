---
name: update
description: Check GitHub for a newer FACET Core release and show how to install it for the current executable. Use when asked to check for, offer, or configure FACET Core updates in Codex or Claude Code.
---

# Check for a FACET Core update

Run `facet update` in the target project. Show the version, release URL and
installation route returned by the command. An npm installation follows its
existing package manager and scope. If the project pins `requires.core`,
explain the pin before proposing a change to the project.

To configure periodic notices, follow the requested settings in the project's
`.facetrc.yaml`. For example:

```yaml
updates:
  check: true
  interval: 24h
```

See [Core updates](../../README.md#core-updates) for defaults, scope and
opt-outs. The automatic check only reports an available release. The
`facet update` command works independently of the automatic setting.
