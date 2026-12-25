export BASH_SILENCE_DEPRECATION_WARNING=1
eval "$(~/bin/brew shellenv)"
export PYENV_ROOT="$HOME/.pyenv"
export PATH="$PYENV_ROOT/bin:$PATH"
eval "$(~/bin/pyenv init -)"
export LANG=C
export LC_ALL=C
export LANG=C
[ -r ~/.bashrc ] && . ~/.bashrc
