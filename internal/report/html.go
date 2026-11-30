package report

import (
	"html/template"
	"io"
)

var htmlTmpl = template.Must(template.New("report").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>envocabulary report · {{.Generated.Format "2006-01-02 15:04"}}</title>
<style>
  :root {
    --bg: #f6f6f4; --card: #ffffff; --text: #1d1d1f; --muted: #6e6e73; --line: #e3e3e0;
    --mono: ui-monospace, 'SF Mono', Menlo, monospace;
    --safe: #2f8f4e; --review: #b07a12; --warn: #c4532c; --info: #3a6fb0; --error: #c0392b;
  }
  @media (prefers-color-scheme: dark) {
    :root {
      --bg: #161618; --card: #1f1f22; --text: #ececee; --muted: #9a9aa0; --line: #2e2e33;
      --safe: #5cc47e; --review: #e0b04a; --warn: #f0825a; --info: #6fa3e6; --error: #f06b5f;
    }
  }
  * { box-sizing: border-box; margin: 0; padding: 0; }
  body {
    background: var(--bg); color: var(--text);
    font: 15px/1.55 -apple-system, BlinkMacSystemFont, 'Helvetica Neue', sans-serif;
    padding: 2rem 1.25rem 3rem;
  }
  main { max-width: 960px; margin: 0 auto; }
  header { margin-bottom: 1.25rem; }
  h1 { font-size: 1.5rem; font-weight: 650; }
  .meta { color: var(--muted); font-size: 0.85rem; }
  .clean { margin-top: 1rem; color: var(--safe); font-weight: 500; }
  .warning { margin-top: 0.5rem; color: var(--error); font-size: 0.9rem; }
  section {
    background: var(--card); border: 1px solid var(--line); border-radius: 10px;
    padding: 0.7rem 1rem; margin-top: 0.6rem;
  }
  section.found { border-left: 4px solid var(--warn); }
  section.info { border-left: 4px solid var(--info); }
  section.info td.action { color: var(--info); }
  h2 { font-size: 0.98rem; font-weight: 650; display: flex; align-items: baseline; gap: 0.55rem; flex-wrap: wrap; }
  .empty { color: var(--safe); font-size: 0.85rem; font-weight: 500; }
  table { width: 100%; border-collapse: collapse; margin-top: 0.5rem; table-layout: fixed; }
  col.c-action { width: 9rem; } col.c-where { width: 9.5rem; } col.c-line { width: 42%; }
  td { padding: 0.35rem 0.75rem 0.35rem 0; border-top: 1px solid var(--line); vertical-align: top; font-size: 0.85rem; }
  th { text-align: left; font-size: 0.72rem; font-weight: 600; text-transform: uppercase; letter-spacing: 0.06em; color: var(--muted); padding: 0.2rem 0.75rem 0.2rem 0; }
  td.action { font-weight: 600; color: var(--warn); }
  td.where { font-family: var(--mono); font-size: 0.78rem; color: var(--muted); overflow-wrap: anywhere; }
  td.line { font-family: var(--mono); font-size: 0.8rem; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  td.note { color: var(--muted); font-size: 0.82rem; overflow-wrap: anywhere; }
</style>
</head>
<body>
<main>
<header>
  <h1>envocabulary report</h1>
  <div class="meta">{{.Generated.Format "2 Jan 2006, 15:04"}}{{if not .Live}} · PATH and slow startup not checked (--static){{end}}</div>
{{- range .Unreadable}}
  <div class="warning">{{.Path}} could not be read ({{.Reason}}); results are incomplete</div>
{{- end}}
</header>
{{- range .Sections}}
{{- if not .Empty}}
<section class="{{if .Info}}info{{else}}found{{end}}">
  <h2>{{.Title}}</h2>
  <table>
    <colgroup><col class="c-action"><col class="c-where"><col class="c-line"><col class="c-note"></colgroup>
    <tr><th>Action</th><th>Where</th><th>Line/Item</th><th>Note</th></tr>
{{- range .Findings}}
    <tr><td class="action">{{.Action}}</td><td class="where">{{.Where}}</td><td class="line" title="{{.Line}}">{{.Line}}</td><td class="note">{{.Note}}</td></tr>
{{- end}}
  </table>
</section>
{{- end}}
{{- end}}
{{- if not .Total}}
<p class="clean">{{.CleanMessage}}</p>
{{- end}}
</main>
</body>
</html>
`))

func WriteHTML(w io.Writer, r Report) error {
	return htmlTmpl.Execute(w, newView(r))
}
