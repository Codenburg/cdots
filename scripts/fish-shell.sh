# shellcheck shell=bash
# Sourced by cdots: installed() exits 0 iff present (no network, sudo or
# writes); install() installs non-interactively and never edits shell rc files.
#
# Fish as the login shell, on every distro (fish itself comes from packages).
# "Installed" means the passwd database already names a fish binary.
# The user is always `id -un` (never $USER) and fish is the distro package's
# binary (/usr/bin/fish, else /bin/fish), never a PATH lookup: /etc/shells
# must not list a user-writable binary such as one in ~/.local/bin.
# The change runs through sudo, so it never prompts through chsh's PAM password
# check. chsh ships with util-linux on CachyOS and passwd on Mint, but Fedora
# splits it into util-linux-user, which may be absent; usermod (shadow-utils on
# Fedora, passwd on Mint, shadow on CachyOS) is the fallback present everywhere.

login_user() {
  id -un
}

installed() {
  local shell
  shell=$(getent passwd "$(login_user)" | cut -d: -f7)
  [ "${shell##*/}" = fish ]
}

install() {
  local user fish
  user=$(login_user)
  if [ -x /usr/bin/fish ]; then
    fish=/usr/bin/fish
  elif [ -x /bin/fish ]; then
    fish=/bin/fish
  else
    echo "fish-shell: /usr/bin/fish not found (fish comes from the packages list)" >&2
    return 1
  fi
  grep -qxF "$fish" /etc/shells || echo "$fish" | sudo tee -a /etc/shells >/dev/null
  if command -v chsh >/dev/null; then
    sudo chsh -s "$fish" "$user"
  else
    sudo usermod -s "$fish" "$user"
  fi
}
