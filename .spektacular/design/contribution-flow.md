---
created_date: "2026-12-01"
document_status: draft
---

# Contributing to Spektacular: spec first, then code

**Status:** proposal for Hive Commons agreement

**Applies to the Spektacular project.** Issues, specs and epics live in the main repo, `hivecommons/spektacular`. PRs go to whichever repo the work touches: `hivecommons/spektacular`, `hivecommons/spektacular-website`, or another member repo.

## Why change

**PRs arrive without warning.** The Hive instance attached to these repos marks any new issue actionable and opens a PR within minutes. Issue #127 got a PR eight minutes after it was filed. Other PRs come with no issue at all, some of them thousands of lines long. As of 1 Dec 2026, about 20 PRs are open across the two repos, and most need a rebase.

**They're hard to follow.** Often the first time a maintainer sees what a change is for is while reading its diff. Review turns into working out the intent from the code.

**Nobody checks fit before the work is done.** No one decides whether a change belongs in Spektacular before effort goes into it. Features have been merged because they suited one workflow, without the project agreeing they fit its direction. Afterwards it's hard to say how they fit the way Spektacular is meant to be used, and hard to take them back out. This is a gap in the process, not in any one contribution.

**Architecture is reviewed too late.** A wrong approach gets caught in code review, when rework costs the most. There's no cheap point to review the approach first.

**We should use our own process.** Spektacular is a spec-driven development tool. Its own repos should take contributions the way it asks its users to work.

```
  TODAY
  Issue filed ──picks up──▶ Hive agent ──opens──▶ Pull request ──first look──▶ Maintainer
  any author,               within minutes        code arrives first           reads intent
  any size                                                                     from the diff

  PROPOSED
  Issue ──read by──▶ Approver ──approved──▶ Hive agent ──opens──▶ Pull requests
  bug, idea          triages and            or a person           build what was
  or spec            reviews                                      agreed
```

The review moves from the end of the chain to the start. Today intent is first seen in a diff. Under the proposal it's agreed before anyone builds.

## Principles

1. **Everything starts as an issue in the main repo, and no PR without an approved one.** A PR that doesn't follow this process is closed, with a pointer to this document.
2. **Every issue is triaged.** Changes need a spec before approval. Simple bug fixes don't.
3. **A spec is written into the issue.** By hand from the spec template, or filed with `spektacular publish`, which is optional.
4. **One review.** A plan or design doc is needed only when the reviewer asks for one.
5. **An epic's approval covers its specs.**
6. **The same rules apply to people and agents, maintainers included.** Only release and dependency bots are exempt.

## The flow

```
  ┌────────────────────────────┐
  │ 1. OPEN AN ISSUE           │
  │ In the main repo: a bug,   │
  │ an idea or a spec          │
  └─────────────┬──────────────┘
                │
                ▼
  ┌────────────────────────────┐  needs-spec, needs-plan,     ┌──────────────────────┐
  │ 2. TRIAGE AND REVIEW       │  needs-design or comments    │ Contributor adds the │
  │ OWNERS approver            │─────────────────────────────▶│ spec, plan, design   │
  │ classifies and reviews     │◀─────────────────────────────│ or changes           │
  └──────┬──────────────┬──────┘                              └──────────────────────┘
         │              │ close
         │              └───────────▶ Closed, with the reason
         │ approved-direction
         ▼
  ┌────────────────────────────┐
  │ 3. BUILD                   │
  │ One PR in each repo the    │
  │ change touches             │
  └─────────────┬──────────────┘
                │
                ▼
  ┌────────────────────────────┐
  │ 4. MERGE                   │
  │ Prow /lgtm and /approve,   │
  │ tide merges                │
  └────────────────────────────┘
```

One gate, at triage. Asking for a spec, plan or design sends the issue back round the loop. Nothing is built until it carries `approved-direction`.

### 1. Open an issue

Anyone, person or agent, opens an issue in `hivecommons/spektacular`, even when the work belongs in another repo. It can be:

- **a bug report:** steps to reproduce, expected behaviour, actual behaviour
- **an idea or feature request:** what's wanted and why
- **a spec:** Overview, Requirements, Acceptance Criteria, Non-Goals. Write it into the issue by hand using the spec template, or, optionally, write it with `spek-new` and file it with `spektacular publish`, which creates the issue for you.

A proposal too big to review as one spec comes as an **epic**: a parent issue describing the whole, with one child issue per spec. `spektacular publish` can file an epic this way, or the issues can be opened by hand.

### 2. Triage and review

An OWNERS approver labels the issue `bug` or `enhancement` and decides what it needs:

```
  New issue
   │
   ├── Bug ──────┬── simple fix ────────────▶ approved-direction
   │             └── changes behaviour ─────▶ needs-spec
   │
   ├── Change ───┬── has a spec ────────────▶ spec review: approved-direction,
   │             │                            needs-plan or needs-design
   │             └── no spec ───────────────▶ needs-spec
   │
   └── Not for Spektacular ─────────────────▶ closed, with the reason
```

