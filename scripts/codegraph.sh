# shellcheck shell=bash
# Sourced by cdots: installed() exits 0 iff present (no network, sudo or
# writes); install() installs non-interactively and never edits shell rc files;
# paths() prints what install() creates.
#
# CodeGraph CLI (npm @colbymchenry/codegraph), installed globally under fnm's
# default Node (runs after node.sh). Gentle Shell's setup does not install it.
# MCP wiring into any agent is left to the user.

installed() {
  [ -x "$HOME/.local/share/fnm/aliases/default/bin/codegraph" ]
}

install() {
  local bin="$HOME/.local/share/fnm/aliases/default/bin"
  [ -d "$bin" ] && [ -x "$bin/npm" ] || { echo "codegraph: Node.js via fnm is not installed" >&2; return 1; }
  PATH="$bin:$PATH" npm install -g @colbymchenry/codegraph
}

paths() {
  local node
  node=$(readlink -f "$HOME/.local/share/fnm/aliases/default") || return 0
  printf '%s\n' "$node/lib/node_modules/@colbymchenry/codegraph" "$node/bin/codegraph"
}
