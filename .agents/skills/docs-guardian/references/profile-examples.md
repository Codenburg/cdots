# Profile examples

Worked `.docs-guardian.yml` examples for `docs-guardian` v2.0. Schema and rules: [`profile.md`](profile.md).

## Lantern Atlas (JSON release manifest)

Lantern Atlas is a fictional desktop star-chart tool. It keeps its version in a standalone JSON release manifest, stores release notes and planning docs separately, and tracks pre-release stages and roadmap version metadata.

```yaml
schema: 1

version:
  source:
    type: json-field
    path: release/manifest.json
    field: release.version
  policy: semver
  prerelease:
    enabled: true
    stages: [alpha, beta, rc]

changelog:
  path: release/CHANGELOG.md
  unreleased_heading: "## [Unreleased]"
  release_heading: "## [{version}] - {date}"
  sections: [Added, Changed, Deprecated, Removed, Fixed, Security, Breaking, Reverted, Notes]

roadmap:
  path: planning/ROADMAP.md
  version_prefix: "Published atlas:"
  completion: remove-confirmed

readme:
  path: README.md
  version: update-existing
```

`BUMP` from `2.4.0` to `2.4.1` on 2030-04-16 (local date):

- `release/manifest.json`: `release.version`: `2.4.0` → `2.4.1`;
- `README.md`: existing `2.4.0` version text/badge occurrences → `2.4.1`;
- `release/CHANGELOG.md`: new `## [2.4.1] - 2030-04-16` below `## [Unreleased]`;
- `planning/ROADMAP.md`: `Published atlas: 2.4.0` → `Published atlas: 2.4.1`;
- `Tag: not applicable`.

## Go service (version constant in source)

A Go module with no package manifest version. The release version lives in a constant:

```go
// internal/version/version.go
package version

const Version = "0.8.2"
```

```yaml
schema: 1

version:
  source:
    type: anchored-source
    path: internal/version/version.go
    pattern: '^const Version = "([0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.]+)?)"$'
  policy: semver
  prerelease:
    enabled: false

changelog:
  path: CHANGELOG.md
  unreleased_heading: "## [Unreleased]"
  release_heading: "## [{version}] - {date}"
  sections: [Added, Changed, Deprecated, Removed, Fixed, Security]
```

The pattern has exactly one capturing group (the `(?:…)` suffix group is non-capturing) and matches exactly one line. If a second `const Version = "…"` line appeared, or the constant moved into a `const (…)` block so the anchored line no longer matches, Docs-Guardian stops instead of guessing. `BUMP` to `0.9.0` rewrites only the captured `0.8.2`. No ROADMAP or README is configured, so neither is read or touched.

### Variant: version only in Git tags

If the Go project has no version constant and releases are marked only by tags such as `v0.8.2`:

```yaml
version:
  source:
    type: git-tag
    tag_prefix: v
  policy: semver
  prerelease:
    enabled: false
```

Docs-Guardian reads existing tags only, reports current `0.8.2`, asks the user to approve the exact next version (for example `0.9.0`), writes only the CHANGELOG entry `## [0.9.0] - <local date>`, and reports `Tag: not created (user may create v0.9.0)`. It never creates the tag.

If the same repository had both the constant and SemVer tags, that is two plausible version sources: without a profile, Docs-Guardian stops and asks which one is authoritative (v1 limit).
