# shellcheck shell=bash
# Sourced by cdots: installed() exits 0 iff present (no network, sudo or
# writes); install() installs non-interactively and never edits shell rc files;
# paths() prints what install() creates, packages() the packages it installs.
#
# Brave from the official Brave apt repo (https://brave.com/linux/).

installed() {
  command -v brave-browser >/dev/null
}

install() {
  sudo curl -fsSLo /usr/share/keyrings/brave-browser-archive-keyring.gpg \
    https://brave-browser-apt-release.s3.brave.com/brave-browser-archive-keyring.gpg
  sudo curl -fsSLo /etc/apt/sources.list.d/brave-browser-release.sources \
    https://brave-browser-apt-release.s3.brave.com/brave-browser.sources
  sudo apt-get update
  sudo env DEBIAN_FRONTEND=noninteractive apt-get install -y brave-browser
}

paths() {
  echo /usr/share/keyrings/brave-browser-archive-keyring.gpg
  echo /etc/apt/sources.list.d/brave-browser-release.sources
}

packages() {
  printf '%s\n' brave-browser
}
