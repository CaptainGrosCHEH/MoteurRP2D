package gameplay

import (
	"fmt"
	"strings"
	"testing"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/events"
)

func TestNotaryPages(t *testing.T) {
	back := events.Option{Texte: "Retour"}
	for _, n := range []int{0, 1, 8, 9, 15, 23} {
		var list []events.Option
		for i := range n {
			list = append(list, events.Option{Texte: fmt.Sprintf("bien %d", i)})
		}
		var seen []string
		page := pages(list, "Quel bien ?", "Gaspard", back)
		for depth := 0; ; depth++ {
			if len(page) > 9 || page[len(page)-1].Texte != "Retour" {
				t.Fatalf("n=%d, page %d : %d options", n, depth, len(page))
			}
			if len(page) < 2 || !strings.HasPrefix(page[len(page)-2].Texte, "Suivants") {
				for _, o := range page[:len(page)-1] {
					seen = append(seen, o.Texte)
				}
				break
			}
			for _, o := range page[:len(page)-2] {
				seen = append(seen, o.Texte)
			}
			c := page[len(page)-2].Commandes[0]
			if c.Choix != "Quel bien ?" || c.Nom != "Gaspard" {
				t.Fatalf("%+v", c)
			}
			page = c.Options
		}
		if len(seen) != n {
			t.Fatalf("n=%d : %d entrées vues", n, len(seen))
		}
		for i, s := range seen {
			if s != fmt.Sprintf("bien %d", i) {
				t.Fatalf("n=%d : ordre %v", n, seen)
			}
		}
	}
}
