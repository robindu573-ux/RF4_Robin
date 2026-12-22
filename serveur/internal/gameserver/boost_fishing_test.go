package gameserver

import (
	"math"
	"testing"

	"rf4server/internal/boost"
)

func setTunables(t *testing.T, s *Server, kv map[string]string) {
	t.Helper()
	for k, v := range kv {
		if err := s.DB.TunableSet(t.Context(), k, v, "test"); err != nil {
			t.Fatal(err)
		}
	}
	s.execAdminReloadTunables()
}

var belugaTunables = map[string]string{
	boost.BelugaMinKey: "450", boost.BelugaMaxKey: "2500", boost.BelugaJigKey: "10",
	"grade_pct_below": "2", "grade_pct_qualified": "88", "grade_pct_trophy": "6.67", "grade_pct_super": "3.33",
}

func TestBelugaOnJigAtAkhtuba(t *testing.T) {
	s, _ := newTungusShopTestServer(t)
	const casts = 4000
	share := func(bait string, depthCM int64) (float64, []*RolledFish) {
		var out []*RolledFish
		total := 0
		for range casts {
			f := s.rollFishWithRules("level_009_ahtuba", bait, 0, fishingSkillBonus{BiteSpeed: 1},
				fishRollContext{rigType: 5, baits: []string{bait}, loc: "level_009_ahtuba", depthCM: depthCM})
			if f == nil {
				continue
			}
			total++
			if f.Species == belugaKey {
				out = append(out, f)
			}
		}
		if total == 0 {
			t.Fatalf("aucun poisson avec %s", bait)
		}
		return 100 * float64(len(out)) / float64(total), out
	}
	const shad, crank = "softplastic_m_1669", "crank_s_1857"
	before, _ := share(shad, 500)
	setTunables(t, s, belugaTunables)
	jig, fish := share(shad, 500)
	other, _ := share(crank, 500)
	surface, _ := share(shad, 50)
	t.Logf("part du béluga : jig avant %.2f %%, après %.2f %%, crank %.2f %%, jig à 0,5 m %.2f %%", before, jig, other, surface)
	if before > 4 || jig < 8 || jig > 13 || other > 4 || surface != 0 {
		t.Fatal("parts inattendues")
	}
	grades := map[int64]int{}
	for _, f := range fish {
		want := int64(2)
		if f.WeightG >= 1_000_000 {
			want = 4
		} else if f.WeightG >= 500_000 {
			want = 3
		}
		if f.WeightG < 450_000 || f.WeightG > 2_500_000 || f.Grade != want {
			t.Fatalf("%d g, taille %d", f.WeightG, f.Grade)
		}
		grades[f.Grade]++
	}
	t.Log("tailles", grades)
}

func TestBelugaWeightsReachTheLimit(t *testing.T) {
	s, _ := newTungusShopTestServer(t)
	setTunables(t, s, belugaTunables)
	lo, hi, n := math.Inf(1), 0.0, map[int64]int{}
	const draws = 40_000
	for range draws {
		w := s.sampleWeightDB(t.Context(), belugaKey, 1, 1, 0, fishRollContext{})
		lo, hi = min(lo, float64(w)/1000), max(hi, float64(w)/1000)
		n[s.rollGradeForRoll(t.Context(), belugaKey, w, fishRollContext{})]++
	}
	t.Logf("%.0f à %.0f kg, tailles %v, longueur à 2500 kg %.1f m", lo, hi, n, speciesLengthM(belugaKey, 0.003876, 0.5371, 2_500_000))
	if lo < 450 || lo > 451 || hi > 2500 || hi < 2400 || n[1] != 0 {
		t.Fatal("limites non respectées")
	}
	if p := 100 * float64(n[3]) / draws; math.Abs(p-6.8) > 0.6 {
		t.Fatalf("trophées %.2f %%", p)
	}
	if w := s.sampleWeightDB(t.Context(), "ch_beluga", 1, 1, 0, fishRollContext{}); w <= 0 {
		t.Fatal("les autres espèces ne doivent pas changer")
	}
	l := s.ratioLinesForRoll(t.Context(), "carp", fishRollContext{})
	if l.forcedMinG != 0 || l.forcedMaxG != 0 {
		t.Fatal("la carpe a reçu les limites du béluga")
	}
}

func TestNoEscapeSendsFullHold(t *testing.T) {
	s, _ := newTungusShopTestServer(t)
	fish := &RolledFish{FishGUID: newFishGUID(), Species: belugaKey, WeightG: 2_000_000, Grade: 2}
	hold := func() (float64, float64) {
		v := s.buildFish27(fish, "", "", 5)
		return protoF32Field(v, 17), protoF32Field(v, 20)
	}
	if a, _ := hold(); a >= 1 {
		t.Fatalf("valeur d'origine %v", a)
	}
	setTunables(t, s, map[string]string{boost.NoEscapeKey: "1"})
	if a, b := hold(); a*0.05 < 1 || b >= 1 || b < 0.999999 {
		t.Fatalf("tenue %v %v", a, b)
	}
}

func TestEscapedFishComesBack(t *testing.T) {
	const uid = test904UID
	env := newDLineTestEnv(t, uid)
	if _, err := env.db.EnsureProfile(t.Context(), uid); err != nil {
		t.Fatal(err)
	}
	st := env.srv.stateFor(uid)
	fish := &RolledFish{FishGUID: newFishGUID(), Species: belugaKey, WeightG: 460_000, Grade: 2}
	escape := func(f0 uint64) (*RolledFish, bool) {
		t.Helper()
		st.mu.Lock()
		st.CastActive, st.InWater, st.Resolved, st.Pending, st.Hooked = true, true, false, fish, true
		st.mu.Unlock()
		if _, ok := hFishingLeft(miscCtx(env.sess, 14, 12, leftTree(newFishGUID(), fish.FishGUID, f0))); !ok {
			t.Fatal("message refusé")
		}
		st.mu.Lock()
		defer st.mu.Unlock()
		return st.Pending, st.pendingTimer != nil
	}
	if f, _ := escape(2); f == fish {
		t.Fatal("réglage d'origine : le poisson doit partir")
	}
	setTunables(t, env.srv, map[string]string{boost.NoEscapeKey: "1"})
	for i := range noEscapeReturns {
		if f, armed := escape(uint64(1 + i%2)); f != fish || !armed {
			t.Fatalf("retour %d : gardé %v, programmé %v", i+1, f == fish, armed)
		}
	}
	if f, _ := escape(2); f == fish {
		t.Fatal("le poisson revient sans fin")
	}
	if got := counterValue(t, env.db, uid, "escapes"); got != 2 {
		t.Fatalf("%d décrochages comptés", got)
	}
}

func TestSkillsGift(t *testing.T) {
	srv, _ := newTungusShopTestServer(t)
	uid := tungusShopTestUID
	for i, want := range []bool{true, false} {
		if ok, err := GrantOnce(t.Context(), srv.DB, uid, Gift{ID: "competences", Skills: true}); ok != want || err != nil {
			t.Fatalf("passage %d : %v %v", i+1, ok, err)
		}
	}
	var cats, full int
	if err := srv.DB.SQL.QueryRow(`SELECT (SELECT COUNT(*) FROM skill_cat_def),
		(SELECT COUNT(*) FROM skill WHERE uid=? AND points=100)`, uid).Scan(&cats, &full); err != nil {
		t.Fatal(err)
	}
	if cats == 0 || full != cats {
		t.Fatalf("%d compétences à 100 sur %d", full, cats)
	}
}
