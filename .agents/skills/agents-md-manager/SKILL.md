---
name: agents-md-manager
description: "Manage root AGENTS.md through init, update, and audit workflows with byte-safe preservation. Trigger: explicit `/agents-md-manager init|update|audit`, or an orchestrator handoff from a final project-foundation-manager report for the same root that contains the exact `AGENTS_UPDATE_REQUIRED: yes` form."
disable-model-invocation: false
user-invocable: true
license: MIT
metadata:
  author: "Codenburg"
  version: "1.4"
---

## Activation Contract

Two entry paths exist; both manage the root `AGENTS.md` lifecycle as an evidence-based context router, and nested instruction files are read-only evidence.

- **Manual:** the user explicitly invokes `/agents-md-manager init`, `/agents-md-manager update`, or `/agents-md-manager audit`. Manual behavior is unchanged by the handoff path.
- **Orchestrator handoff:** the orchestrator, never `project-foundation-manager` itself, may run this skill without a user command only when the final emitted `project-foundation-manager` report for the same root contains exactly `AGENTS_UPDATE_REQUIRED: yes` followed by nonempty `Evidence:`, `New/moved/removed sources:`, `Routing trigger:`, and `Suggested routing responsibility:` fields. A `no` form, missing/renamed/empty fields, both forms, a draft or intermediate report, or a different root never activates it. Select the mode from fresh classification: `ABSENT` → `init`; `MANAGED` or `UNMANAGED` → `update`; `MALFORMED` or an unsafe target → stop and report.

Never activate implicitly in any other situation. A flag carries routing evidence only; it never authorizes a write.

## Hard Rules

- Expose exactly `init`, `update`, and `audit`; manage only the root `<root>/AGENTS.md` and exactly one ordered marker pair.
- In a handoff, every write (init create, managed update, adoption, full-document repair) requires showing the exact plan — mode, state, target, complete candidate payload or document, and preservation claim — and the user's explicit approval of that exact plan inside this workflow. The flag, the orchestrator's routing, and any approval given to `project-foundation-manager` are never approval here. A material plan change requires reapproval.
- Use Git only as narrow read-only evidence. Never stage, commit, push, reset, rebase, checkout, restore user work, amend, clean, or otherwise mutate Git state; this applies to every mode, including adoption and update.
- Preserve the prefix through the start marker and suffix from the end marker onward byte-for-byte by default. A full-document repair is allowed only for a `MANAGED` target when the user explicitly requests it and the helper receives `repairApproved: true`; otherwise never rewrite exterior bytes.
- Treat `ABSENT`, `MANAGED`, `UNMANAGED`, and `MALFORMED` as the only public lifecycle states. Report unsafe targets as a separate safety finding, not as a fifth lifecycle state.
- Reject any symlink component in the supplied root path, use the canonical physical root, capture its directory identity, and fail closed on detected root or target changes. Require safe-open capabilities; never read or mutate with missing no-follow/nonblocking primitives.
- `audit` never writes. `init` writes only `ABSENT`; `update` writes only `MANAGED`, or appends to `UNMANAGED` after explicit approval for this current workflow. `MALFORMED` always stops without mutation.
- Route only existing, evidence-backed sources: repository-relative paths or exact project-referenced global skill names. Use bounded skill discovery and read only frontmatter and the activation contract. Never inspect secrets, recursively dump Markdown, scan projects semantically, inventory skills, or create foundation/Graphify/catalog integrations.
- Use project-declared precedence when present. Otherwise emit `CONFLICTING_CONTEXT` with both paths, claims, affected rule, and missing evidence, then omit uncertain guidance.
- Use the stdlib-only mechanical helper at [`scripts/agents-md-region.mjs`](scripts/agents-md-region.mjs); it classifies, preserves, writes, and verifies bytes but never discovers semantic evidence.

## Decision Gates

| Mode/state | Action |
| --- | --- |
| `init` + `ABSENT` | Inspect bounded evidence and create the root managed region only (handoff: after exact-plan approval). |
| `init` + any present state | Report the state; change nothing. |
| `update` + `MANAGED` | Replace only the exact interior (handoff: after exact-plan approval); an equivalent candidate is a no-op. With explicit user-requested exterior repair and `repairApproved: true`, replace one valid full-document candidate. |
| `update` + `UNMANAGED` | Show the semantic proposal, then require explicit current-workflow adoption approval. |
| `update` + `MALFORMED` or `ABSENT` | Stop and report; change nothing. |
| `audit` + any state | Report evidence and preservation checks; change nothing. |
| Any mode + unsafe target | Report the safety finding; do not read or change the target. |

## Execution Steps

1. Load [`references/agents-md-contract.md`](references/agents-md-contract.md) and mechanically classify the fixed root target before reading project content. If it is unsafe, do not follow or read it; report the safety finding separately from lifecycle state.
2. For a handoff, confirm the activation conditions above and treat the flag's detail fields as leads, not proof.
3. Discover semantic evidence selectively: high-signal indexes, manifests, task runners, CI/test configuration, and task-relevant docs or source. Apply the contract’s project-specific value test to skill routes. Record routes, exact evidenced commands, precedence, stale pointers and skill-route statuses, and conflicts.
4. Compare proposed and retained skill routes by meaning against the whole root `AGENTS.md`, including other tools’ blocks: omit equivalent exterior guidance and report conflicts without rewriting the exterior. Build a candidate payload in the applicable small conceptual order: `Project essentials`, `Commands`, `Context routing`, `Mandatory workflows`, `Source precedence`. Omit empty sections; this is an ordering aid, not a rigid template. Keep runtime context classes ephemeral.
5. Apply the mode/state/approval gate. An equivalent candidate is a no-op and needs no approval.
6. Use the helper for the approved write. Use full-document repair only for the explicit user-requested exception; the helper revalidates at each mutation boundary, preserves regular-file mode, and uses same-directory atomic replacement or exclusive create.
7. Use the helper result to verify target safety, one exact ordered marker pair, complete candidate bytes, and exact payload, plus default prefix/suffix or adoption-prefix preservation; report full-document repair as the approved exception.

## Output Contract

Return `Mode`, `Invocation` (`manual` | `handoff`), `Safety`, public `State`, `Approval`, `Mutation`, `Files changed`, `Verification`, `Routes`, `Commands`, `Preservation`, `Conflicts`, and `Next action`, using the exact literals and failure semantics in the contract's "Verification and report" section. `Mutation` is exactly `none` or `applied`; `Files changed` is exactly `None` or `AGENTS.md`. Approval and verification are separate fields, never folded into `Mutation`. For read-only, stopped, or semantically idempotent results, state exactly `Mutation: none` and `Files changed: None`. Name `CONFLICTING_CONTEXT` findings exactly.

## References

- [`references/agents-md-contract.md`](references/agents-md-contract.md) — marker, activation, routing, evidence, safety, helper API, and verification contract.
