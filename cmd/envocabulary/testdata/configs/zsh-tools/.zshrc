export PYENV_ROOT="$HOME/.pyenv"
[[ -d $PYENV_ROOT/bin ]] && export PATH="$PYENV_ROOT/bin:$PATH"
eval "$(~/bin/pyenv init - zsh)"
eval "$(~/bin/fnm env --use-on-cd)"
export PATH="$HOME/bin:$PATH"
export PATH="$PATH:$HOME/Library/gone"
source ~/.zprofile
source ~/.fzf.zsh
[ -f ~/.fzf.zsh ] && source ~/.fzf.zsh
bindkey -e
autoload -Uz compinit
