# shellcheck shell=bash
# Sourced by cdots: installed() exits 0 iff present (no network, sudo or
# writes); install() installs non-interactively and never edits shell rc files.
#
# Node.js LTS via fnm (runs after fnm.sh), set as the default version.

installed() {
  local fnm="${XDG_DATA_HOME:-$HOME/.local/share}/fnm/fnm"
  [ -x "$fnm" ] || fnm=$(command -v fnm) || return 1
  "$fnm" list | grep '^\* v[0-9]' >/dev/null
}

install() {
  local fnm="${XDG_DATA_HOME:-$HOME/.local/share}/fnm/fnm"
  [ -x "$fnm" ] || fnm=$(command -v fnm) || { echo "node: fnm is not installed" >&2; return 1; }
  "$fnm" install --lts
  "$fnm" default lts-latest
}
