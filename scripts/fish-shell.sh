# shellcheck shell=bash
# Sourced by cdots: installed() exits 0 iff present (no network, sudo or
# writes); install() installs non-interactively and never edits shell rc files.
#
# Fish as the login shell, on every distro (fish itself comes from packages).
# "Installed" means the passwd database already names a fish binary.
# The change runs through sudo, so it never prompts through chsh's PAM password
# check. chsh ships with util-linux on CachyOS and passwd on Mint, but Fedora
# splits it into util-linux-user, which may be absent; usermod (shadow-utils on
# Fedora, passwd on Mint, shadow on CachyOS) is the fallback present everywhere.

login_user() {
  printf '%s\n' "${USER:-$(id -un)}"
}

installed() {
  local shell
  shell=$(getent passwd "$(login_user)" | cut -d: -f7)
  [ "${shell##*/}" = fish ]
}

install() {
  local user fish
  user=$(login_user)
  fish=$(command -v fish) || {
    echo "fish-shell: fish is not installed (it comes from the packages list)" >&2
    return 1
  }
  grep -qxF "$fish" /etc/shells || echo "$fish" | sudo tee -a /etc/shells >/dev/null
  if command -v chsh >/dev/null; then
    sudo chsh -s "$fish" "$user"
  else
    sudo usermod -s "$fish" "$user"
  fi
}
