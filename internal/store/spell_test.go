package store

import "testing"

func TestSpell(t *testing.T) {
	for in, want := range map[string]string{
		"ASTRAYA": "Astraya", "NOFX": "NOFX", "DINOSAUR JR.": "Dinosaur Jr.", "THE LET’S GO’S": "The Let’s Go’s",
		"V.A.": "V.A.", "FORT BS": "Fort BS", "KLEZ.E": "Klez.E", "CHINA DRUM / THE SWIPES": "China Drum / The Swipes",
		"VÄRLDEN BRINNER": "Världen Brinner", "Junius": "Junius", "KMPFSPRT": "KMPFSPRT", "LEATHERFACE II": "Leatherface II",
		"A-100S": "A-100S", "24/7": "24/7", "": "",
	} {
		if got := spell(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