A bug fix counts as **simple** when it makes the code do what it's already meant to do: no new behaviour, no change to commands, flags, config or file formats, and no new dependency. Anything else is a change and needs a spec.

| Label / action | Meaning | Next step |
|---|---|---|
| `approved-direction` | the issue is accepted as it stands | building can start |
| `needs-spec` | a change, or a bug fix that isn't simple, with no spec yet | contributor adds a spec, by hand or with `spektacular publish`; approver reviews it |
| `needs-plan` | the spec is fine, but the approach needs spelling out | contributor runs `spek-plan` and attaches the plan; approver reviews again |
| `needs-design` | part of the spec needs a worked design | contributor attaches a design doc; approver reviews again |
| comments | the issue needs changes | contributor revises it |
| close | not right for Spektacular, or not a bug | closed with the reason |

**What the review checks:**

- **Spirit:** does this belong in Spektacular rather than Hive or another tool, and does it keep Spektacular agent-agnostic?
- **Architecture:** does it fit how Spektacular already works (CLI-driven workflow state machines, store access through the CLI, the skills model)? Or does it need a design first?
- **Size:** is it one reviewable change, or should it be an epic? For a bug: is the fix really simple?

### 3. Build

Building starts only once there's approval. A change can touch more than one repo, so it gets **one PR in each repo it touches**. Every PR references the issue in the main repo with `Refs hivecommons/spektacular#<issue>`. The approver closes the issue once its last PR has merged. A requested plan guides the work but doesn't split it into more PRs.

```
  ┌──────────────────────────────────┐
  │ hivecommons/spektacular          │
  │ Issue #123, holds the spec       │
  │ approved-direction               │
  └─────────────────▲────────────────┘
                    │ Refs hivecommons/spektacular#123
            ┌───────┴─────────────────┐
            │                         │
  ┌─────────┴────────┐    ┌───────────┴──────────┐
  │ PR in            │    │ PR in                │
  │ spektacular      │    │ spektacular-website  │
  └──────────────────┘    └──────────────────────┘
```

**Epics:** approving the epic labels the parent and every child `approved-direction`. Each spec is built in dependency order, with its PRs referencing that spec's child issue. The approver can hold back a single spec with `needs-plan` or `needs-design`. The other specs go ahead unless they depend on it.

```
  Epic issue ── approved-direction
   │
   ├── Spec A ── approved-direction ────────────────▶ PRs "Refs #A"
   │
   ├── Spec B ── approved-direction, blocked by A ──▶ PRs "Refs #B", after A merges
   │
   └── Spec C ── needs-design ──────────────────────▶ waits for its design;
                                                      A and B go ahead
```

### 4. Merge

Merging works as today, in each repo: Prow's `/lgtm` and `/approve`, with tide merging.

## Agents

- Hive picks up **only issues labelled `approved-direction`**. That's set with `project.issue_filter.require_labels` on the Hive instance attached to the main repo. Untriaged issues carry no approval label, so nothing builds them.
- Agents can open any kind of issue and write specs, by hand or with `spektacular publish`, but they don't build until the issue is approved.
- Agents open their PRs in the repo the work belongs to, referencing the issue in the main repo.

## Changes required

| Change | Where |
|---|---|
| For those who use it, `spektacular publish` files a spec as a single issue for review, without per-requirement child issues | spektacular |
| For those who use it, `spektacular publish` files an epic as a parent issue with a child issue per spec, all in the main repo. This works today and needs checking against this flow. | spektacular |
| New labels: `needs-spec`, `needs-plan`, `needs-design`. The `bug`, `enhancement` and `approved-direction` labels already exist. | main repo |
| Issue templates (bug report, feature request, spec) and a CONTRIBUTING.md describing this flow | main repo |
| Opening an issue sends you to the main repo's new-issue page, and CONTRIBUTING.md points to the main repo's one (pending the open question on where issues live) | member repos |
| `require_labels: [approved-direction]` | Hive instance config |

## Adoption

The flow applies to new work from the day it's adopted. The maintainer goes through existing open PRs by hand.

## Open questions for the group

1. **Turning an issue into a spec.** When an issue labelled `needs-spec` gets its spec, is the spec added to that issue? Or is it filed as a new issue that replaces it, with the original closed and linked? If the spec is filed with `spektacular publish`, it needs to do the same.
2. **Hive across repos.** Can Hive take an approved issue from the main repo and open its PR in a member repo, such as `spektacular-website`? If not, what needs to change?
3. **Where issues live.** Should every issue go in the main repo, including issues about the docs site? Or should `spektacular-website` and other member repos keep their own? The proposal leans towards the main repo for everything, so issues and project knowledge are managed in one place. Ideally any repo linked through Spektacular's config would send issues to the main repo. Opening an issue on a linked repo would take you straight to the main repo's new-issue page. On GitHub that can be the linked repo's issue-template config, with blank issues turned off and a single link to the main repo. Feedback is especially welcome from anyone who works mainly on the docs.
