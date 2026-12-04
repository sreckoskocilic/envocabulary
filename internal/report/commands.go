package report

import (
	"strings"

	"github.com/sreckoskocilic/envocabulary/internal/inventory"
)

var commandPrefixes = map[string]bool{
	"sudo": true, "command": true, "builtin": true, "noglob": true, "nocorrect": true,
	"exec": true, "time": true, "nohup": true, "env": true,
}

func aliasCommand(value string) string {
	for _, w := range strings.Fields(value) {
		w = strings.Trim(w, `"'`)
		switch {
		case w == "" || commandPrefixes[w] || strings.HasPrefix(w, "-") || strings.Contains(w, "=") && !strings.HasPrefix(w, "="):
			continue
		case strings.ContainsAny(w, "/$`()\\;&|<>{}"):
			return ""
		}
		return w
	}
	return ""
}

func AliasCommands(files []inventory.File, role inventory.Role) []string {
	seen := map[string]bool{}
	var out []string
	for _, f := range files {
		if f.Role != role {
			continue
		}
		for _, it := range f.Items {
			if it.Kind != inventory.KindAlias {
				continue
			}
			if c := aliasCommand(it.Value); c != "" && !seen[c] {
				seen[c] = true
				out = append(out, c)
			}
		}
	}
	return out
}

func missingCommands(files []inventory.File, live *Live, lines map[string][]string, home string) []Finding {
	var out []Finding
	for _, f := range files {
		if f.Role != live.Role {
			continue
		}
		for _, it := range f.Items {
			if it.Kind != inventory.KindAlias {
				continue
			}
			c := aliasCommand(it.Value)
			if kind, ok := live.Commands[c]; ok && (kind == "none" || kind == "") {
				out = append(out, Finding{
					Action: "fix or delete",
					Where:  shortPath(f.Path, it.Line, home),
					Line:   rawLine(lines, f.Path, it.Line),
					Note:   c + ": command not found",
				})
			}
		}
	}
	return out
}
