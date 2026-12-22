# shellcheck shell=bash
# Sourced by cdots: installed() exits 0 iff present (no network, sudo or
# writes); install() installs non-interactively and never edits shell rc files;
# paths() prints what install() creates.
#
# Gentle AI standalone CLI: the official installer's stable release binary into
# ~/.local/bin. It never opens the TUI. It appends a PATH line to the shell's
# startup file only when the install dir is not on PATH, so ~/.local/bin is put
# on PATH first; home/.config/fish/config.fish adds it for real shells.

installed() {
  command -v gentle-ai >/dev/null || [ -x "$HOME/.local/bin/gentle-ai" ]
}

install() {
  export PATH="$HOME/.local/bin:$PATH"
  curl -fsSL https://raw.githubusercontent.com/Gentleman-Programming/gentle-ai/main/scripts/install.sh |
    bash -s -- --method binary --channel stable --dir "$HOME/.local/bin"
}

paths() {
  echo "$HOME/.local/bin/gentle-ai"
}
