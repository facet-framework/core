# FACET Spec Guide

How to write and maintain a `facet-spec`: the document in which a product
owner states what a capability should do, in a form that FACET can pin,
compare with the records and run against the code.

The normative rules are FACET spec §3.2.5 and §5.4.9. This guide is how to
apply them. A ready file to copy is
[`skills/spec-authoring/template.md`](../skills/spec-authoring/template.md).

---

## Spec and record answer different questions

A **record** states what a feature does now and how that is proven: its
scenarios, the code that implements them and the tests that check them.

A **spec** states what a capability should do, written by the person who
decides it. It is useful in two ways, and a project should choose one per
source:

| | Spec as change request | Spec as the owner's living statement |
| --- | --- | --- |
| Lives | until the change is merged | as long as the capability exists |
| Format | Spec Kit, Kiro, BMAD, a ticket | `facet-spec`, Gherkin or OpenSpec |
| Binding | `provenance` | `exact` |
| What FACET can prove | that the reference resolves | that record, spec and code agree |

Keeping a Spec Kit, Kiro or BMAD spec up to date as product documentation
after the change has landed creates a second truth that FACET cannot check:
a `provenance` pin notices that the text changed, never whether the code
still matches it. Use those formats for the change, and let the record carry
the result.

A `facet-spec` is the format for the second column. The rest of this guide is
about it.

## What FACET checks, and what it only reads

**Checked:** the scenarios in top-level fenced code blocks whose info string
is exactly `gherkin`. Each one is a unit with an address
(`<spec id>#<case>`), a digest of its steps and a digest of its Background.
`facet spec update` pins it, lint compares every record scenario that
references it, and `facet test` can run it against the code.

**Read, never checked:** everything else in the file. Prose, headings,
tables, comments, lists and code blocks with any other info string, including
Gherkin nested in a list or a block quote. A change there produces no lint,
drift or test finding.

The rule to give everyone who writes a spec:

> **What you write as a scenario is proven. What you write as text is read.**

A rule that must hold belongs in a scenario. A rule written only as a
sentence in the purpose section is a wish nobody can hold the product to.

## Structure of a spec file

One file per capability, named by its `id`. A capability is the second level
of `domain/capability/feature`, so one spec usually feeds several records.

```markdown
---
schema: facet-spec/0.1
id: checkout/discount-codes      # lower case, segments separated by /
title: Discount codes             # also the Gherkin feature name
status: draft                     # draft | approved | deprecated
owner: product-checkout           # who decides what it should do
language: en                      # Gherkin dialect of every block
---
```

The frontmatter is validated against `schema/spec.schema.json`. The body has
these sections; only *Rules* is checked:

| Section | Checked | What goes in |
| --- | --- | --- |
| Purpose | no | Two or three sentences: which problem, for whom. Links to the discovery evidence and the decision record. |
| Rules | **yes** | Gherkin scenarios, one behaviour each, grouped under `Rule:` where that helps. At least one failure path. |
| Rules that bind several capabilities | no | Links to the FACET policy or to the other capabilities that state them as scenarios. |
| Not part of this capability | no | What a reader might expect here and will not find. |
| How we know it works | no | The signal a user or the business sees. |
| Open questions | no | Everything still undecided. |
| Links | no | Discovery, decision records, design. |

## Writing the scenarios

- **One `@case:<slug>` tag per scenario.** The slug is the address records
  use. It follows the record scenario id pattern, is unique in the file and
  never changes once a record references it. With `case_tag: id` the tag is
  `@id:<slug>`.
- **The slug names the behaviour**, not a requirement number:
  `expired-code-is-rejected`, not `fr-12`.
- **One behaviour per scenario.** A scenario with two `When` steps is two
  scenarios.
- **At least one scenario for what happens when it goes wrong.** An invalid
  input, a missing permission, a limit reached.
- **Concrete values.** `a cart totalling 100.00 EUR`, not `a cart with some
  items`. A scenario a test can run needs values a test can set.
