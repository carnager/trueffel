package store

import (
	"fmt"
	"strings"

	"trueffel/internal/history"
	"trueffel/internal/links"
)

// localInfo is kept of reviews no tool may read: tags and stars of 5.
type localInfo struct {
	tags  []string
	stars float64
}

// match rates a release without a tool: by its stars, and by how well the
// listener knows the artist and the bands among the tags.
func (x localInfo) match(i *Item, t *history.Taste) {
	fit := x.stars / 5 * 0.5
	var known []string
	if k := t.Get(i.Artist); k != nil {
		fit += 0.2 + 0.2*strength(k)
	}
	best := 0.0
	for _, tag := range x.tags {
		k := t.Get(tag)
		if k == nil || len(links.Norm(tag)) < 3 || strings.EqualFold(tag, i.Artist) || strings.EqualFold(tag, i.Album) {
			continue
		}
		known = append(known, k.Name)
		best = max(best, strength(k))
		fit += 0.02
	}
	fit += 0.25 * best
	i.Fit = min(fit, 0.97)
	if x.stars > 0 {
		i.Match = fmt.Sprintf("%.1f of 5", x.stars)
	}
	if i.Blurb == "" {
		var genre []string
		for _, tag := range x.tags {
			if strings.HasSuffix(tag, "Metal") || strings.HasSuffix(tag, "Rock") || strings.HasSuffix(tag, "Doom") || strings.HasSuffix(tag, "Sludge") {
				genre = append(genre, tag)
			}
		}
		i.Blurb = strings.Join(genre, ", ")
		if known != nil {
			if i.Blurb != "" {
				i.Blurb += ". "
			}
			i.Blurb += "Tagged with " + strings.Join(known, ", ")
		}
		if i.Blurb != "" {
			i.Blurb += "."
		}
	}
}

// strength is 0 to 1.
func strength(k *history.Known) float64 {
	return min(1, float64(max(k.Plays, k.PlayerN))/300+float64(len(k.Albums))/6)
}
