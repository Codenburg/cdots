#!/bin/sh
# Fresh machine: install git and go if missing, find or get the cdots repo,
# build cdots, then open the cdots TUI or run `cdots apply`.
#
#   sh bootstrap.sh              # set up this machine in the TUI
#   sh bootstrap.sh --yes        # no TUI: run `cdots apply`
#   sh bootstrap.sh --dir DIR    # use (or clone into) this checkout
#   sh bootstrap.sh --dry-run    # print the plan (bootstrap itself still
#                                # installs missing git/go, clones and builds)
#   curl -fsSL <url>/bootstrap.sh | sh -s -- --dry-run   # piped: pass args after -s --
#
# Checkout, first match: --dir DIR (cloned when missing); the checkout this
# script lives in; the cdots git checkout the $HOME dotfile links point into
# (the one with most links); else ${CDOTS_DIR:-~/cdots} (cloned when
# missing). A checkout it did not just clone, other than its own, gets a
# `git pull --ff-only` first (a failed pull is a warning).
#
# With no arguments and a terminal (/dev/tty opens and stdout is a terminal)
# it opens the TUI, reading keys from /dev/tty since a piped script's stdin
# is the pipe. Otherwise, or with --yes, it runs `cdots apply` with the
# remaining arguments.
#
# Missing git/go are installed with a metadata refresh first (pacman -Syu,
# dnf --refresh, apt-get update), only when something is missing. The names of
# the packages that brings go to cdots/bootstrap-packages in the state dir
# (${XDG_STATE_HOME:-~/.local/state}); `cdots apply` moves them to its record.
set -eu

# Drop --yes and --dir DIR from the arguments; the rest go to `cdots apply`.
yes=""
dir=""
dir_set=""
want_dir=""
for arg; do
  shift
  if [ -n "$want_dir" ]; then
    dir=$arg want_dir=""
    continue
  fi
  case "$arg" in
    --yes) yes=1 ;;
    --dir | -dir) dir_set=1 want_dir=1 ;;
    --dir=* | -dir=*) dir_set=1 dir=${arg#*=} ;;
    *) set -- "$@" "$arg" ;;
  esac
done
if [ -n "$want_dir" ] || { [ -n "$dir_set" ] && [ -z "$dir" ]; }; then
  echo "bootstrap: --dir needs a directory" >&2
  exit 1
fi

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
list_packages() {
  case "$ID" in
    cachyos) pacman -Qq ;;
    fedora) rpm -qa --qf '%{NAME}\n' ;;
    linuxmint) dpkg-query -W -f '${Package}\t${db:Status-Status}\n' | awk '$2 == "installed" { print $1 }' ;;
  esac | sort -u
}
if [ -n "$missing" ]; then
  echo "bootstrap: installing $missing"
  before=$(list_packages)
  status=0
  # shellcheck disable=SC2086 # $missing is a word list
  case "$ID" in
    cachyos) sudo pacman -Syu --needed --noconfirm $missing ;;
    fedora) sudo dnf install -y --refresh $missing ;;
    linuxmint)
      sudo apt-get update &&
        sudo env DEBIAN_FRONTEND=noninteractive apt-get install -y $missing
      ;;
  esac || status=$?
  # The new package names, for the install record cdots apply keeps. Also when
  # the install failed: it may have installed some, and the next run finds them.
  case "${XDG_STATE_HOME:-}" in /*) state=$XDG_STATE_HOME ;; *) state=$HOME/.local/state ;; esac
  mkdir -p "$state/cdots"
  # Listing the old names twice leaves only the new ones unique. Without the
  # old names every package would look new.
  if [ -n "$before" ]; then
    { printf '%s\n' "$before" "$before"; list_packages; } | sort | uniq -u >>"$state/cdots/bootstrap-packages"
  fi
  [ "$status" -eq 0 ] || exit "$status"
fi

is_checkout() { [ -f "$1/config/base.toml" ]; }
# is_git_top DIR: DIR is a git checkout's top level (not just inside one).
is_git_top() {
  [ "$(git -C "$1" rev-parse --show-toplevel 2>/dev/null)" = "$(cd -P "$1" && pwd -P)" ]
}

# Print, one line per link, the cdots git checkout each dotfile link under
# $HOME points into: a symlink at ~/<path> to <dir>/home/<layer>/<path>,
# where <dir> holds config/base.toml and is a git checkout's top level. Only
# ~/.* and the symlinks under ~/.config are read.
link_checkouts() {
  {
    find "$HOME" -mindepth 1 -maxdepth 1 -name '.*' -type l
    if [ -d "$HOME/.config" ]; then find -H "$HOME/.config" -type l; fi
  } 2>/dev/null | while IFS= read -r link; do
    rel=${link#"$HOME"/}
    target=$(readlink "$link") || continue
    case "$target" in /*) ;; *) target=$(dirname "$link")/$target ;; esac
    layer=${target%/"$rel"} && layer=${layer##*/} # one path component
    case "$target" in */home/"$layer"/"$rel") ;; *) continue ;; esac
    d=$(cd -P "${target%/home/"$layer"/"$rel"}" 2>/dev/null && pwd -P) || continue
    is_checkout "$d" && is_git_top "$d" && echo "$d"
  done
  return 0
}


