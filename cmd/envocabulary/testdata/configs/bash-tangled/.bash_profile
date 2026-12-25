export FNM_DIR=/tmp
eval "$(~/bin/fnm env)"
export A=1
A=2
QUIET=1 printenv QUIET
QUIET=2
. ~/.bashrc
