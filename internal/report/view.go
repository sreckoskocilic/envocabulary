package report

type viewSection struct {
	Title    string
	Findings []Finding
	Info     bool
}

func (s viewSection) Empty() bool { return len(s.Findings) == 0 }

type view struct {
	Report
	Sections []viewSection
}

func newView(r Report) view {
	return view{Report: r, Sections: []viewSection{
		{"Lines with no effect", r.NoEffect, false},
		{"PATH", r.Paths, false},
		{"Slow at startup", r.Slow, false},
		{"Defined more than once", r.Multiple, false},
		{"Missing files and commands", r.Missing, false},
		{"Not checked", r.Unchecked, true},
	}}
}

func (v view) CleanMessage() string { return cleanMessage(v.Report) }
