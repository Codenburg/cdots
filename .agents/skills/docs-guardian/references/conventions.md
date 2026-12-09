# Conventions

Detailed reference for `docs-guardian` skill v2.0. Project-specific paths, headings, sections, version source, and pre-release stages come from the project profile (see [`profile.md`](profile.md)); examples below use the default Keep a Changelog headings and `alpha`/`beta`/`rc` stages.

## Organic release judgment

Docs-Guardian does not count fixes and does not use severity quotas.

| Outcome | Use when |
|---|---|
| `BUMP` | The change justifies publishing or advancing a release. |
| `NO_BUMP + CHANGELOG` | Worth preserving in release notes, but not worth changing the version now. |
| `NO_BUMP + SKIP_CHANGELOG` | Trivial/internal and would only add CHANGELOG noise. |
| `BYPASS` | The user explicitly decides Docs-Guardian is unnecessary for this task. |

The user has final authority.

Recommend `BUMP` for materially important security, tenant isolation, data integrity, core/user-visible fixes, meaningful new capabilities, or intentional breaking contracts.

Recommend `NO_BUMP + CHANGELOG` for visible/noteworthy work that belongs in future release notes but does not justify publishing a release now.

Recommend `NO_BUMP + SKIP_CHANGELOG` for tiny copy/spacing/polish, internal refactors, test/tooling-only adjustments, and other changes that do not help a future reader understand a release.

These are recommendations, not automatic gates.

## Commit timing

Preferred sequence:

```text
implementation
→ ordinary verification (tests/typecheck/lint as applicable; not run by Docs-Guardian)
→ intended conventional commit known
→ docs-guardian resolution (staged + unstaged intended scope)
→ exact plan approved → revalidated → docs/version changes applied
→ caller stages/freezes the complete final candidate
→ final receipt-driven/immutable review (when enabled)
→ one final commit containing task + docs (by the caller/user)
→ push/archive/next task
```

Docs-Guardian never stages, commits, tags, or otherwise mutates Git; it reports `Files changed` so the caller can include them in the candidate it stages and freezes.

An earlier exploratory or implementation review may happen before Docs-Guardian, but any receipt that gates commit/push must be issued for the post-Docs-Guardian final candidate. This avoids `review → docs change → review again` loops.

Post-commit sync exists only as recovery.

Docs-Guardian must not require the future commit SHA.

## Stable version transitions

When current version is stable and the user chooses `BUMP`:

- `fix:` normally recommends PATCH: `1.2.0` → `1.2.1`
- `feat:` normally recommends MINOR: `1.2.0` → `2.4.0`
- `BREAKING CHANGE:` normally recommends MAJOR: `1.2.0` → `2.0.0`

The user may choose a different outcome when project intent justifies it.

### Starting a pre-release from stable

Compute the target stable base first, then append the selected stage at `.1`:

- PATCH train: `1.2.0` → `1.2.1-alpha.1`
- MINOR train: `1.2.0` → `2.4.0-beta.1`
- MAJOR train: `1.2.0` → `2.0.0-rc.1`

## Pre-release trains

`2.4.0-alpha.4` means the active release train targets stable `2.4.0`.

The base is sticky until the user explicitly starts another release train.

### Same stage

Increment the counter:

```text
2.4.0-alpha.4 → 2.4.0-alpha.5
2.4.0-beta.2  → 2.4.0-beta.3
2.4.0-rc.1    → 2.4.0-rc.2
```

### Promote stage

Promotion order:

```text
alpha → beta → rc → stable
```

Moving to a later pre-release stage resets that stage to `.1`:

```text
2.4.0-alpha.4 → 2.4.0-beta.1
2.4.0-beta.3  → 2.4.0-rc.1
```

Promoting to stable removes the suffix:

```text
2.4.0-rc.2 → 2.4.0
```

### Do not infer a new base from commit type inside a train

Wrong unless explicitly authorized:

```text
1.2.0-alpha.3 + feat: → 2.4.0-*
1.2.0-beta.2  + fix:  → 1.2.1-*
```

Normal behavior keeps the train:

```text
1.2.0-alpha.3 + continue alpha → 1.2.0-alpha.4
1.2.0-alpha.3 + rc             → 1.2.0-rc.1
1.2.0-beta.2  + continue beta  → 1.2.0-beta.3
```

The commit type informs the recommendation; it does not silently rewrite the active base version.

### Starting a new train from a pre-release

Only after explicit user authorization.

```text
current: 1.2.0-alpha.3
explicit new MINOR train + alpha
result: 2.4.0-alpha.1
```

### Stage regression

Do not silently move backward (`rc` → `beta`, `beta` → `alpha`).

If explicitly requested, allow it as an override and reset the selected stage to `.1`.

## Unreleased semantics

Use:

```markdown
## [Unreleased]
```

(or the profile's `unreleased_heading`) for noteworthy changes that do not bump the version yet.

### NO_BUMP + CHANGELOG

Add the change under the appropriate profile section (default order: `Added`, `Changed`, `Deprecated`, `Removed`, `Fixed`, `Security`, `Breaking`, `Reverted`, `Notes`). Create a subsection only when it receives an entry; reuse an existing one otherwise.

Do not add empty subsections.

### On BUMP (promotion)

Promotion is bullet-by-bullet, never heading-by-heading:

1. Classify each existing `Unreleased` bullet as **promoted** (ships in this release) or **kept** (unrelated to this release, for example it describes work the user says is not part of it). By default propose promoting every bullet, because Unreleased notes describe changes already in the code being released; the user may mark any bullet as kept.
2. The exact plan lists both groups. Ask when the classification is unclear.
3. Move promoted bullets into the new versioned entry under the same section names, merged with the current release-worthy change, in profile section order.
4. Kept bullets stay under the Unreleased heading in their original sections and order; drop only subsections that became empty.
5. The Unreleased heading always remains at the top; it is empty only when every bullet was promoted.

Never delete or rewrite a kept bullet. Do not duplicate bullets between `Unreleased` and the released version.

### Selectivity

`Unreleased` is not a queue of every commit. Skip trivial/internal work that would not help a future reader understand the release.

## CHANGELOG content

Commit SHA is optional and normally omitted because Docs-Guardian runs before the final commit.

Prefer product-oriented bullets:

```markdown
### Fixed
- Fixed silent truncation of large star charts during export.
```

Avoid implementation diary language.

## Reverts

Evaluate reverts organically. If noteworthy, use:

```markdown
### Reverted
- Reverted the zoom-control redesign after it broke keyboard navigation.
```

A revert can resolve to any action; it does not force a special version path.

## Multi-fix work

Do not decompose multi-fix work into counters.

Treat the completed task/diff as one release decision. Use multiple CHANGELOG bullets only when several outcomes are independently meaningful.

## ROADMAP behavior

ROADMAP is pending-only.

Allowed:
- inspect pending items for likely completed matches;
- present at most three plausible candidates;
- remove only after user confirmation;
- update existing version metadata (the profile's `roadmap.version_prefix` line, for example `_Version:_`) on `BUMP`.

When the profile has no `roadmap`, Docs-Guardian does not read or edit any roadmap. With `completion: none`, it never removes pending items.

Forbidden:
- `[x]` markers;
- §Completado/history entries;
- patch bump tables;
- severity counters;
- bump criteria bookkeeping.

Use lightweight semantic/keyword matching across all pending tiers. Do not severity-filter.

Only ask about removal when there is a plausible match.

## Asking rules

Ask only for information that is still missing and ask at most one question at a time, in the user's language. A decision question never doubles as exact-plan approval: after the action is decided, show the exact plan and ask for its approval as its own question.

Examples (fictional Lantern Atlas project, Spanish):

```text
Recomendación: BUMP PATCH — evita que se exporten mapas estelares incompletos y merece una release.
¿Hacemos el bump?
```

```text
Recomendación: NO_BUMP + CHANGELOG — es visible y conviene conservarlo para la próxima release, pero no justifica publicar una versión nueva.
¿Lo dejamos así?
```

```text
Recomendación: NO_BUMP + SKIP_CHANGELOG — es un ajuste menor sin valor real para las release notes.
¿Lo dejamos sin bump ni CHANGELOG?
```

```text
Docs-Guardian aplicaría normalmente a esta tarea.
¿Querés autorizar BYPASS y continuar sin cambios documentales?
```

If `BUMP` is authorized but the pre-release transition is unresolved:

```text
Estamos en 1.2.0-alpha.3 y el release train sigue apuntando a 1.2.0.
¿Continuamos alpha, promovemos a beta/rc o publicamos 1.2.0 estable?
```

Exact-plan approval (this repository has no existing README version marker to update):

```text
Plan exacto (BUMP 2.4.0 → 2.4.1):
- release/manifest.json: release.version 2.4.0 → 2.4.1
- release/CHANGELOG.md: nueva entrada ## [2.4.1] - 2030-04-16; promueve 2 bullets de Unreleased; queda 1 bullet en Unreleased (### Added)
- planning/ROADMAP.md: Published atlas: 2.4.0 → 2.4.1
¿Aplico exactamente este plan?
```

Profile ambiguity (v1 limit):

```text
Encontré dos fuentes de versión plausibles: package.json (version 1.4.0) y VERSION (1.3.9).
¿Cuál es la fuente autoritativa: package.json, VERSION, o ninguna (me detengo)?
```

Docs-Guardian never asks whether to run tests and has no test option.

## CHANGELOG validation

Validate the **profile's convention based on Keep a Changelog**, not strict upstream Keep a Changelog.

Accepted top-level entries are the profile's `unreleased_heading` and `release_heading` rendered with a valid version and, when present, an ISO date. With the default profile:

```markdown
## [Unreleased]
## [X.Y.Z] - YYYY-MM-DD
## [X.Y.Z-<stage>.N] - YYYY-MM-DD
```

Accepted subsection headers are the profile's `sections`, one heading level below the release heading.

Check:
1. versioned headings contain a version valid under `version.policy` and `version.prerelease`;
2. release dates are ISO `YYYY-MM-DD` (new entries: the local date);
3. a BUMP release matches the version source (for `git-tag`: the user-approved version);
4. the Unreleased heading has no date/version number;
5. no identical bullet remains in both Unreleased and the new release, and no kept bullet was lost;
6. no unresolved placeholder (`{version}`, `{date}`, `<…>`) remains;
7. headers use the accepted set.

If unrelated historical content is malformed, report it rather than rewriting history unless asked.

## Language convention

Follow recent CHANGELOG precedent.

1. Prefer the most recent comparable entry.
2. Otherwise use the clear majority of recent entries.
3. On tie, use the language of the most recent entry.
4. With no precedent, default to English.
5. Section headings remain English.

Do not ask about language unless the user requests an override.
