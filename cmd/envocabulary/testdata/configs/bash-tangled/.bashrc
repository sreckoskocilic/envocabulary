[ -z "$PS1" ] && return
export D=/gone
if [ -d /usr ]; then
  D="$HOME"
fi
source $D/env.sh
source ~/maybe.sh 2>/dev/null || true
export T=1
C=$T
export T=1 U=2
