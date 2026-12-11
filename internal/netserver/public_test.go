package netserver_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

// publicWait interroge l'API publique jusqu'à ce que cond soit vraie.
func (h *harness) publicWait(path string, cond func(v any) bool) any {
	h.t.Helper()
	var last any
	for range 60 {
		resp, err := http.Get(h.srv.URL + path)
		if err != nil {
			h.t.Fatal(err)
		}
		var v any
		json.NewDecoder(resp.Body).Decode(&v)
		resp.Body.Close()
		if resp.StatusCode == 200 && cond(v) {
			return v
		}
		last = v
		time.Sleep(100 * time.Millisecond)
	}
	h.t.Fatalf("%s : condition jamais remplie, dernière réponse %v", path, last)
	return nil
}

func TestPublicAPIOnGamePort(t *testing.T) {
	h := newHarness(t)
	c, _ := h.play("Tristan", "iseut1234", "Tristan")
	h.publicWait("/api/v1/statut", func(v any) bool { return v.(map[string]any)["joueurs_en_ligne"] == 1.0 })
	h.publicWait("/api/v1/joueurs", func(v any) bool {
		l := v.([]any)
		return len(l) == 1 && l[0].(map[string]any)["nom"] == "Tristan"
	})
	c.conn.CloseNow()
	h.publicWait("/api/v1/statut", func(v any) bool {
		m := v.(map[string]any)
		return m["joueurs_en_ligne"] == 0.0 && m["personnages"] == 1.0
	})
	// Index, redirection, chemin inconnu.
	h.publicWait("/api/v1/", func(v any) bool { return v.(map[string]any)["version"] == "v1" })
	resp, err := http.Get(h.srv.URL + "/api/v1")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("redirection : %v %v", resp, err)
	}
	resp.Body.Close()
	if resp, _ := http.Get(h.srv.URL + "/api/v1/secret"); resp.StatusCode != 404 {
		t.Fatalf("%d", resp.StatusCode)
	}
}
