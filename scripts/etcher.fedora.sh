# shellcheck shell=bash
# Sourced by cdots: installed() exits 0 iff present (no network, sudo or
# writes); install() installs non-interactively and never edits shell rc files;
# packages() prints the packages it installs.
#
# balenaEtcher: the .rpm asset of the latest github.com/balena-io/etcher release.

installed() {
  rpm -q balena-etcher >/dev/null 2>&1
}

install() {
  local url
  url=$(curl -fsSL https://api.github.com/repos/balena-io/etcher/releases/latest |
    sed -n 's/.*"browser_download_url": *"\(https:[^"]*\.x86_64\.rpm\)".*/\1/p')
  [ -n "$url" ] || { echo "etcher: no x86_64 .rpm in the latest release" >&2; return 1; }
  etcher_tmp=$(mktemp -d)
  trap 'rm -rf "$etcher_tmp"' EXIT
  curl -fsSLo "$etcher_tmp/${url##*/}" "$url"
  sudo dnf install -y "$etcher_tmp/${url##*/}"
}

packages() {
  printf '%s\n' balena-etcher
}
