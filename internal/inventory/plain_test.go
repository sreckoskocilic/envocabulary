package inventory

import "testing"

func TestIsPlainDefinition(t *testing.T) {
	tests := []struct {
		line string
		want bool
	}{
		{`export ZSH="$HOME/.oh-my-zsh"`, true},
		{"export EDITOR=vim # editor", true},
		{"alias ll='ls -la; echo'", true},
		{`export P="${HOME}/bin"`, true},
		{"plugins=(git docker)", true},
		{"export A=1; echo hi", false},
		{"export A=1 && echo hi", false},
		{"export A=$(date)", false},
		{`export A="$(date)"`, false},
		{"export A=`date`", false},
		{`export A="${B:=x}"`, false},
		{`export A="${B`, false},
		{`export A="open`, false},
		{`export A=a\`, false},
		{"export A=1 > /dev/null", false},
		{"  export A=1", false},
		{"source ~/x", false},
		{"foo() { :; }", false},
		{"echo hi", false},
		{"X=1 touch y", false},
		{"A=1 B=2", true},
		{"export A", false},
		{"export A=${B:?no}", false},
		{"HOME=/x", false},
		{`A=a\ b`, true},
		{"alias -g G='| grep'", true},
		{"", false},
	}
	for _, tc := range tests {
		if got := IsPlainDefinition(tc.line); got != tc.want {
			t.Errorf("IsPlainDefinition(%q) = %v, want %v", tc.line, got, tc.want)
		}
	}
}

func TestMentions(t *testing.T) {
	tests := []struct {
		line, name string
		want       bool
	}{
		{"source $ZSH/oh-my-zsh.sh", "ZSH", true},
		{`echo "${ZSH}"`, "ZSH", true},
		{"export ZSH_THEME=x", "ZSH", false},
		{"export MYZSH=x ZSH", "ZSH", true},
		{"gg status", "g", false},
		{"g status", "g", true},
	}
	for _, tc := range tests {
		if got := Mentions(tc.line, tc.name); got != tc.want {
			t.Errorf("Mentions(%q, %q) = %v, want %v", tc.line, tc.name, got, tc.want)
		}
	}
}
