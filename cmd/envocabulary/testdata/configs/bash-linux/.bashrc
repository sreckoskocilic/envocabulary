case $- in
    *i*) ;;
      *) return;;
esac
HISTCONTROL=ignoreboth
shopt -s histappend
HISTSIZE=1000
HISTFILESIZE=2000
HISTSIZE=5000
if [ -x /usr/bin/dircolors ]; then
    alias ls='ls --color=auto'
fi
alias ll='ls -alF'
alias la='ls -A'
alias ll='ls -lah'
if [ -f ~/.bash_aliases ]; then
    . ~/.bash_aliases
fi
export EDITOR=nano VISUAL=vim
export EDITOR=vim
export NVM_DIR="$HOME/.nvm"
[ -s "$NVM_DIR/nvm.sh" ] && \. "$NVM_DIR/nvm.sh"
. "$HOME/.cargo/env"
export PATH="$HOME/bin:/opt/gone/bin:$PATH"