- **A Background or a `Rule:` Background** holds steps every scenario under
  it shares. They are pinned with the scenario, so changing them moves every
  scenario under them.
- **A `Feature:` line is optional.** Without one, the block takes `title` as
  its feature name.

`facet spec lint` checks the file: frontmatter, Gherkin syntax, missing or
repeated case tags.

## Status

| Status | Meaning | Effect |
| --- | --- | --- |
| `draft` | still being decided | pinned like any file, but no `unclaimed` or `unpinned` finding |
| `approved` | the owner has decided | a new case without a pin is reported as `unpinned`, a pinned case without a record scenario as `unclaimed` |
| `deprecated` | the capability is being removed | records that still reference the file get a warning |

Keep a new spec in `draft` while the open questions are not empty.

A change to an approved spec keeps `approved`. Projects read only the branch
they follow, so the change takes effect when the owner merges the pull request
into that branch: the merge is the approval. Setting the file back to `draft`
for the change would silence every `unclaimed` and `unpinned` finding of the
whole file until it is approved again.

## How a change travels

1. **The owner changes the spec** in a pull request to the spec repository.
   A new spec gets `status: approved` once it is decided; a changed spec that
   is already approved keeps its status, and merging the pull request into
   the followed branch approves the change.
2. **Drift reports changed scenarios.** On the project side,
   `facet spec drift --diff` reports every pinned case whose steps changed as
   `spec-moved`, with the changed steps, and a removed case as `orphaned`.
   The SessionStart and Stop hooks report the same in an agent session. A
   changed spec is not an instruction to change code: the agent reports it and
   recommends a work item.
3. **Drift reports new scenarios before they are pinned.** A case added to
   an approved spec is reported by `facet spec drift` as `unpinned`, with its
   steps under `--diff`, and the Stop hook reports it once per session. A case
   added to a draft spec is not reported. Once `facet spec update` pins the
   case, the update lists it as `added`, and drift reports it as `unclaimed`
   until a record scenario references it.
4. **One pull request in the project carries lock, records and code.**
   `facet spec update` (or `--only <spec id>#<case>` for the cases of this
   work item) moves the pins. Lint then reports `diverged` for every record
   scenario that still has the old steps. The scenario is changed to match the
   pin together with the code that implements it, never on its own to silence
   the finding.
5. **The tests prove it.** With a `runner` on the source, `facet test` runs
   the pinned cases and reports `passed` for each one the code satisfies.

No step needs anyone to guess what changed: changed steps come from the
digest, new cases from the follow branch, and the diff shows both.

## Checks in CI

Run each link of the chain:

| Link | Command |
| --- | --- |
| spec file is well formed | `facet spec lint` in the spec repository |
| spec and pins agree | `facet spec drift --strict` |
| records and pins agree | `facet lint` (`diverged` is an error) |
| code satisfies the pinned cases | `facet test` with a runner |

Drift findings are warnings unless `--strict` is given.

## What never reaches a record

Some of what a product owner decides has no scenario and therefore no drift
anyone can prove: rationale, strategy, user research, visual and interaction
design, priority, roadmap and rollout, and quality goals not written as a
scenario or a policy. Keep them in the sections marked *not checked*, or in
the documents those sections link. An agent can read them; it cannot tell
whether the product still matches them.

When such a goal must hold, write it as a scenario. *Search results appear
within one second for a catalogue of 10 000 products* is a scenario. *The
search is fast* is a wish.

## Binding records to the spec

A record scenario references one case:

```yaml
contract:
  scenarios:
    - id: valid-code-reduces-total
      specified_by: product:checkout/discount-codes#valid-code-reduces-total
      statement: |
        Given a cart totalling 100.00 EUR
        And the code "WELCOME10" grants 10 percent off
        When the customer applies "WELCOME10"
        Then the order total is 90.00 EUR
lineage:
  specified_by:
    - product:checkout/discount-codes
```

With an `exact` pin the statement repeats the pinned steps; lint compares
them. `lineage.specified_by` names the whole file and is what attributes an
`unpinned` or `unclaimed` case to the record.
