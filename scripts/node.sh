# shellcheck shell=bash
# Sourced by cdots: installed() exits 0 iff present (no network, sudo or
# writes); install() installs non-interactively and never edits shell rc files;
# paths() prints what install() creates.
#
# Node.js LTS via fnm (runs after fnm.sh, which installs ~/.local/share/fnm/fnm),
# set as the default version. FNM_DIR pins fnm's data dir to ~/.local/share/fnm
# (fnm would otherwise follow XDG_DATA_HOME).

installed() {
  local fnm="$HOME/.local/share/fnm/fnm"
  export FNM_DIR="$HOME/.local/share/fnm"
  [ -x "$fnm" ] || return 1
  "$fnm" list | grep '^\* v[0-9]' >/dev/null
}

install() {
  local fnm="$HOME/.local/share/fnm/fnm"
  export FNM_DIR="$HOME/.local/share/fnm"
  [ -x "$fnm" ] || { echo "node: fnm is not installed in $HOME/.local/share/fnm" >&2; return 1; }
  "$fnm" install --lts
  "$fnm" default lts-latest
}

paths() {
  printf '%s\n' "$HOME"/.local/share/fnm/{node-versions,aliases}/*
}
