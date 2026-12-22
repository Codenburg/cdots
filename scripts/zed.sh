# shellcheck shell=bash
# Sourced by cdots: installed() exits 0 iff present (no network, sudo or
# writes); install() installs non-interactively and never edits shell rc files;
# paths() prints what install() creates.
#
# Zed from the official installer: unpacks into ~/.local and links
# ~/.local/bin/zed. It only prints PATH hints, it never edits rc files.

installed() {
  [ -x "$HOME/.local/bin/zed" ] || command -v zed >/dev/null
}

install() {
  curl -f https://zed.dev/install.sh | sh
}

paths() {
  printf '%s\n' "$HOME/.local/zed.app" "$HOME/.local/bin/zed" \
    "$HOME/.local/share/applications/dev.zed.Zed.desktop"
}
