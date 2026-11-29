package report

import (
	"fmt"
	"io"
	"strings"
)

func WriteText(w io.Writer, r Report) error {
	v := newView(r)
	width := terminalWidth(w)
	fmt.Fprintf(w, "envocabulary report · %s%s\n", r.Generated.Format("2006-01-02 15:04"), staticNote(r))
	for _, u := range r.Unreadable {
		fmt.Fprintf(w, "WARNING: %s could not be read (%s); results are incomplete\n", u.Path, u.Reason)
	}
	headers := []string{"Action", "Where", "Line", "Note"}
	tables := make([][][]string, len(v.Sections))
	var all [][]string
	for i := range v.Sections {
		for _, f := range v.Sections[i].Findings {
			tables[i] = append(tables[i], []string{f.Action, f.Where, f.Line, f.Note})
		}
		all = append(all, tables[i]...)
	}
	widths := columnWidths(width, headers, all)
	for i := range v.Sections {
		if v.Sections[i].Empty() {
			continue
		}
		fmt.Fprintf(w, "\n%s\n", strings.ToUpper(v.Sections[i].Title))
		writeTableWidths(w, widths, headers, tables[i])
	}
	if r.Total() == 0 {
		fmt.Fprintln(w, "\nNothing to clean up.")
	}
	return nil
}

func staticNote(r Report) string {
	if r.Live {
		return ""
	}
	return " · PATH and slow startup not checked (--static)"
}
