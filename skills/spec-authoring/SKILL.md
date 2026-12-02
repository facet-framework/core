---
name: spec-authoring
description: Write or change a facet-spec, the document in which a product owner states what a capability should do, with the rules as Gherkin scenarios that FACET pins, compares with the records and runs against the code. Interviews the owner, checks the request against the existing records and pins, and says which parts of the spec are proven and which are only read. Use when a product manager or owner wants to write down requirements for agents, asks for a spec or a requirements document, wants to change what a capability should do, or asks why a change to a spec was not reported.
---

Resolve relative resource paths below from this SKILL.md directory, not the
project working directory. Install the whole plugin to retain those resources.

# Write or change a facet-spec

The canonical guide is `../../docs/SPEC-GUIDE.md`. Read it before writing
anything. The file to start from is `template.md` next to this skill. The
normative rules are `../../docs/framework/FACET.md` §3.2.5 and §5.4.9.

## Rules that override your defaults

**The owner decides, you draft.** Never set `status: approved` yourself.
Leave a new file in `draft` and tell the owner which open questions remain.
When you change a file that is already `approved`, keep its status: the
change takes effect when the owner merges it into the branch the project
follows, not when you write it. Tell the owner that merging is the approval.

**Every rule that must hold becomes a scenario.** When the owner states a
rule as a sentence, write it as a scenario under *Rules* and show it to
them. Never move a rule from a scenario into prose to make the file shorter.

**Say what is not checked.** Before you hand the file over, list the
statements that live outside the Gherkin blocks and therefore have no drift
anyone can prove.

**A spec change is not a code change.** In a project that pins this spec, a
changed or new case is reported and goes into a work item. Do not edit
records, the lock or code because the spec moved.

## A new spec

1. Find the capability. Use the project's taxonomy when it has one; the spec
   `id` is `domain/capability`. Look for existing records under that
   capability and for an existing spec with the same `id`.
2. Ask the fixed questions, one at a time, and write the answers into the
   unchecked sections:
   - Which problem does this capability solve, and for whom?
   - How do we know it works: what does a user or the business see?
   - What is explicitly not part of it?
   - Which hard constraints apply: security, law, data, money, limits?
   - What is still undecided?
3. Ask for the rules. For each one, ask for a concrete example with values,
   and what happens when it goes wrong. Write each behaviour as one scenario
   with one `@case:<slug>` tag that names the behaviour.
4. Check the draft against what exists. For every existing record scenario
   in this capability, ask whether the spec keeps it, changes it or drops it,
   and name any scenario the spec contradicts. These are the questions a
   form cannot ask, because it does not know the product.
5. Run `facet spec lint <file>` and fix every finding.

## A change to an existing spec

1. Read the spec and the records that name it in `lineage.specified_by`.
2. Ask what should change and why. Write it as added, changed or removed
   scenarios. Keep the slug of a scenario whose behaviour stays the same.
3. For every changed scenario, name the record scenarios that reference it:
   they will report `diverged` once the pins move.
4. Tell the owner how the change will travel: once the change is merged
   into the followed branch of an approved file, `facet spec drift` reports a
   changed case as `spec-moved` and a new case as `unpinned`, before anyone
   runs `facet spec update`. A new case in a draft file is not reported. If
   open questions remain in a change to an approved file, say so: merging it
   approves them as written.
5. Run `facet spec lint <file>`.

## Handing over

Report the file path, its status, the scenarios added, changed or removed,
the open questions, and the statements that are not checked. Say plainly
which parts you inferred and which the owner confirmed.
