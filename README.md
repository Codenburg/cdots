# cdots

One command that sets up any of my machines: it installs all my software and
links my dotfiles, adapting to the distro (CachyOS, Fedora, Linux Mint) and to
the specific host. Run it on a fresh install; re-running it later only fills in
what's missing.

cdots is a single Go binary. This repo also holds the config and the dotfiles.

## Quick start

Fresh machine (cloning needs `git`; on a fresh Mint run `sudo apt install git`
first):

```sh
git clone https://github.com/Codenburg/cdots.git && sh cdots/bootstrap.sh
```

or, without cloning first (needs the repo pushed to GitHub):

```sh
curl -fsSL https://raw.githubusercontent.com/Codenburg/cdots/main/bootstrap.sh | sh
```

`bootstrap.sh` installs `git` and `go` if they are missing, picks a checkout,
builds `./cdots` inside it (fetching the Go toolchain `go.mod` asks for when
the distro's is older) and then opens the [TUI](#tui). The checkout is the
first of:

1. `--dir DIR`, cloned there when `DIR` does not exist;
2. the checkout `bootstrap.sh` lives in (`sh cdots/bootstrap.sh`);
3. the cdots checkout your dotfiles are already linked from: the `$HOME`
   symlinks (`~/.*` and under `~/.config`) pointing at
   `<dir>/home/<layer>/<same path>`, where `<dir>` holds `config/base.toml`
   and is a git checkout (with several, the one with most links);
4. `${CDOTS_DIR:-~/cdots}`, cloned there when it does not exist.

A checkout bootstrap reuses (1, 3 or 4 when it already exists) gets a
`git pull --ff-only` before the build when it is a git checkout's top level
(otherwise bootstrap warns and builds it without pulling); when the pull fails (offline, local
commits, a branch without upstream) bootstrap warns and builds it as it is.
A host with no host file yet starts on
Profiles, so you pick its roles first. When piped (`curl ... | sh`), stdin is
the script, so the TUI reads the keyboard from `/dev/tty`.

Without a terminal (`/dev/tty` cannot be opened, or stdout is not a terminal)
or with `--yes`, it runs `./cdots apply` instead, as for scripts and headless
machines. Any other arguments also run `./cdots apply`, passed on (piped:
after `sh -s --`):

```sh
sh cdots/bootstrap.sh --yes                     # no TUI: plain cdots apply
curl -fsSL https://raw.githubusercontent.com/Codenburg/cdots/main/bootstrap.sh | sh -s -- --yes
curl -fsSL https://raw.githubusercontent.com/Codenburg/cdots/main/bootstrap.sh | sh -s -- --dry-run
```

`--dry-run` makes cdots only print the plan, but bootstrap itself still
installs missing `git`/`go`, clones and builds first.

`--dir` is bootstrap's own (it is not passed to `cdots apply`), so
`sh cdots/bootstrap.sh --dir DIR` still opens the TUI.

Before the TUI or apply, bootstrap warns (on stderr; with the TUI, visible
again after quitting) when dotfile links point into a cdots checkout other
than the one it uses (with `--dir`, the script's own checkout, or links
split between checkouts), listing each checkout with its number of links. Applying then
relinks the ones this host gets to the checkout in use; the TUI says so too
(see [TUI](#tui)).

On CachyOS, the first bootstrap (when `git`/`go` are missing) and any apply
that installs something run a full `pacman -Syu` system upgrade (see
[What `cdots apply` does](#what-cdots-apply-does)).

Already set up: the binary is `./cdots` in the checkout (not on PATH), so run it
from there (rebuild with `go build -o cdots .` after pulling):

```sh
cd ~/cdots                                # your checkout
./cdots                                   # interactive TUI (see below)
./cdots info                              # distro, host, profile, merged lists
./cdots apply --dry-run                   # ok / install / link / replace / unlink / write per item, changes nothing
./cdots apply --dry-run --distro fedora   # preview another distro (fedora|mint|cachyos)
./cdots apply --skip vim,~/.bashrc        # leave these items out of this run
./cdots apply                             # install what's missing, link dotfiles
./cdots rollback --dry-run                # what a rollback would remove, restore and keep
./cdots rollback develop                  # undo one role (no role: everything), asks once
./cdots help                              # usage
```

`--dir DIR` (accepted by `info`, `apply` and `rollback`) points cdots at a checkout; by
default it uses the executable's directory when that holds `config/base.toml`,
else the current directory.

Plan statuses: `ok` already there; `install` missing, will be installed;
`link` dotfile target missing, will be symlinked; `replace` something else is
at the target, it is backed up and replaced by the symlink; `unlink` a stale
symlink into the repo's `home/` (see [Dotfiles](#dotfiles)), it is removed;
`write` a file cdots generates (Alacritty's `local.toml`, see
[Display](#display)) is missing or differs, it is written.

`--distro` only works with `--dry-run`: it previews another distro's plan from
this machine without probing anything.

`--skip a,b` leaves the named items out of this run (names as the plan shows
them, comma-separated; repeating `--skip` adds more; each must be an item that is not `ok`, otherwise apply
stops with an error); the summary ends with `, N skipped (a, b)`. To skip an
item on every run, add it to the host file's `skip` key.

## TUI

`./cdots` with no arguments, in a terminal, opens the TUI (without a terminal,
for example in a pipe, it prints the usage and exits 1 as before). It is a thin
layer over the same config, plan and apply code.

Each action takes one confirmation: Display applies right away, Profiles
and Review installation show the plan once and `enter` runs it; Rollback
shows the plan and `y` runs it. The main menu is Review installation (`a`),
Profiles (`p`), Display (`d`), Rollback (`r`), Benchmarks (soon) and Quit;
every action returns to it with its result in a box right below the menu.

The box is green when it worked and red when it failed, and says what happened
and what it means:

```
╭──────────────────────────────────────────╮
│ ✓ Display set to Small                   │
│ Font 10.5, padding 6. Applied right now. │
╰──────────────────────────────────────────╯
```

It stays until another screen opens. A failed installation or rollback names
what failed, e.g. "Could not install: balenaEtcher, Zed.", with "and N more"
when they do not all fit (the terminal output lists each step). When saving
fails on Display, Profiles or Review installation (`s`), the red box shows on
that screen, above the keys, and nothing was changed.

- **Main screen**: version (`dev (branch @ commit)` from the checkout), the
  detected system (distro and its base, package managers, kernel, host and
  host file, roles, and a quick check: config loads, dotfiles linked, stale
  links), the display size, the checkout it runs from (with "your dotfiles
  are linked from another checkout: <dir>" when this host's dotfile links
  point into another cdots checkout) and the menu. Benchmarks is a placeholder
  ("soon").
- **Review installation** (`a`): probes the machine and shows the plan
  grouped by package manager, AUR, Flatpak, scripts and dotfiles.
  `enter` (Start installation) suspends the TUI and runs
  `cdots apply --dir <repo>` in the normal terminal, so sudo, pacman and
  paru can prompt; press Enter afterwards to return to the menu, which shows
  "Installation finished", with what was skipped, or "Installation failed",
  with what failed.
  A dotfile linked from another cdots checkout shows as
  `relink ~/<path> (linked from <dir>)` instead of `replace`, under a notice
  naming that checkout: applying relinks it to the checkout the TUI runs
  from (the old link goes to the backup dir); to keep the other checkout,
  quit and run `./cdots` there. `cdots apply --dry-run` still lists it as
  `replace`.
  Choose what to skip: each pending item has a checkbox (the Flathub remote,
  stale-link removals and the Display file have none). Move with the arrows, `space` unticks
  an item and the summary shows `N to do, M skipped, K ok`; `enter` then runs
  `cdots apply --skip <unticked items>`. `s` adds the unticked items to the
  host file's `skip` key (kept on every run; same rewrite rules as Profiles)
  and rebuilds the plan.
- **Profiles** (`p`; where the TUI starts when the host has no host file
  yet): the first time it opens it probes what is installed, for the items
  of every role, and keeps that until an installation runs (closing and
  reopening Profiles reuses it; each opening only rereads the config,
  dotfiles and display file, so a Display change shows). Tick roles with
  `space`; the plan under the list follows the ticks at once, without
  reading or probing anything: everything apply would do with those roles,
  including pending items of base and stale-link removals for unticked
  roles (their packages stay installed). Pending changes come first, then
  one count per group already in place (e.g. `Packages: 13 ok`). Press `o`
  to show or hide those names and `pgup`/`pgdn` to scroll.
  Only `enter` confirms; `esc` discards the ticks. **Save** writes
  `roles = [...]` to `config/hosts/<hostname>.toml` and returns to the menu
  with "Roles saved: ...".
  **Save and apply** also applies pending dotfile changes. **Save and install**
  runs the full plan when software is missing. Both run in the normal terminal.
  The host file is created if missing; an existing file keeps everything
  else, comments included. If the layout prevents an automatic edit, nothing
  is written and the TUI says to edit it by hand.
- **Display** (`d`): Small (laptops up to ~14″: font 10.5, padding 6),
  Medium (15–24″: font 12, padding 10) or Large (27″+ or 4K: font 14,
  padding 14) for Alacritty. When a connected monitor's EDID
  (`/sys/class/drm/*/edid`) gives its size, the largest one suggests a size
  (4K wide or 26.5″+ Large, 14.5″+ Medium, else Small); otherwise pick one.
  The cursor starts on the current size, else the suggested one, else
  Medium. `enter` writes `display = "<size>"` to the host file (same
  rewrite rules as Profiles) and, where `alacritty.toml` is linked, writes
  `~/.config/alacritty/local.toml` right away (nothing else runs), then
  returns to the menu with "Display set to Medium". When `alacritty.toml`
  is not linked yet the menu says "Display saved as Medium", not active yet (the
  installation that links it writes the file); when the write fails it says
  "Display not applied": the size was saved, and why the file was not written. `esc` cancels.
- **Rollback** (`r`): lists Everything and each role cdots recorded something
  of, with the cursor on the first role, and says in one line what each means
  for you. Below, the highlighted one in plain words: the apps you lose, the
  settings that go back to how they were, what stays, and the role that is
  turned off (`pgup`/`pgdn` scroll). Items show by the names in
  [`config/apps.toml`](#app-names). Dependencies, Flatpak support and other
  internals are one counted line; `o` shows or hides them, each with its
  reason. All are planned once, when the screen opens. A line above the
  summary says that `y` does it for real: only `y`
  confirms (`enter` does not, so a double `enter` cannot remove software):
  it suspends the TUI and runs `cdots rollback [ROLE] --yes --dir <repo>` in
  the normal terminal; press Enter afterwards to return to the menu, which
  shows "Rolled back develop", with the roles now off, or "Rollback of develop
  failed", with what failed. When there is nothing
  to undo it says so and `y` does nothing. `esc` goes back. See
  [Rollback](#rollback).

Keys are shown at the bottom of each screen: arrows or `j`/`k` to move,
`enter` to select, `esc` to go back, `q` to quit. Lists wrap to the terminal
width. The logo needs about 105x33; on a smaller terminal it is hidden and the
main screen shrinks (title, then the system box, then the menu descriptions
go) so the menu always stays visible. So does the result: when it does not fit
with its border, its title becomes a solid green or red bar, then only the main
keys show, and a long error is cut at the end.

## Layout

```
config/base.toml               every machine
config/roles/<role>.toml       per role: desktop, develop, server (empty)
config/cachyos.toml            per distro: names/sources that differ,
config/fedora.toml               top level for base, [<role>] tables per role
config/mint.toml
config/hosts/<hostname>.toml   per host, optional: picks the roles
config/apps.toml               name and description of each item (Rollback screen)
config/installed/<hostname>.json  what an apply from before the install record
                               installed there (see Rollback)
scripts/<name>[.<distro>].sh   software that doesn't come from a repo
home/base/                     dotfiles for every machine, mirrors $HOME
home/<role>/                   dotfiles for one role, mirrors $HOME
bootstrap.sh                   fresh-machine entry point
internal/record/               the record of what apply installed
internal/rollback/             plans and runs cdots rollback from that record
internal/tui/                  the TUI (Bubble Tea v2) and its embedded logo
```

## Config format

| Key        | Where                  | Meaning                                         |
|------------|------------------------|-------------------------------------------------|
| `packages` | every level            | native packages (pacman / dnf / apt)            |
| `flatpaks` | every level            | Flathub app IDs, installed per user             |
| `scripts`  | every level            | script names from `scripts/`, run in order      |
| `aur`      | CachyOS only           | AUR packages, installed with `paru`             |
| `roles`    | host files only        | roles to apply, from `config/roles/`            |
| `skip`     | host files only        | drop inherited items, or `~/...` dotfiles       |
| `display`  | host files only        | `small`, `medium` or `large` (Alacritty size; unset: suggested, else medium) |
| `[<role>]` | distro files only      | table with the list keys above, for that role   |

```toml
# config/base.toml (complete): same package name on pacman, dnf and apt
packages = ["unzip", "git", "fish"]
scripts  = ["fish-shell"]

# config/roles/desktop.toml (complete)
packages = ["alacritty", "keepassxc", "flashrom", "flatpak"]
flatpaks = ["com.github.tchx84.Flatseal", "org.telegram.desktop", "com.rtosta.zapzap"]

# config/roles/develop.toml (complete)
scripts = ["fnm", "node", "codegraph", "herdr", "gentle-ai"]

# config/cachyos.toml (complete, comments trimmed)
packages = ["curl", "paru"]
[desktop]
packages = ["brave-bin", "ttf-jetbrains-mono-nerd", "localsend", "obsidian"]
aur      = ["balena-etcher"]
[develop]
packages = ["github-cli", "go", "python", "zed"]
scripts  = ["gentle-shell"]

# config/hosts/moby-dick.toml
roles = ["desktop", "develop"]
# packages = ["steam"]
# skip     = ["flashrom", "~/.config/alacritty/alacritty.toml"]
# display  = "small"
```

Rules:

- **Merge**: base, each role in the host file's `roles` order, the distro
  file's top level, the distro file's `[<role>]` table for each of those
  roles, then the host file; deduplicated, order kept, minus `skip`. Script
  run order follows the same merge, so `gentle-shell` sits at the end of each
  distro's `[develop]` table to run last.
- **Skip**: a `skip` entry is an item name (package, Flatpak, AUR package or
  script), or a dotfile written `~/<path>` that must be a file under
  `home/base/` or `home/<role>/` of a picked role; that dotfile is not
  linked (a symlink to it already in `$HOME` is planned as `unlink`).
- **Host file**: `config/hosts/<hostname>.toml`, then the short hostname
  (before the first dot). No file means no host profile and no roles: only
  base applies, and `cdots info` and the plan say so. Roles not picked by the
  host are ignored, including their distro tables and `home/<role>/`.
- **Errors**: unknown keys, `roles`, `skip` or `display` outside a host
  file, a `display` other than `small`, `medium` or `large`, a role
  with no `config/roles/<role>.toml` (or a name that isn't a plain name, or
  `base`), a distro `[table]` that isn't a role, a `skip` entry that matches
  nothing, a non-empty `aur` list on Fedora or Mint, and a listed script with
  no file.

### App names

`config/apps.toml` says how the TUI's Rollback screen shows each item (a failed
installation or rollback uses the names too): one
line with its real name and a few plain words on what it is.

```toml
"org.telegram.desktop" = { name = "Telegram", about = "chat" }
flatpak = { name = "Flatpak", about = "support for Flatpak apps", internal = true }
"~/.config/fish/config.fish" = { name = "Fish", about = "how the command line starts" }
```

Adding software or a dotfile means adding its line here: a test checks that
every package, Flatpak, AUR package and script of `config/*.toml` and
`config/roles/*.toml`, on every distro, and every file under `home/` (as
`~/...`) has one. The file's order is the display order: everyday apps first,
then tools. `internal = true` is for support other items need; the screen only
counts it. Unknown keys are errors. An item without a line, for example one
only a host file lists, shows its raw name.

## Scripts

For a script named `brave`, cdots uses `scripts/brave.<distro>.sh` if it
exists, else `scripts/brave.sh`. The file is sourced by bash and defines two
functions, plus `packages` when `install` installs some and `paths` when it
creates files outside them:

```bash
# scripts/brave.fedora.sh
installed() {                    # exit 0 = already there
  command -v brave-browser >/dev/null
}
install() {                      # runs only when missing
  sudo dnf install -y dnf-plugins-core
  sudo dnf config-manager addrepo --overwrite \
    --from-repofile=https://brave-browser-rpm-release.s3.brave.com/brave-browser.repo
  sudo dnf install -y brave-browser
}
paths() {                        # optional: what install creates
  echo /etc/yum.repos.d/brave-browser.repo
}
packages() {                     # optional: the packages install asks for
  printf '%s\n' dnf-plugins-core brave-browser
}
```

- `installed` has no side effects (no network, no sudo, no writes); it also
  runs in `--dry-run`.
- `install` is non-interactive and never edits shell rc files. PATH and
  shell setup live in the dotfiles (`home/base/.config/fish/`, `home/develop/.config/fish/conf.d/`).
- `paths` prints one absolute path per line, with no side effects; globs are
  fine, and paths that don't exist are ignored. cdots calls it before and
  after `install` and records only the paths that are new. Leave out packages
  and anything that holds the user's data.
- `packages` prints one package name per line. Of the packages that are new
  after `install`, cdots records these and what they need; any other is one
  you installed meanwhile, and stays yours.

## Dotfiles

`home/base/` and `home/<role>/` for each role the host picks mirror `$HOME`.
Each **file** gets its own symlink, for example
`~/.config/fish/config.fish -> <repo>/home/base/.config/fish/config.fish`.
The same file in two of those dirs is an error.
A file already at the target is moved to
`${XDG_STATE_HOME:-~/.local/state}/cdots/backup/<time>/` first.

Links left behind are removed: when the host stops picking a role, the old
symlinks under `$HOME` for that role's files still point into
`<repo>/home/`, and apply plans them as `unlink` (before the links). cdots
checks only the exact paths of the files under every `home/<layer>/` (picked
or not); it never scans the rest of `$HOME`. It removes a symlink only when it
points to a file inside `<repo>/home/`, checked again right before removing;
a symlink to a whole dir is yours and is left alone. A link to a file you
deleted from the repo is not found this way; remove it by hand.

### Display

`home/desktop/.config/alacritty/alacritty.toml` imports
`~/.config/alacritty/local.toml` and sets no `font.size` (Alacritty lets the
main file override what it imports). Wherever that `alacritty.toml` is
linked (hosts with the desktop role that don't skip it), apply writes that
`local.toml` (a real file, not a link) with the size's font and padding,
and only when its content differs, so a second apply changes nothing. A
`local.toml` that was there before cdots first writes it is kept in the
backup dir. The
size is the host file's `display`; when unset, the one suggested from the
monitor's EDID (as on the Display screen), else Medium; the TUI's System box
then shows e.g. `not set · small (suggested)`. Hosts that don't link
`alacritty.toml` get no `local.toml`, even with `display` set.

## What `cdots apply` does

- Runs as your normal user. `sudo` is used for `pacman`, `dnf` and `apt-get`,
  always with their non-interactive flags, and inside distro scripts for
  package-manager setup (Brave's official apt keyring/sources on Mint and dnf
  repo on Fedora; Etcher's `.rpm`/`.deb` install) and for the login shell
  (`fish-shell` adds fish to `/etc/shells` if needed and runs `chsh`, or
  `usermod` where `chsh` is missing, only when your shell isn't fish yet).
  `paru` runs as you.
- Refuses to run as root (except with `--dry-run`). Before the first step that
  needs sudo it runs `sudo -v` once; if that fails, every sudo step is skipped
  and counted as failed, while the other steps still run.
- Flatpaks are installed per user (`flatpak install --user`), no sudo. The
  Flathub remote is first added per user when missing
  (`flatpak remote-add --user --if-not-exists flathub ...`).
- A failed step prints an error and the run continues. Failures are listed at
  the end and the exit code is non-zero.
- Ctrl-C stops the running command; cdots records what it installed, runs no
  other step and exits non-zero.
- Package metadata is refreshed before installing, and only when something
  is missing:
  - CachyOS: one `sudo pacman -Syu --needed --noconfirm <missing packages>`,
    so installing anything (native or AUR) also upgrades the whole system;
    when only AUR packages are missing it is a plain `-Syu`. Then
    `paru -S --needed --noconfirm <aur packages>`.
  - Fedora: `sudo dnf install -y --refresh <missing packages>`.
  - Mint: `sudo apt-get update`, then
    `sudo env DEBIAN_FRONTEND=noninteractive apt-get install -y <missing packages>`.
  - If a batch install fails, each name is retried on its own without
    refreshing again (pacman retries use `-Su`).
- Where `~/.config/alacritty/alacritty.toml` is linked,
  `~/.config/alacritty/local.toml` is written in place (temp file, then
  rename) for the display size (see [Display](#display)) when it is missing
  or differs.
- Keeps a record of what it installed and what was already there, in
  `${XDG_STATE_HOME:-~/.local/state}/cdots/installed.json`:
  - Whether an item was there before cdots is decided the first time apply
    sees it and never changes, even if cdots reinstalls it later.
  - For what cdots installs it also keeps the packages that came with it, the
    paths a script created, the login shell a script replaced and the backup
    with the original of a link or `local.toml`. A new package that came only
    with the system upgrade is not recorded.
  - Each step's items are saved before it runs; the ones a failed step did
    not install are dropped again. Display in the TUI records `local.toml`
    the same way; `--dry-run` writes nothing.
  - If the record cannot be read or written, apply stops before installing.
    A step whose items cannot be recorded does not run and counts as failed;
    so does one that ran but whose result could not be recorded.
  - When `bootstrap.sh` installs `git`/`go`, it leaves the new package names in
    `cdots/bootstrap-packages` in the same dir; the next apply moves them to
    the record.
  - On a host where cdots was applied before it kept a record, the record
    starts from `config/installed/<hostname>.json` (full, then short
    hostname), only while the backup dir of the apply it names in `applied`
    exists: a reinstalled machine ignores it.
  - [`cdots rollback`](#rollback) undoes what the record says cdots did.
- Re-running only does what is missing; when nothing is missing, no package
  manager runs and nothing is upgraded.

## Rollback

```sh
./cdots rollback [ROLE] [--dry-run] [--yes] [--dir DIR]
```

Undoes what cdots installed and configured, going by the record `apply` keeps
(`installed.json`, see [What `cdots apply` does](#what-cdots-apply-does)):
one role, or everything without `ROLE`. It prints the plan, each item with its
reason, and asks once; only `y` or `yes` goes on, anything else changes
nothing and exits 1. `--dry-run` only prints the plan, `--yes` does not ask.
The [TUI](#tui)'s Rollback screen sums up the same plans in plain words and runs
this command.
With nothing to undo it says so and exits 0. Like apply, it refuses to run as
root and calls `sudo` itself.

A role covers what `config/roles/<role>.toml`, its distro table and
`home/<role>/` list, except what base, the distro file's top level, the host
file or another picked role also lists. The role need not be picked. What no
config lists any more is only undone with everything.

**Removes**, only when cdots installed it:

- Packages, and the ones that came with them, with `pacman -R`, `rpm -e` or
  `dpkg -r`: these take nothing else along and refuse a package something
  needs. When the batch fails, each name is tried on its own.
- Flatpak apps, then the runtimes nothing uses any more, then the Flathub
  remote and `flatpak` itself when no other app needs them. The apps' data
  stays.
- What the scripts created (`paths()`), with `sudo` outside `$HOME`.
- Dotfile links and Alacritty's `local.toml` where nothing was there before.
- The rolled back roles from the host file's `roles`, so the next apply does
  not install them again: the plan says the role "will be turned off on this
  machine". If the host file would not load without them (for
  example a `skip` entry that then matches nothing), it is left as it is.

**Restores** the originals of the dotfiles and `local.toml`, and the login
shell a script replaced. The originals are copied: the backup dir keeps them
for good.

**Keeps**, saying why:

- What was there before cdots, even if cdots reinstalled it later, and what
  is installed but not in the record.
- A package that something staying needs or brought, that you marked as explicitly
  installed after it came as a dependency, or that is your login shell.
- A dotfile or `local.toml` you replaced or edited, a script's symlink you
  repointed, and a login shell you changed since. Links, files and paths
  under `$HOME` are checked again right before they are touched.
- A link whose original is no longer in the backup dir.
- What an apply that died without a chance to record it (power cut, `kill -9`)
  was installing and is there now: cdots cannot tell whether you installed it
  since.

An item leaves the record once it is undone. A failed step is reported, the
rest still run, and the exit code is non-zero; running it again retries what
is left.

A machine where cdots was applied before it kept a record starts from
`config/installed/<hostname>.json`. Without that file nothing there counts as
installed by cdots, so everything is kept.

What a rollback does not undo:

- App data and settings, system upgrades (dependencies a later upgrade
  brought included), the cdots checkout and the backups.
- Empty dirs left where a dotfile was, config files you changed that belong
  to a removed package, and the line `fish-shell` may have added to
  `/etc/shells`.
- `base` stays in the config: the next `cdots apply` installs and links it
  again.

Removing a Node version cdots installed also removes the npm packages you
installed globally in it.

## Development

```sh
go test ./...          # run tests
go build -o cdots .    # rebuild the binary
```

`go.mod` needs Go 1.26 (the Charm v2 libraries). `bootstrap.sh` builds with
`GOTOOLCHAIN=auto`, so an older distro `go` (1.21+) downloads that toolchain
on the first build; do the same when rebuilding by hand on such a distro.
