// Package boost relie custom_rates.json aux réglages lus par le serveur de jeu.
//
// Le fichier contient des valeurs parlantes ; Tunables les traduit en lignes de
// la table tunables, que le serveur relit toutes les 30 secondes.
package boost

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"

	"rf4server/internal/store"
)

// Multiplicateurs ajoutés par le « Mode Boosté / Fun ».
//
// Ils complètent les réglages d'origine de la table tunables pour ce qui était
// figé dans le code : prix du marché, primes du café, coût des réparations et
// usure par capture. Absents de la table, ils valent 1 : comportement d'origine.
const (
	MarketKey    = "boost_market_scale"
	CafeKey      = "boost_cafe_scale"
	RepairKey    = "boost_repair_cost_scale"
	CatchWearKey = "boost_catch_wear_scale"
	FightWearKey = "boost_fight_wear_scale" // 0 coupe aussi l'usure du frein
	NoEscapeKey  = "boost_fish_no_escape"   // 1 : les poissons ne se décrochent plus
	BelugaMinKey = "boost_beluga_min_kg"    // 0 : poids d'origine
	BelugaMaxKey = "boost_beluga_max_kg"    // 0 : poids d'origine
	BelugaJigKey = "boost_beluga_jig_pct"   // part des touches au jig
	SkillKey     = "boost_skill_scale"      // fabrication et récolte d'appâts

	appliedKey = "boost:taux_appliques" // empreinte des derniers taux appliqués
)

// Rates est le contenu de custom_rates.json. Les champs sont des pointeurs pour
// distinguer « absent » de « zéro » : un oubli est signalé, jamais deviné.
type Rates struct {
	Help string `json:"_aide"`

	Bites struct {
		Delay     *float64 `json:"delai_x"`
		DelayMaxS *float64 `json:"delai_max_s"`
		Retry     *float64 `json:"relance_apres_echec_x"`
		Pity      *float64 `json:"secours_apres_echecs"`
	} `json:"touches"`

	Bait struct {
		Influence *float64  `json:"influence_appat_x"`
		Enabled   *bool     `json:"amorcage_actif"`
		Gain      *float64  `json:"amorcage_gain"`
		Cap       *float64  `json:"amorcage_plafond_x"`
		RadiiM    []float64 `json:"amorcage_rayons_m"`
		Overdose  *float64  `json:"amorcage_surdosage_portions"`
	} `json:"appats_et_spots"`

	Size struct {
		Small  *float64 `json:"petits_pct"`
		Good   *float64 `json:"qualifies_pct"`
		Trophy *float64 `json:"trophees_pct"`
		Super  *float64 `json:"super_trophees_pct"`
		Weight *float64 `json:"poids_x"`
	} `json:"taille_des_poissons"`

	Fight struct {
		Fatigue  *float64 `json:"fatigue_poissons_x"`
		Announce *bool    `json:"annonce_poisson_ferre"`
		NoEscape *bool    `json:"decrochage_impossible"`
	} `json:"combat"`

	Beluga struct {
		Min *float64 `json:"poids_min_kg"`
		Max *float64 `json:"poids_max_kg"`
		Jig *float64 `json:"part_des_touches_au_jig_pct"`
	} `json:"beluga"`

	Economy struct {
		Market *float64 `json:"prix_marche_x"`
		Cafe   *float64 `json:"primes_cafe_x"`
		Repair *float64 `json:"cout_reparation_x"`
	} `json:"economie"`

	Progress struct {
		XP      *float64 `json:"xp_joueur_x"`
		Release *float64 `json:"xp_poisson_relache_ratio"`
		Skills  *float64 `json:"gain_competences_x"`
	} `json:"progression"`

	Wear struct {
		Fight *float64 `json:"combat_x"`
		Catch *float64 `json:"par_capture_x"`
	} `json:"usure"`
}

// Tunable est un réglage écrit en base. Default est la valeur d'origine du code
// quand la ligne est absente.
type Tunable struct {
	Key, Label     string
	Default, Value float64
}

// Load lit et valide un fichier de taux.
func Load(path string) (*Rates, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	r, err := Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%s : %w", path, err)
	}
	return r, nil
}

