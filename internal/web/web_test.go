package web

import "testing"

func TestVisions(t *testing.T) {
	r, ok := parseVisions(`<h1 class="x"> <a class="text-accent" href="https://www.visions.de/artist/a/">A &#038; B (DE)</a><br>The Title </h1>
<strong>VÖ:</strong> 06.11.2026 | <strong>Label:</strong> Rookie<br> <a href="x" rel="author">Who</a> <span class="v-rating-rating">8</span>
<div class="vis-teaser"> <p><strong>Teaser.</strong></p> </div> <div class="vis-copy-text"> <p>Open <a href="y">text</a></p><div class='code-block code-block-1'>ad</div></div>
<div class="visions-plus plenigo-teaser">subscribe</div>`)
	if !ok || r.Artist != "A & B" || r.Album != "The Title" || r.Label != "Rookie" || r.Reviewer != "Who" || !r.Cut {
		t.Errorf("%+v", r)
	}
	if want := "Visions rating 8/12. Release 06.11.2026. Teaser. Open text"; r.Text != want {
		t.Errorf("text %q, want %q", r.Text, want)
	}
	if _, ok := parseVisions(`<h1><a href="https://www.visions.de/artist/a/">A</a><br>B</h1>`); ok {
		t.Error("announcement taken for a review")
	}
}

func TestOx(t *testing.T) {
	r, ok := parseOx(`<h1 class="hl hl--medium">1. MAI 87</h1> <h2 class="hl hl--medium">Vorspeise</h2> <div class="more-links"><div class="spacer"><span>7"</span></div><a href="x"><i aria-hidden="true" class="fa fa-ticket"></i><span>Sterbt Alle</span></a></div> <p>Seit 2023.</p> <div>ad</div>
<span>&copy; by Ox-Fanzine / Ausgabe #187 August/September 2026 und Triebi Instabil</span>`)
	if !ok || r.Artist != "1. MAI 87" || r.Album != "Vorspeise" || r.Label != "Sterbt Alle" || r.Text != "Seit 2023." || r.Source != "Ox 187" || r.Reviewer != "Triebi Instabil" {
		t.Errorf("%+v", r)
	}
}
