export ZSH="$HOME/.demo-omz"
source $ZSH/init.sh
export ZSH="$HOME/.demo-omz"

export PAGER=less
export LESS=-R
export PAGER=most

export EDITOR=vim

export ARCH=$(uname -m)
export OS_NAME="$(uname -s)"

export PATH="$PATH:/usr/bin"
export PATH="$PATH:$HOME/old-tools/bin"

source ~/.zprofile
old_aliases() {
  source ~/.old-aliases.zsh
}
export JAVA_HOME=/opt/old-jdk
export LDFLAGS="-L/opt/old-lib/lib"
alias proj='cd ~/code/project'

alias ll='ls -la'

greet() {
  echo hi
}

greet() {
  echo hello
}
alias kc=kubectl-not-installed
