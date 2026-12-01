package history

import "sort"

// Facts sums up the listener for the settings page.
type Facts struct {
	Artists int   `json:"artists"`
	Plays   int   `json:"plays"`
	Albums  int   `json:"albums"`
	Top     []Top `json:"top"`
}

type Top struct {
	Name string `json:"name"`
	N    int    `json:"n"` // plays, or albums if no plays are known
}

func (t *Taste) Facts(n int) Facts {
	f := Facts{Artists: len(t.by), Top: []Top{}}
	for _, k := range t.by {
		f.Plays += max(k.Plays, k.PlayerN)
		f.Albums += len(k.Albums)
	}
	for _, k := range t.by {
		v := max(k.Plays, k.PlayerN)
		if f.Plays == 0 {
			v = len(k.Albums)
		}
		if v > 0 {
			f.Top = append(f.Top, Top{k.Name, v})
		}
	}
	sort.Slice(f.Top, func(i, j int) bool {
		if f.Top[i].N != f.Top[j].N {
			return f.Top[i].N > f.Top[j].N
		}
		return f.Top[i].Name < f.Top[j].Name
	})
	f.Top = f.Top[:min(n, len(f.Top))]
	return f
}
