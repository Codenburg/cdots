# Project profile: `.docs-guardian.yml`

Reference for `docs-guardian` v2.0. The profile moves every project-specific release convention out of the skill. Worked examples: [`profile-examples.md`](profile-examples.md).

## Location

One file at the repository root: `.docs-guardian.yml`. All paths inside it are repository-relative, use `/`, and must stay inside the repository.

## Schema 1

```yaml
schema: 1                      # required; only 1 is supported

version:                       # required
  source:                      # required; exactly one type
    type: json-field           # json-field | version-file | anchored-source | git-tag
    # json-field:      path, field
    # version-file:    path
    # anchored-source: path, pattern
    # git-tag:         tag_prefix (optional, default "")
  policy: semver               # required; v1 supports only "semver"
  prerelease:                  # required
    enabled: true              # false → only stable X.Y.Z versions are allowed
    stages: [alpha, beta, rc]  # required when enabled; ordered earliest → latest

changelog:                     # required
  path: CHANGELOG.md
  unreleased_heading: "## [Unreleased]"
  release_heading: "## [{version}] - {date}"
  sections: [Added, Changed, Deprecated, Removed, Fixed, Security, Breaking, Reverted, Notes]

roadmap:                       # optional; omit when the project has no roadmap
  path: ROADMAP.md
  version_prefix: "_Version:_" # optional; null/omitted → no version metadata line
  completion: remove-confirmed # remove-confirmed | none

readme:                        # optional; omit when README carries no version
  path: README.md
  version: update-existing     # update-existing | none
```

### `version.source`

