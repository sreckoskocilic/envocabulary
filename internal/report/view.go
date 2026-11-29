package report

type viewSection struct {
	Title    string
	Findings []Finding
}

func (s viewSection) Empty() bool { return len(s.Findings) == 0 }

type view struct {
	Report
	Sections []viewSection
}

func newView(r Report) view {
	return view{Report: r, Sections: []viewSection{
		{"Lines with no effect", r.NoEffect},
		{"PATH", r.Paths},
		{"Slow at startup", r.Slow},
		{"Defined more than once", r.Multiple},
		{"Missing files", r.Missing},
	}}
}
