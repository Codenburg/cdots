# shellcheck shell=bash
# Sourced by cdots: installed() exits 0 iff present (no network, sudo or
# writes); install() installs non-interactively and never edits shell rc files.
#
# fnm (Fast Node Manager) from the official installer. --skip-shell: PATH and
# `fnm env` live in home/.config/fish/conf.d/fnm.fish.

installed() {
  [ -x "${XDG_DATA_HOME:-$HOME/.local/share}/fnm/fnm" ] || command -v fnm >/dev/null
}

install() {
  curl -fsSL https://fnm.vercel.app/install |
    bash -s -- --skip-shell --install-dir "${XDG_DATA_HOME:-$HOME/.local/share}/fnm"
}
