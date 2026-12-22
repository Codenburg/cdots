# shellcheck shell=bash
# Sourced by cdots: installed() exits 0 iff present (no network, sudo or
# writes); install() installs non-interactively and never edits shell rc files;
# paths() prints what install() creates.
#
# fnm (Fast Node Manager) from the official installer, always in
# ~/.local/share/fnm (XDG_DATA_HOME is ignored): home/.config/fish/conf.d/fnm.fish
# and scripts/codegraph.sh use that path. --skip-shell: PATH and `fnm env` live
# in fnm.fish.

installed() {
  [ -x "$HOME/.local/share/fnm/fnm" ]
}

install() {
  curl -fsSL https://fnm.vercel.app/install |
    bash -s -- --skip-shell --install-dir "$HOME/.local/share/fnm"
}

paths() {
  echo "$HOME/.local/share/fnm/fnm"
}
