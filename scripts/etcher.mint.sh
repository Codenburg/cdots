# shellcheck shell=bash
# Sourced by cdots: installed() exits 0 iff present (no network, sudo or
# writes); install() installs non-interactively and never edits shell rc files;
# packages() prints the packages it installs.
#
# balenaEtcher: the .deb asset of the latest github.com/balena-io/etcher release.

installed() {
  [ "$(dpkg-query -W -f='${db:Status-Status}' balena-etcher 2>/dev/null)" = installed ]
}

install() {
  local url
  url=$(curl -fsSL https://api.github.com/repos/balena-io/etcher/releases/latest |
    sed -n 's/.*"browser_download_url": *"\(https:[^"]*_amd64\.deb\)".*/\1/p')
  [ -n "$url" ] || { echo "etcher: no amd64 .deb in the latest release" >&2; return 1; }
  etcher_tmp=$(mktemp -d)
  trap 'rm -rf "$etcher_tmp"' EXIT
  curl -fsSLo "$etcher_tmp/${url##*/}" "$url"
  sudo env DEBIAN_FRONTEND=noninteractive apt-get install -y "$etcher_tmp/${url##*/}"
}

packages() {
  printf '%s\n' balena-etcher
}
