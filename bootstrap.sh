#!/bin/sh
# Fresh machine: install git and go if missing, get the cdots repo, build
# cdots, then open the cdots TUI or run `cdots apply`.
#
#   sh bootstrap.sh              # set up this machine in the TUI
#   sh bootstrap.sh --yes        # no TUI: run `cdots apply`
#   sh bootstrap.sh --dry-run    # print the plan (bootstrap itself still
#                                # installs missing git/go, clones and builds)
#   curl -fsSL <url>/bootstrap.sh | sh -s -- --dry-run   # piped: pass args after -s --
#
# With no arguments and a terminal (/dev/tty opens and stdout is a terminal)
# it opens the TUI, reading keys from /dev/tty since a piped script's stdin
# is the pipe. Otherwise, or with --yes, it runs `cdots apply` with the
# remaining arguments.
#
# Missing git/go are installed with a metadata refresh first (pacman -Syu,
# dnf --refresh, apt-get update), only when something is missing.
set -eu

# Drop --yes from the arguments; the rest go to `cdots apply`.
yes=""
for arg; do
  shift
  if [ "$arg" = --yes ]; then yes=1; else set -- "$@" "$arg"; fi
done

. /etc/os-release
case "${ID:-}" in
  cachyos | fedora | linuxmint) ;;
  *)
    echo "bootstrap: unsupported distro '${ID:-unknown}' (supported: cachyos, fedora, linuxmint)" >&2
    exit 1
    ;;
esac

missing=""
command -v git >/dev/null 2>&1 || missing="git"
if ! command -v go >/dev/null 2>&1; then
  case "$ID" in
    cachyos) missing="${missing:+$missing }go" ;;
    fedora) missing="${missing:+$missing }golang" ;;
    linuxmint) missing="${missing:+$missing }golang-go" ;;
  esac
fi
if [ -n "$missing" ]; then
  echo "bootstrap: installing $missing"
  # shellcheck disable=SC2086 # $missing is a word list
  case "$ID" in
    cachyos) sudo pacman -Syu --needed --noconfirm $missing ;;
    fedora) sudo dnf install -y --refresh $missing ;;
    linuxmint)
      sudo apt-get update
      sudo env DEBIAN_FRONTEND=noninteractive apt-get install -y $missing
      ;;
  esac
fi

# Use the checkout this script lives in; otherwise clone (or reuse) the repo.
repo=""
if [ -f "$0" ]; then
  here=$(cd "$(dirname "$0")" && pwd)
  [ -f "$here/config/base.toml" ] && repo=$here
fi
if [ -z "$repo" ]; then
  repo=${CDOTS_DIR:-$HOME/cdots}
  if [ ! -e "$repo" ]; then
    git clone https://github.com/Codenburg/cdots.git "$repo"
  fi
  if [ ! -f "$repo/config/base.toml" ]; then
    echo "bootstrap: $repo exists but is not a cdots checkout (no config/base.toml)" >&2
    exit 1
  fi
fi

cd "$repo"
# GOTOOLCHAIN=auto: an older distro go (Fedora pins local) fetches the go.mod toolchain.
CGO_ENABLED=0 GOTOOLCHAIN=auto go build -o cdots .
if [ -z "$yes" ] && [ "$#" -eq 0 ] && [ -t 1 ] && (: </dev/tty) 2>/dev/null; then
  exec ./cdots </dev/tty
fi
exec ./cdots apply "$@"