# Pick the checkout (see the header); pull=1 when it is reused, not cloned.
repo=""
pull=""
if [ -n "$dir_set" ]; then
  repo=$dir
  if [ -e "$repo" ]; then pull=1; else git clone https://github.com/Codenburg/cdots.git "$repo"; fi
elif [ -f "$0" ] && is_checkout "$(cd "$(dirname "$0")" && pwd)"; then
  repo=$(cd "$(dirname "$0")" && pwd)
else
  in_use=$(link_checkouts | sort | uniq -c | sort -k1,1nr -k2 | head -n 1 | sed 's/^ *[0-9]* //')
  if [ -n "$in_use" ]; then
    echo "bootstrap: using $in_use, the cdots checkout your dotfile links point into"
    repo=$in_use pull=1
  else
    repo=${CDOTS_DIR:-$HOME/cdots}
    if [ -e "$repo" ]; then pull=1; else git clone https://github.com/Codenburg/cdots.git "$repo"; fi
  fi
fi
if ! is_checkout "$repo"; then
  echo "bootstrap: $repo exists but is not a cdots checkout (no config/base.toml)" >&2
  exit 1
fi
if [ -n "$pull" ] && ! is_git_top "$repo"; then
  echo "bootstrap: warning: $repo is not a git checkout's top level; building it without pulling" >&2
elif [ -n "$pull" ]; then
  echo "bootstrap: updating $repo (git pull --ff-only)"
  git -C "$repo" pull --ff-only || echo "bootstrap: warning: git pull failed in $repo; building it as it is" >&2
fi

cd "$repo"
# GOTOOLCHAIN=auto: an older distro go (Fedora pins local) fetches the go.mod toolchain.
CGO_ENABLED=0 GOTOOLCHAIN=auto go build -o cdots .

# Warn when dotfile links point into another cdots checkout (--dir or this
# script's own checkout can differ from the one in use).
here=$(pwd -P)
others=$(link_checkouts | while IFS= read -r d; do
  [ "$d" = "$here" ] || echo "$d"
done | sort | uniq -c)
if [ -n "$others" ]; then
  echo "bootstrap: warning: dotfile links point into another cdots checkout (links, checkout):" >&2
  echo "$others" >&2
  echo "bootstrap: applying from $here relinks the ones this host links to $here" >&2
fi
if [ -z "$yes" ] && [ "$#" -eq 0 ] && [ -t 1 ] && (: </dev/tty) 2>/dev/null; then
  exec ./cdots </dev/tty
fi
exec ./cdots apply "$@"
