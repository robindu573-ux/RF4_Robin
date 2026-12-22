package boost

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rf4server/internal/store"
)

const ratesFile = "../../../custom_rates.json"

func load(t *testing.T) (string, *Rates) {
	t.Helper()
	raw, err := os.ReadFile(ratesFile)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw), r
}

func TestParseRejectsMistakes(t *testing.T) {
	good, _ := load(t)
	if _, err := Parse([]byte("\xef\xbb\xbf" + good)); err != nil {
		t.Errorf("BOM du Bloc-notes refusé : %v", err)
	}
	for name, c := range map[string]struct{ old, new, want string }{
		"faute de frappe":     {`"prix_marche_x"`, `"prix_marché"`, "inconnu"},
		"virgule décimale":    {`"delai_x": 0.5`, `"delai_x": 0,5`, "ligne 5"},
		"texte":               {`"prix_marche_x": 4`, `"prix_marche_x": "4"`, "type inattendu"},
		"oubli":               {`"prix_marche_x": 4,`, ``, "economie.prix_marche_x est absent"},
		"hors limites":        {`"prix_marche_x": 4`, `"prix_marche_x": 4000`, "attendu entre"},
		"total des tailles":   {`"trophees_pct": 6.67`, `"trophees_pct": 20`, "il faut 100"},
		"rayons décroissants": {`[6, 10, 14]`, `[14, 10, 6]`, "croissantes"},
	} {
		if !strings.Contains(good, c.old) {
			t.Fatalf("%s : le fichier ne contient plus %s", name, c.old)
		}
		_, err := Parse([]byte(strings.Replace(good, c.old, c.new, 1)))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s : erreur %v, attendu « %s »", name, err, c.want)
		}
	}
}

func TestApplyThenResetLeavesOtherSettings(t *testing.T) {
	_, r := load(t)
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Migrate(); err != nil {
		t.Fatal(err)
	}
	if err := db.TunableSet(ctx, "happy_hour_daily_minutes", "42", "console"); err != nil {
		t.Fatal(err)
	}
	before, err := db.TunableList(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(ctx, db, r); err != nil {
		t.Fatal(err)
	}
	cur, err := Current(ctx, db, r)
	if err != nil {
		t.Fatal(err)
	}
	for _, tn := range r.Tunables() {
		if cur[tn.Key] != tn.Value {
			t.Errorf("%s = %v, attendu %v", tn.Key, cur[tn.Key], tn.Value)
		}
	}
	if err := Reset(ctx, db, r); err != nil {
		t.Fatal(err)
	}
	after, err := db.TunableList(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("réglages après retour à l'origine : %d, avant : %d", len(after), len(before))
	}
	for k, v := range before {
		if after[k] != v {
			t.Errorf("%s = %q, avant %q", k, after[k], v)
		}
	}
}

func TestApplyIfChanged(t *testing.T) {
	text, r := load(t)
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Migrate(); err != nil {
		t.Fatal(err)
	}
	apply := func(r *Rates, want bool) {
		t.Helper()
		if done, err := ApplyIfChanged(ctx, db, r); done != want || err != nil {
			t.Fatalf("appliqué : %v %v, attendu %v", done, err, want)
		}
	}
	stamina := func() string {
		rows, err := db.TunableList(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return rows["fish_stamina_scale"]
	}
	apply(r, true)
	if stamina() != "0.166666666667" {
		t.Fatalf("endurance %q", stamina())
	}
	apply(r, false)
	if err := Reset(ctx, db, r); err != nil {
		t.Fatal(err)
	}
	apply(r, false) // « taux origine » doit survivre à un redémarrage
	if stamina() != "" {
		t.Fatalf("endurance %q après retour à l'origine", stamina())
	}
	r, err = Parse([]byte(strings.Replace(text, `"fatigue_poissons_x": 6`, `"fatigue_poissons_x": 2`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	apply(r, true)
	if stamina() != "0.5" {
		t.Fatalf("endurance %q", stamina())
	}
}
