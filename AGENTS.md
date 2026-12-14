<!-- agents-md-manager:managed:start -->
## Project essentials

- `cdots` is a single Go CLI (`main.go`, `internal/`) that installs software and links dotfiles per distro (cachyos, fedora, mint) and host.
- Lists live in `config/` (base, then the roles the host picks from `config/roles/`, then distro with its `[<role>]` tables, then `config/hosts/<host>.toml`), install scripts in `scripts/`, dotfiles in `home/base/` and `home/<role>/`.

## Commands

- Test: `go test ./...`
- Build: `go build -o cdots .`
- Preview without changes: `./cdots apply --dry-run`

## Context routing

- Editing `config/*.toml` or merge rules → `README.md` (Config format) → keys, merge order and errors.
- Adding or changing a script in `scripts/` → `README.md` (Scripts) → `installed()`/`install()` contract and `<name>.<distro>.sh` resolution.
- Changing install, sudo or dotfile behavior → `README.md` (Dotfiles; What `cdots apply` does) → documented behavior to keep in sync.
<!-- agents-md-manager:managed:end -->

## Working rule

cdots stays simple.

- Trust the package managers; no transaction simulation, hooks, evidence files, approval steps or safety frameworks.
- Tests cover only pure logic (config, merging, planning, parsing); no E2E harnesses or committed test output.
- README.md is the only project doc; don't add ADRs or policy docs unless I ask.
