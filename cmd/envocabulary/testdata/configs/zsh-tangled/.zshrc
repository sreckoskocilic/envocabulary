export FNM_DIR=/tmp
eval "$(~/bin/fnm env)"
export A=1
A=2
QUIET=1 printenv QUIET
QUIET=2
export D=/gone
if [ -d /usr ]; then
  D="$HOME"
fi
source $D/env.sh
source ~/maybe.sh 2>/dev/null || true
f() {
  source ~/gone.sh
}
if [[ -f ~/local.zsh ]]; then
  source ~/local.zsh
fi
export T=1
C=$T
export T=1 U=2