// Parse refuse les noms inconnus (fautes de frappe), les oublis et les valeurs
// hors limites.
func Parse(raw []byte) (*Rates, error) {
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")) // le Bloc-notes peut ajouter un BOM
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var r Rates
	if err := dec.Decode(&r); err != nil {
		return nil, explain(raw, err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, errors.New("texte en trop après la dernière accolade")
	}
	return &r, r.validate()
}

func explain(raw []byte, err error) error {
	var syntax *json.SyntaxError
	var kind *json.UnmarshalTypeError
	switch {
	case errors.As(err, &syntax):
		line := 1 + bytes.Count(raw[:min(int(syntax.Offset), len(raw))], []byte("\n"))
		return fmt.Errorf("erreur d'écriture vers la ligne %d (virgule ou accolade ? décimales avec un point) : %w", line, err)
	case errors.As(err, &kind):
		return fmt.Errorf("%s : valeur de type inattendu (%s)", kind.Field, kind.Value)
	case strings.Contains(err.Error(), "unknown field"):
		return fmt.Errorf("nom de réglage inconnu : %s", strings.TrimPrefix(err.Error(), "json: unknown field "))
	}
	return err
}

func (r *Rates) validate() error {
	var errs []error
	check := func(name string, v *float64, lo, hi float64) {
		switch {
		case v == nil:
			errs = append(errs, fmt.Errorf("%s est absent", name))
		case math.IsNaN(*v) || *v < lo || *v > hi:
			errs = append(errs, fmt.Errorf("%s = %g, attendu entre %g et %g", name, *v, lo, hi))
		}
	}
	check("touches.delai_x", r.Bites.Delay, 0.1, 5)
	check("touches.delai_max_s", r.Bites.DelayMaxS, 6, 120)
	check("touches.relance_apres_echec_x", r.Bites.Retry, 0.1, 1)
	check("touches.secours_apres_echecs", r.Bites.Pity, 0, 50)

	check("appats_et_spots.influence_appat_x", r.Bait.Influence, 0, 3)
	if r.Bait.Enabled == nil {
		errs = append(errs, errors.New("appats_et_spots.amorcage_actif est absent (true ou false)"))
	}
	check("appats_et_spots.amorcage_gain", r.Bait.Gain, 0, 10)
	check("appats_et_spots.amorcage_plafond_x", r.Bait.Cap, 1, 10)
	check("appats_et_spots.amorcage_surdosage_portions", r.Bait.Overdose, 5, 200)
	if m := r.Bait.RadiiM; len(m) != 3 || !(m[0] > 0 && m[0] <= m[1] && m[1] <= m[2] && m[2] <= 100) {
		errs = append(errs, errors.New("appats_et_spots.amorcage_rayons_m attend 3 distances croissantes, 100 m au plus"))
	}

	check("taille_des_poissons.petits_pct", r.Size.Small, 0, 100)
	check("taille_des_poissons.qualifies_pct", r.Size.Good, 0, 100)
	check("taille_des_poissons.trophees_pct", r.Size.Trophy, 0, 100)
	check("taille_des_poissons.super_trophees_pct", r.Size.Super, 0, 100)
	check("taille_des_poissons.poids_x", r.Size.Weight, 0.5, 3)
	if s := r.Size; s.Small != nil && s.Good != nil && s.Trophy != nil && s.Super != nil {
		if sum := *s.Small + *s.Good + *s.Trophy + *s.Super; math.Abs(sum-100) > 0.01 {
			errs = append(errs, fmt.Errorf("taille_des_poissons : les quatre pourcentages font %g, il faut 100", sum))
		}
	}

	check("combat.fatigue_poissons_x", r.Fight.Fatigue, 0.2, 50)
	if r.Fight.Announce == nil {
		errs = append(errs, errors.New("combat.annonce_poisson_ferre est absent (true ou false)"))
	}
	if r.Fight.NoEscape == nil {
		errs = append(errs, errors.New("combat.decrochage_impossible est absent (true ou false)"))
	}
	// Les trophées commencent à 500 kg et les super trophées à 1000 kg.
	check("beluga.poids_min_kg", r.Beluga.Min, 0, 499)
	check("beluga.poids_max_kg", r.Beluga.Max, 1150, 5000)
	check("beluga.part_des_touches_au_jig_pct", r.Beluga.Jig, 0, 90)
	check("economie.prix_marche_x", r.Economy.Market, 0.1, 50)
	check("economie.primes_cafe_x", r.Economy.Cafe, 0.1, 50)
	check("economie.cout_reparation_x", r.Economy.Repair, 0.01, 10)
	check("progression.xp_joueur_x", r.Progress.XP, 0.1, 50)
	check("progression.xp_poisson_relache_ratio", r.Progress.Release, 0, 1)
	check("progression.gain_competences_x", r.Progress.Skills, 0, 20)
	check("usure.combat_x", r.Wear.Fight, 0, 10)
	check("usure.par_capture_x", r.Wear.Catch, 0, 10)
	return errors.Join(errs...)
}

// Tunables traduit les taux en réglages du serveur.
func (r *Rates) Tunables() []Tunable {
	flag := func(on *bool) float64 {
		if *on {
			return 1
		}
		return 0
	}
	out := []Tunable{
		{"bite_delay_scale", "Délai entre les touches (×)", 1, *r.Bites.Delay},
		{"bite_delay_max", "Attente maximale avant multiplicateur (s)", 20, *r.Bites.DelayMaxS},
		{"bite_empty_retry_scale", "Relance après une touche ratée (×)", 1, *r.Bites.Retry},
		{"bite_gate_pity_rounds", "Coup de pouce après N essais vides", 0, *r.Bites.Pity},

		{"bait_pref_scale", "Influence du bon appât (×)", 1, *r.Bait.Influence},
		{"groundbait_enabled", "Amorçage actif", 0, flag(r.Bait.Enabled)},
		{"groundbait_gain", "Force de l'amorçage", 1.5, *r.Bait.Gain},
		{"groundbait_cap", "Bonus maximal de l'amorçage (×)", 2.6, *r.Bait.Cap},
		{"groundbait_range_core_m", "Amorçage : plein effet jusqu'à (m)", 4, r.Bait.RadiiM[0]},
		{"groundbait_range_mid_m", "Amorçage : effet 60 % à (m)", 7, r.Bait.RadiiM[1]},
		{"groundbait_range_outer_m", "Amorçage : effet nul à (m)", 10, r.Bait.RadiiM[2]},
		{"groundbait_overdose_from", "Surdosage à partir de (portions)", 15, *r.Bait.Overdose},

		{"grade_pct_below", "Petits poissons (%)", 3, *r.Size.Small},
		{"grade_pct_qualified", "Poissons qualifiés (%)", 87.5, *r.Size.Good},
		{"grade_pct_trophy", "Trophées (%)", 9, *r.Size.Trophy},
		{"grade_pct_super", "Super trophées (%)", 0.5, *r.Size.Super},
		{"fish_weight_scale", "Poids des poissons (×)", 1, *r.Size.Weight},

		// L'endurance divisée par N fait fatiguer N fois plus vite.
		{"fish_stamina_scale", "Endurance des poissons (×)", 1, round12(1 / *r.Fight.Fatigue)},
		{"fish_hooked_chat", "Annonce du poisson ferré dans le chat", 0, flag(r.Fight.Announce)},

		{NoEscapeKey, "Décrochage impossible", 0, flag(r.Fight.NoEscape)},
		{BelugaMinKey, "Béluga : poids minimal (kg)", 0, *r.Beluga.Min},
		{BelugaMaxKey, "Béluga : poids maximal (kg)", 0, *r.Beluga.Max},
		{BelugaJigKey, "Béluga : part des touches au jig (%)", 0, *r.Beluga.Jig},

		{MarketKey, "Prix du marché (×)", 1, *r.Economy.Market},
		{CafeKey, "Primes du café (×)", 1, *r.Economy.Cafe},
		{RepairKey, "Coût atelier et réparations (×)", 1, *r.Economy.Repair},

		{"xp_gain", "XP du joueur (×)", 1, *r.Progress.XP},
		{"release_xp_ratio", "Part d'XP d'un poisson relâché", 0.5, *r.Progress.Release},

		{SkillKey, "Gain de compétence, fabrication et récolte (×)", 1, *r.Progress.Skills},
		{CatchWearKey, "Usure par capture et par touche (×)", 1, *r.Wear.Catch},
		{FightWearKey, "Usure au combat (×)", 1, *r.Wear.Fight},
	}
	for grade, name := range []string{"petit", "qualifié", "trophée", "super trophée"} {
		out = append(out, Tunable{fmt.Sprintf("skill_grade_mult_%d", grade+1),
			"Gain de compétence, poisson " + name + " (×)", 1, *r.Progress.Skills})
	}
	for _, w := range []struct {
		key, label string
		def        float64
	}{
		{"reel_slip_wear", "Usure du frein", 0.0001},
		{"wear_stress_oil_per_s", "Usure de l'huile", 0.0004},
		{"wear_stress_gear_per_s", "Usure des engrenages", 0.0004},
		{"wear_stress_guides_per_s", "Usure des anneaux", 0.0004},
		{"wear_stress_bearing_per_s", "Usure des roulements", 0.00012},
		{"wear_stress_spool_per_s", "Usure de la bobine", 0.00012},
		{"wear_stress_rodblank_per_s", "Usure du blank", 0.00003},
		{"wear_leader_per_stress_sec", "Usure du bas de ligne", 0.00005},
	} {
		out = append(out, Tunable{w.key, w.label + " au combat (%/s)", w.def, round12(w.def * *r.Wear.Fight)})
	}
	return out
}

// round12 garde 12 chiffres : 0,0004 × 0,7 ne doit pas s'écrire 0,00027999999999999998.
func round12(v float64) float64 {
	v, _ = strconv.ParseFloat(strconv.FormatFloat(v, 'g', 12, 64), 64)
	return v
}

// fingerprint change dès qu'un réglage du fichier change.
func (r *Rates) fingerprint() string {
	h := sha256.New()
	for _, t := range r.Tunables() {
		fmt.Fprintf(h, "%s=%s\n", t.Key, Format(t.Value))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ApplyIfChanged applique le fichier s'il diffère de la dernière version
// appliquée. Les réglages faits depuis dans la console, ou un retour aux valeurs
// d'origine, sont respectés tant que le fichier ne bouge pas.
func ApplyIfChanged(ctx context.Context, db *store.DB, r *Rates) (bool, error) {
	last, _, err := db.KVGet(ctx, appliedKey)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if last == r.fingerprint() {
		return false, nil
	}
	return true, Apply(ctx, db, r)
}

const author = "custom_rates"

// Apply écrit tous les réglages en une seule transaction.
func Apply(ctx context.Context, db *store.DB, r *Rates) error {
	return inTx(ctx, db, func(tx *sql.Tx) error {
		for _, t := range r.Tunables() {
			if err := db.TunableSetTx(ctx, tx, t.Key, Format(t.Value), author); err != nil {
				return err
			}
		}
		return store.KVSetTx(ctx, tx, appliedKey, r.fingerprint())
	})
}

// Reset efface les réglages gérés par le fichier : le serveur reprend ses
// valeurs d'origine. Les autres réglages de la console ne sont pas touchés.
func Reset(ctx context.Context, db *store.DB, r *Rates) error {
	return inTx(ctx, db, func(tx *sql.Tx) error {
		for _, t := range r.Tunables() {
			if _, err := tx.ExecContext(ctx, `DELETE FROM tunables WHERE key=?`, t.Key); err != nil {
				return err
			}
		}
		return nil
	})
}

func inTx(ctx context.Context, db *store.DB, fn func(*sql.Tx) error) error {
	tx, err := db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Current lit les valeurs actives. Une ligne absente ou illisible vaut la valeur
// d'origine, comme pour le serveur de jeu.
func Current(ctx context.Context, db *store.DB, r *Rates) (map[string]float64, error) {
	rows, err := db.TunableList(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]float64{}
	for _, t := range r.Tunables() {
		out[t.Key] = t.Default
		if raw, ok := rows[t.Key]; ok {
			if v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64); err == nil {
				out[t.Key] = v
			}
		}
	}
	return out, nil
}

// Overrides signale les réglages de la console qui priment sur le fichier.
func Overrides(ctx context.Context, db *store.DB) ([]string, error) {
	var out []string
	var waters int
	if err := db.SQL.QueryRowContext(ctx, `SELECT COUNT(*) FROM fish_bite_setting`).Scan(&waters); err != nil {
		return nil, err
	}
	if waters > 0 {
		out = append(out, fmt.Sprintf("%d plan(s) d'eau ont leurs propres délais de touche dans la console : le fichier n'y change rien", waters))
	}
	rows, err := db.TunableList(ctx)
	if err != nil {
		return nil, err
	}
	if rows["grade_ratio_enabled"] == "0" {
		out = append(out, "le mode de taille « par pourcentage » est coupé dans la console : les pourcentages du fichier sont ignorés")
	}
	if rows["bite_pace_enabled"] == "1" {
		out = append(out, "le « rythme des touches » est activé dans la console : il remplace le délai maximal du fichier")
	}
	if v, err := strconv.ParseFloat(rows["bite_delay_fixed"], 64); err == nil && v > 0 {
		out = append(out, "un délai de touche fixe est réglé dans la console : il remplace ceux du fichier")
	}
	return out, nil
}

// Format écrit un nombre sans zéros inutiles.
func Format(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }
