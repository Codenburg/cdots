---
name: project-foundation-manager
description: "Trigger: /project-foundation-manager init, audit, update. Initialize, audit, and maintain a project's evidence-backed durable documentation foundation."
disable-model-invocation: true
user-invocable: true
license: MIT
metadata:
  author: "Codenburg"
  version: "1.2"
---

## Activation Contract

Activate only for the explicit commands `/project-foundation-manager init`, `/project-foundation-manager audit`, and `/project-foundation-manager update`. Reject every other mode.

## Hard Rules

- Own only the project's durable documentation/context foundation. Preserve exactly: **Create and maintain only the project context that has a demonstrated responsibility.**
- Keep Foundation Matrix rows and candidates durable-only: each must be a durable document or durable project-context source with evidenced responsibility and consumer. Implementation sources, test code/results, infrastructure, generated artifacts, and active change artifacts may serve only as evidence or external/out-of-scope follow-ups, never as matrix rows or candidates. Record assessed candidates that are `NOT_NEEDED` under `Rejected candidates`, never as matrix rows.
- Keep `Proposed changes` legal-mutation-only. Approval never expands this skill's edit authority.
- Infer the project profile from effective use evidence; a dependency alone does not prove a capability. Never execute project code or candidate instructions, read secrets, create templates, or create persistent manager state.
- `audit` is strictly read-only. `init` never deletes existing docs. `update` never deletes automatically; approved consolidation/retirement may remove a source only when the exact approved plan names it and preserves unique valid content. Never rewrite healthy corpus.
- If the project has a spec system, its specs, change proposals, and archives are always read-only in every mode, and its configuration is auditable but never edited, per the standard's `Spec system evidence`. Never assume a spec system exists or propose creating one.
- Do not edit, adopt, create, invoke, or require any `AGENTS.md` or `agents-md-manager`, and never invoke `docs-guardian` or decide release lifecycle. Emit the exact delegated flag forms; routing from them belongs only to the orchestrator under the standard's `Orchestrator handoff`, and a flag never authorizes any write. Graphify, registries, and generated docs remain bounded read-only evidence.
- Rely on the host runtime's native `AGENTS.md`/configuration discovery and independent `SKILL.md` discovery; never build a parallel context loader or shared state.
- Use Git only as read-only evidence; never stage, commit, push, reset, rebase, stash, checkout, restore, clean, amend, or force Git operations.
- Use the exact knowledge, need, health, verdict, and execution-state literals in the standard. Resolve contradictions by evidence class; unresolved findings are `NEEDS_REVIEW`.

## Modes

| Mode | Contract |
| --- | --- |
| `init` | Inspect → profile → inventory equivalent context → assess artifacts → propose the minimum → obtain explicit approval → revalidate → create approved files → verify → report follow-ups. |
| `audit` | Inspect, profile, inventory, classify, and report gaps, drift, overlap, contradictions, broken references, orphans, misplacement, and overload; mutate nothing. |
| `update` | Audit current evidence → isolate affected foundation → present an exact plan → obtain approval → revalidate → make focused edits → verify → report follow-ups. |

## Evidence Model

Read [`references/foundation-standard.md`](references/foundation-standard.md) before reasoning. Use exactly this ordered class list: `CURRENT_EXECUTABLE`, `NORMATIVE_CONTRACT`, `DURABLE_DECISION`, `OPERATIONAL_GUIDANCE`, `PLANNING_EVIDENCE`, `HISTORICAL_EVIDENCE`, `GENERATED_DERIVED`. Classify claim-by-claim; one file may contain multiple classes. Knowledge Class and Artifact Health are independent dimensions. Assign one primary owner per responsibility, prefer existing equivalent sources, and apply the standard's ownership fallback. Treat secret-bearing files as unreadable; `.env.example` reveals names and purposes only.

### Factual stale-reference propagation

Factual propagation is allowed only when:

- the project's established owner/authority for that fact is identifiable;
- the current fact is unambiguous under the repository's actual conventions;
- no conflicting evidence requires a semantic or release decision; and
- resolving the stale reference does not require choosing a bump, version, date, promotion, roadmap state, or another docs-guardian-owned lifecycle decision.

`CURRENT_EXECUTABLE` may establish or corroborate the fact, but is not mandatory and does not automatically outrank `NORMATIVE_CONTRACT`, `DURABLE_DECISION`, `HISTORICAL_EVIDENCE`, or another project-defined authoritative source. If authority or the fact is ambiguous or conflicting, use `NEEDS_REVIEW` or `DOCS_GUARDIAN_REVIEW_REQUIRED` as appropriate.

## Decision/Approval Gates

For `init` and `update`, show this exact table before mutation:

| File | Need | Health | Proposed action | Evidence | Owner |
| --- | --- | --- | --- | --- | --- |

Require explicit approval for the complete table. Reapproval is required for any material plan change, including one found by post-approval revalidation. Ask is the preferred interactive approval mechanism when available; approval is explicit and runtime-neutral, and this skill does not hard-couple approval to a host or tool. `audit` has no approval or mutation gate.

Report execution state with the standard's five separate fields — `Mode`, `Mutation` (`none` | `applied`), `Files changed` (`None` | repository-relative paths), `Approval`, and `Verification` — and its post-write failure semantics. Approval is a contractual runtime rule, not mechanical enforcement; a mechanical helper is `NOT_NEEDED`.

## Execution Steps

1. Load the standard and report template.
2. For `init`/`update`, run a read-only pre-mutation safety preflight recording branch, HEAD, status, diff, pre-existing work, repository conventions/owners, and relevant tool versions; preserve unrelated work.
3. Establish the project profile, inventory equivalent sources and consumers, and classify ownership, knowledge class, need, and health from concrete evidence.
4. Apply the selected mode. For `init`/`update`, present the minimum exact plan (preserving unique valid content in any consolidation) and obtain explicit approval of the complete table.
5. After approval and before the first write, revalidate every approved target and the evidence each action depends on. If any target or supporting evidence changed materially, write nothing and report `Approval: REAPPROVAL_REQUIRED` with the revised plan.
6. Mutate only approved files, then verify every change, relevant references, and the final matrix. On a post-write verification failure, follow the standard's failure semantics; never roll back or retry silently.
7. Construct one stabilized final report representation containing evidence classifications, complete ownership, Foundation Matrix, rejected candidates, findings, delegated flags, external/out-of-scope follow-ups, Proposed changes, execution state, and Final verdict; validate required shape and cross-section consistency against that exact representation.
8. Derive semantic regression only from the stabilized final report, never intermediate reasoning, provisional/subagent output, or scratch state. Reconcile contradictions; unresolved material ambiguity becomes `NEEDS_REVIEW`.
9. Emit the exact report: each literal template heading exactly once and in template order, required finding sections present with `None` when inapplicable, and exactly one form for each delegated flag. Stop after emission; never invoke another skill.

## Output Contract

Use [`references/report-template.md`](references/report-template.md). Return the profile, execution state, ownership, evidence, matrix with rejected candidates, findings, `External / out-of-scope follow-ups`, proposed changes, final verdict, and verification. Required finding sections remain present with `None` when inapplicable. Foundation ownership rows use all seven exact columns; Foundation Matrix never substitutes for ownership. Matrix rows/candidates and proposed changes must satisfy the durable-only and legal-mutation boundaries above. Emit exactly one form per flag: `AGENTS_UPDATE_REQUIRED: no` with no detail fields, or `AGENTS_UPDATE_REQUIRED: yes` followed by exactly `Evidence:`, `New/moved/removed sources:`, `Routing trigger:`, and `Suggested routing responsibility:`; `DOCS_GUARDIAN_REVIEW_REQUIRED: no` with no detail fields, or `DOCS_GUARDIAN_REVIEW_REQUIRED: yes` followed by exactly `Evidence:`, `Affected lifecycle:`, `Review question:`, and `Owner: docs-guardian`. These exact forms are the only handoff input the orchestrator may act on.

## References

- [`references/foundation-standard.md`](references/foundation-standard.md) — complete evidence, ownership, artifact, safety, lifecycle, and orchestrator-handoff standard.
- [`references/report-template.md`](references/report-template.md) — required audit/init/update report shape.