| `type` | Fields | Read | Write on `BUMP` |
|---|---|---|---|
| `json-field` | `path`, `field` | Parse `path` as JSON; `field` is a dot-separated key path (for example `version` or `tool.version`) that must resolve to a string. | Replace only that string value; preserve all other bytes and formatting. |
| `version-file` | `path` | Whole file content with surrounding whitespace trimmed; must be a single line. | Replace the content with the new version; preserve the original trailing-newline convention. |
| `anchored-source` | `path`, `pattern` | See [Anchored-source selector](#anchored-source-selector). | Replace only the captured span; every other byte stays identical. |
| `git-tag` | `tag_prefix` (optional) | Read existing tags only (`git tag --list`); current version is the highest SemVer precedence among tags of the form `<tag_prefix><semver>`; other tags are ignored. | **Nothing.** No file is written and no tag is ever created. The next version is always explicitly approved by the user and reported as `Tag: not created (user may create <tag_prefix><version>)`. |

For every type, the read value must be valid under `version.policy` (SemVer 2.0.0 without build metadata; a leading `v` is only allowed as part of `tag_prefix` or outside the capture group). Invalid value → stop.

`git-tag` with no matching tag → stop and ask the user for the explicit current/initial version; never assume `0.0.0` or `0.1.0`.

### Anchored-source selector

`anchored-source` is for versions that live inside source code (for example a Go constant):

- `path` — exactly one file.
- `pattern` — a regular expression with **exactly one capturing group**; that group is the version. Non-capturing groups `(?:…)` are allowed; named groups count as capturing. Use the portable subset shared by RE2 and ECMAScript: no lookaround, no backreferences, no inline flags.
- The pattern is applied to each line of the file independently; `^` and `$` anchor the line. Anchor both ends whenever possible.
- Across the whole file the pattern must match **exactly once** (one matching line, one match on it).
- Zero matches, more than one match, a pattern with zero or several capturing groups, an empty capture, or a capture that is not a valid version under `version.policy` → **stop**, report the count/reason, and change nothing. Never fall back to a looser pattern.
- Writing replaces only the captured span; after writing, re-run the selector and require exactly one match capturing the new version.

Quote patterns with single quotes in YAML so backslashes are literal.

### `version.policy` and `version.prerelease`

- `policy: semver` — `MAJOR.MINOR.PATCH` with optional `-<stage>.<n>` pre-release suffix where `<stage>` is one of `prerelease.stages` and `<n>` is a positive integer. Other values are unsupported in v1 → stop.
- `prerelease.enabled: false` — any current pre-release value or requested pre-release transition → stop and ask.
- `prerelease.stages` — defines promotion order (for example `alpha → beta → rc → stable`). A current version whose stage is not listed → stop.
- Pre-release train semantics are in [`conventions.md`](conventions.md).

### `changelog`

- `path` — the CHANGELOG file. If it does not exist, the first CHANGELOG write creates it only as part of an approved exact plan.
- `unreleased_heading` — the literal heading line for unreleased notes; it must appear at most once and is always kept.
- `release_heading` — a heading template; must contain `{version}` exactly once and may contain `{date}` at most once. Its leading `#` run defines the release level; subsections use one level deeper (`## …` → `### <section>`).
- `{version}` — the approved new version, exactly as written to the version source (for `git-tag`: the approved version without `tag_prefix`).
- `{date}` — the current date in **ISO `YYYY-MM-DD`, local time zone** of the machine running the skill (not UTC).
- `sections` — the ordered, accepted subsection names. Entries are written only under these names, in this order; empty subsections are never written.

### `roadmap` (optional)

- `path` — the pending-only roadmap.
- `version_prefix` — when set, a line starting with this prefix followed by a version is the version metadata. On `BUMP`, update it only if exactly one such line exists; zero → leave the roadmap version alone; several → stop and ask.
- `completion` — `remove-confirmed` removes a matched pending item only after explicit user confirmation; `none` never edits pending items.

### `readme` (optional)

- `update-existing` — on `BUMP`, replace occurrences of the current version in existing version text/badges of `path`; list each occurrence in the exact plan. Never add a badge or version text that does not exist.
- `none` — the README is never touched.

## Validation

Validate strictly before any other step:

1. `schema` is exactly `1`.
2. Required keys exist; no unknown keys at any level; values have the documented types/enums.
3. Every path is repository-relative, inside the repository, and (except a not-yet-created CHANGELOG) exists.
4. The version source reads exactly one valid version (selector rules above).
5. `release_heading` placeholder counts are correct; `sections` is non-empty with unique names.

Any failure → `Readiness: awaiting decision`, `Profile: invalid: <exact reason>`, `Mutation: none`. Never repair a profile silently; propose a corrected profile as an exact plan if useful.

## Drafting a missing profile

When `.docs-guardian.yml` does not exist:

1. Inspect the repository read-only for version-source candidates, for example:
   - a JSON manifest with a top-level string `version` (`package.json`, `composer.json`) → `json-field`;
   - a `VERSION`/`version.txt` file holding only a version → `version-file`;
   - a single version constant/assignment in source or TOML/YAML (`const Version = "…"` in Go, `version = "…"` in `pyproject.toml`/`Cargo.toml`) → `anchored-source` with an anchored pattern that matches exactly once;
   - SemVer tags with a consistent prefix and no in-tree version → `git-tag`.
2. Locate the CHANGELOG and infer `unreleased_heading`, `release_heading`, and `sections` from existing entries; with no CHANGELOG, propose the Keep a Changelog defaults at `CHANGELOG.md`.
3. Locate an optional ROADMAP (and its version metadata line) and README version text/badge.
4. If exactly one plausible configuration results, show the complete drafted YAML plus the evidence for each field as part of the exact plan. Write the file only after explicit approval. If the user declines, stop with `Mutation: none`.

Never write a drafted profile without approval and never proceed on an unapproved draft.

## v1 limits (stop and ask)

Docs-Guardian v1 supports exactly one release version per repository. Stop and ask instead of picking:

- **More than one plausible version source** (for example `package.json` `version` and a `VERSION` file, or a Go constant and SemVer tags, or a manifest version that disagrees with the latest tag) → present the candidates as a closed set and ask which one is authoritative; do not draft until the user chooses.
- **Multiple independently versioned packages** (workspace/monorepo packages with their own versions, several Go modules, several manifests) → report that v1 does not support per-package versioning and ask whether one source is the repository's single release version; if not, stop.
- **Any field that cannot be determined with confidence** (CHANGELOG format, pre-release stages, README version) → ask one question at a time.

Silence is never consent: no profile, no draft write, and no release write happen on a guess.
