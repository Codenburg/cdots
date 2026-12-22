# shellcheck shell=bash
# Sourced by cdots: installed() exits 0 iff present (no network, sudo or
# writes); install() installs non-interactively and never edits shell rc files;
# paths() prints what install() creates.
#
# Gentle Shell from the official Linux installer bundle, self-contained in
# ~/.gentle-shell (own Node and Pi). Its setup opens a browser wizard once.
# With ~/.local/bin on PATH it links ~/.local/bin/gentle-shell instead of
# adding a PATH line to a shell startup file. Runs last (see config/*.toml).

installed() {
  [ -x "$HOME/.gentle-shell/bin/gentle-shell" ] || command -v gentle-shell >/dev/null
}

install() (
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  mkdir -p "$HOME/.local/bin"
  export PATH="$HOME/.local/bin:$PATH"
  curl -fsSL -o "$tmp/installer.tar.gz" \
    https://github.com/Gentleman-Programming/gentle-shell/releases/latest/download/gentle-shell-installer-linux.tar.gz &&
    tar -xzf "$tmp/installer.tar.gz" -C "$tmp" &&
    sh "$tmp/gentle-shell-installer/install-gentle-shell.sh"
)

paths() {
  # The rest of ~/.gentle-shell is the user's: agent, config, sessions.
  printf '%s\n' "$HOME/.local/bin/gentle-shell" \
    "$HOME"/.gentle-shell/{bin,current,versions,versions.history,runtime,npm,pnpm,tmp,path-entry.json}
}
