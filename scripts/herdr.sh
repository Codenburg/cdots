# shellcheck shell=bash
# Sourced by cdots: installed() exits 0 iff present (no network, sudo or
# writes); install() installs non-interactively and never edits shell rc files.
#
# herdr: herdr-core (hc) and the Herdr app, both into ~/.local/bin.

installed() {
  { [ -x "$HOME/.local/bin/herdr-core" ] || command -v herdr-core >/dev/null; } &&
    { [ -x "$HOME/.local/bin/herdr-app" ] || command -v herdr-app >/dev/null; }
}

install() {
  curl -fsSL https://releases.herdr.dev/core/install.sh | sh
  curl -fsSL https://releases.herdr.dev/app/install.sh | sh
}
