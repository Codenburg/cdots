
# fnm
set FNM_PATH "$HOME/.local/share/fnm"
if [ -d "$FNM_PATH" ]
  set PATH "$FNM_PATH" $PATH
  set -gx FNM_DIR "$FNM_PATH"
  fnm env --shell fish | source
end
