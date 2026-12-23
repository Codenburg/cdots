# shellcheck shell=bash
# Sourced by cdots: installed() exits 0 iff present (no network, sudo or
# writes); install() installs non-interactively and never edits shell rc files;
# paths() prints what install() creates, packages() the packages it installs.
#
# Brave from the official Brave rpm repo (https://brave.com/linux/, dnf5).

installed() {
  command -v brave-browser >/dev/null
}

install() {
  sudo dnf install -y dnf-plugins-core
  sudo dnf config-manager addrepo --overwrite \
    --from-repofile=https://brave-browser-rpm-release.s3.brave.com/brave-browser.repo
  sudo dnf install -y brave-browser
}

paths() {
  echo /etc/yum.repos.d/brave-browser.repo
}

packages() {
  printf '%s\n' dnf-plugins-core brave-browser
}
