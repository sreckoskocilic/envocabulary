export PATH="$HOME/bin:$PATH"
if [ -d /usr ]; then
export PATH="/gone:$PATH"
export PATH="$HOME/.oh-my-zsh:$PATH"
fi
export PATH="$PATH:$HOME/.oh-my-zsh"
export PATH="$PATH:$HOME/bin:/also-gone"
