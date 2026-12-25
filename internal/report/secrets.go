package report

import "regexp"

const (
	hidden     = "[hidden]"
	valueRegex = `("(?:[^"\\]|\\.)*"?|'[^']*'?|[^\s;&|]+)`
)

var (
	secretNameRe  = regexp.MustCompile(`(?i)\b([A-Z0-9_]*(?:TOKEN|SECRET|PASSWORD|PASSWD|PASSPHRASE|CREDENTIAL|API_?KEY|ACCESS_?KEY|PRIVATE_?KEY|AUTH_?KEY)[A-Z0-9_]*)=` + valueRegex)
	secretValueRe = regexp.MustCompile(`\b(?:gh[pousr]_|github_pat_|glpat-|sk-|xox[abprs]-|AKIA|AIza)[A-Za-z0-9_-]{8,}`)
	bearerRe      = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`)
	urlLoginRe    = regexp.MustCompile(`(://[^\s/:@]*:)[^\s/@]+@`)
)

func maskSecrets(found []Finding) {
	for i := range found {
		found[i].Line = mask(found[i].Line)
		found[i].Note = mask(found[i].Note)
	}
}

func mask(s string) string {
	s = secretNameRe.ReplaceAllString(s, "${1}="+hidden)
	s = secretValueRe.ReplaceAllString(s, hidden)
	s = bearerRe.ReplaceAllString(s, "${1} "+hidden)
	return urlLoginRe.ReplaceAllString(s, "${1}"+hidden+"@")
}
