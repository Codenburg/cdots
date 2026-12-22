# shellcheck shell=bash
# Sourced by cdots: installed() exits 0 iff present (no network, sudo or
# writes); install() installs non-interactively and never edits shell rc files;
# paths() prints what install() creates.
#
# JetBrains Mono Nerd Font from the latest nerd-fonts release, per user.

installed() {
  fc-list : family | grep 'JetBrainsMono Nerd Font' >/dev/null
}

install() {
  local dest="$HOME/.local/share/fonts/JetBrainsMonoNerdFont"
  nerd_font_tmp=$(mktemp -d)
  trap 'rm -rf "$nerd_font_tmp"' EXIT
  curl -fsSLo "$nerd_font_tmp/JetBrainsMono.tar.xz" \
    https://github.com/ryanoasis/nerd-fonts/releases/latest/download/JetBrainsMono.tar.xz
  mkdir -p "$dest"
  tar -xJf "$nerd_font_tmp/JetBrainsMono.tar.xz" -C "$dest"
  fc-cache -f
}

paths() {
  echo "$HOME/.local/share/fonts/JetBrainsMonoNerdFont"
}
