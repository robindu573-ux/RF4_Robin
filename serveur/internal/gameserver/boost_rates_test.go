package gameserver

import (
	"context"
	"math"
	"os"
	"testing"
	"time"

	"rf4server/internal/boost"
	"rf4server/internal/config"
	"rf4server/internal/logging"
	"rf4server/internal/proto"
	"rf4server/internal/store"
)

// boostedServers renvoie deux serveurs neufs : l'un d'origine, l'autre avec le
// custom_rates.json livré, écrit en base puis relu comme en production.
func boostedServers(t *testing.T) (plain, boosted *Server, rates *boost.Rates) {
	t.Helper()
	rates, err := boost.Load("../../../custom_rates.json")
	if err != nil {
		t.Fatal(err)
	}
	plain, _ = newStaticRigTestServer(t)
	boosted, db := newStaticRigTestServer(t)
	if err := boost.Apply(context.Background(), db, rates); err != nil {
		t.Fatal(err)
	}
	boosted.tunMu.Lock()
	boosted.tunCache = nil
	boosted.tunMu.Unlock()
	return plain, boosted, rates
}

func ratio(t *testing.T, name string, before, after, want, tol float64) {
	t.Helper()
	t.Logf("%-34s avant %-10.5g après %-10.5g × %.3f", name, before, after, after/before)
	if math.Abs(after/before-want) > tol {
		t.Errorf("%s : × %.4f, attendu × %.4f", name, after/before, want)
	}
}

func TestBoostBiteDelays(t *testing.T) {
	plain, boosted, _ := boostedServers(t)
	mean := func(s *Server, rig int64) float64 {
		st, sum := &FishState{RigType: rig}, 0.0
		const n = 20000
		for range n {
			sum += s.biteDelay(st)
		}
		return sum / n
	}
	var lure int64
	for rig := range rigTypeLureFamily {
		if rigTypeLureFamily[rig] && !marineRigType(rig) {
			lure = rig
		}
	}
	for name, rig := range map[string]int64{"flotteur/fond": 1, "leurre": lure} {
		before, after := mean(plain, rig), mean(boosted, rig)
		t.Logf("attente moyenne %s : %.2f s -> %.2f s", name, before, after)
		if after > before*0.6 {
			t.Errorf("%s : touches pas assez rapprochées (%.2f s -> %.2f s)", name, before, after)
		}
	}
}

func TestBoostTrophyShare(t *testing.T) {
	plain, boosted, rates := boostedServers(t)
	v, tr, sup := int64(1000), int64(4000), int64(7000)
	share := func(s *Server) (trophy, super float64) {
		const n = 100000
		for range n {
			w, ok := s.sampleWeightByGradeRatio(cachedGradeLines{val: &v, trophy: &tr, blue: &sup}, 1, 1, 0)
			switch {
			case !ok:
				t.Fatal("tirage refusé")
			case w >= sup:
				super++
			case w >= tr:
				trophy++
			}
		}
		return trophy / n * 100, super / n * 100
	}
	bt, bs := share(plain)
	at, as := share(boosted)
	t.Logf("trophées %.2f %% -> %.2f %%, super trophées %.2f %% -> %.2f %%", bt, at, bs, as)
	if math.Abs(at-*rates.Size.Trophy) > 0.6 || math.Abs(as-*rates.Size.Super) > 0.2 {
		t.Errorf("répartition obtenue %.2f / %.2f", at, as)
	}
	if math.Abs(bt-9) > 0.6 || math.Abs(bs-0.5) > 0.2 {
		t.Errorf("répartition d'origine inattendue %.2f / %.2f", bt, bs)
	}
}

func TestBoostMarketQuoteEqualsPayment(t *testing.T) {
	plain, boosted, rates := boostedServers(t)
	const uid, guid = int64(7201), "d1000000000000000000000000000000"
	ctx := context.Background()
	run := func(s *Server) (quote, paid int64) {
		if _, err := s.DB.EnsureProfile(ctx, uid); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DB.SQL.Exec(`INSERT INTO keepnet_items(echo_guid,uid,species,name_zh,weight_g,length_m,cat,keep_loc,keep_spot,keep_bait,keep_level,ts)
			VALUES(?,?,'bream','',6054,0.2,3,'loc1_02',1,'worm','level_001_lake',?)`, guid, uid, float64(time.Now().Unix())); err != nil {
			t.Fatal(err)
		}
		s.setLevel(uid, "level_001_lake")
		body, ok := hMarketRate(economyTestCtx(s, uid, proto.Args524(proto.Guid(guid))))
		if !ok {
			t.Fatal("cotation refusée")
		}
		v, _, err := proto.DecodeValue(body, 0, s.Table())
		if err != nil {
			t.Fatal(err)
		}
		quote = int64(*v.Items[0].Field(1).Num)
		before, _ := s.DB.GetProfile(ctx, uid)
		// Réglages périmés : la vente doit les relire hors transaction, sans se bloquer.
		s.tunMu.Lock()
		s.tunAt = time.Time{}
		s.tunMu.Unlock()
		start := time.Now()
		if _, ok := hMarketSell(economyTestCtx(s, uid, proto.Args524(proto.Guid(guid)))); !ok {
			t.Fatal("vente refusée")
		}
		if d := time.Since(start); d > time.Second {
			t.Errorf("vente en %v : réglages relus pendant la transaction ?", d)
		}
		after, _ := s.DB.GetProfile(ctx, uid)
		return quote, after.Silver - before.Silver
	}
	bq, bp := run(plain)
	aq, ap := run(boosted)
	if bq != bp || aq != ap {
		t.Errorf("prix affiché et payé différents : %d/%d puis %d/%d", bq, bp, aq, ap)
	}
	ratio(t, "vente brème 6 kg (centimes)", float64(bp), float64(ap), *rates.Economy.Market, 0.001)
}

func TestBoostCafeRewards(t *testing.T) {
	plain, boosted, rates := boostedServers(t)
	ctx, now := context.Background(), time.Now().Unix()
	const level = "level_001_lake"
	before, err := plain.cafeTemplates(ctx, level, now)
	if err != nil {
		t.Fatal(err)
	}
	after, err := boosted.cafeTemplates(ctx, level, now)
	if err != nil || len(before) != len(after) || len(after) == 0 {
		t.Fatalf("commandes : %d puis %d, %v", len(before), len(after), err)
	}
	var b, a float64
	for i := range before {
		if before[i].Species != after[i].Species || before[i].Quantity != after[i].Quantity {
			t.Errorf("commande %d : la demande a changé", i)
		}
		if before[i].PricingVersion == after[i].PricingVersion {
			t.Errorf("commande %d : l'ancienne prime enregistrée serait conservée", i)
		}
		b += float64(before[i].RewardCents)
		a += float64(after[i].RewardCents)
	}
	ratio(t, "total des primes café (centimes)", b, a, *rates.Economy.Cafe, 0.001)

	// Une prime saisie dans la console reste exactement celle qui a été saisie.
	slots := make([]store.CafeBountySlot, store.CafeBountySlotCount)
	for i := range slots {
		slots[i] = store.CafeBountySlot{Slot: i, Species: "bream", MinWeightG: 1000, Quantity: 1, RewardCents: 1234, PeriodSeconds: 3600}
	}
	manual, err := boosted.cafeBountyTemplates(ctx, level, store.CafeBountyState{Active: true, Slots: slots}, now)
	if err != nil || manual[0].RewardCents != 1234 {
		t.Errorf("prime manuelle modifiée : %+v, %v", manual, err)
	}
}

func TestBoostRepairCost(t *testing.T) {
	plain, boosted, rates := boostedServers(t)
	run := func(s *Server) float64 {
		reel, _ := newWornReelForBilling(t, s, s.DB, 100000)
		paid, ok := runWholeItemRepair(t, s, s.DB, reel.GUID, 0.5, repairRequestWithSlots("workshop_01", reel.GUID, nil, 0))
		if !ok {
			t.Fatal("réparation refusée")
		}
		return float64(paid)
	}
	before, after := run(plain), run(boosted)
	ratio(t, "réparation moulinet (centimes)", before, after, *rates.Economy.Repair, 0.005)

	quote := func(s *Server) float64 {
		return workshopMultiplier(economyTestCtx(s, 1000001, proto.Args524(proto.StrVal("workshop_01"))))
	}
	ratio(t, "devis pièces détachées (×)", quote(plain), quote(boosted), *rates.Economy.Repair, 1e-9)
}

func TestBoostXPAndWear(t *testing.T) {
	plain, boosted, rates := boostedServers(t)
	ctx := context.Background()
	const uid = int64(1000001)
	run := func(s *Server) (xp, wear float64) {
		if _, err := s.DB.EnsureProfile(ctx, uid); err != nil {
			t.Fatal(err)
		}
		fish := &RolledFish{FishGUID: newFishGUID(), Species: "bream", Grade: 3, WeightG: 6054, HappyHourKnown: true}
		if s.settleCatchXP(ctx, uid, fish, 5) == nil {
			t.Fatal("capture non enregistrée")
		}
		p, err := s.DB.GetProfile(ctx, uid)
		if err != nil {
			t.Fatal(err)
		}
		return float64(p.XP), s.catchWear("lure")
	}
	bx, bw := run(plain)
	ax, aw := run(boosted)
	ratio(t, "XP brème trophée 6 kg", bx, ax, *rates.Progress.XP, 0.01)
	ratio(t, "usure leurre par capture", bw, aw, *rates.Wear.Catch, 1e-9)
	ratio(t, "usure huile au combat", plain.reelStressRateFor(reelPartCatOil), boosted.reelStressRateFor(reelPartCatOil), *rates.Wear.Fight, 1e-9)
	if g := boosted.tunableF("skill_grade_mult_2", 1); g != *rates.Progress.Skills {
		t.Errorf("gain de compétence × %g", g)
	}
}

// TestBoostLiveDatabase vérifie la base d'un vrai serveur (RF4_LIVE_DB) : ce que
// le jeu y lit doit être ce que demande custom_rates.json.
func TestBoostLiveDatabase(t *testing.T) {
	path := os.Getenv("RF4_LIVE_DB")
	if path == "" {
		t.Skip("RF4_LIVE_DB non défini")
	}
	rates, err := boost.Load("../../../custom_rates.json")
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := NewServer(config.Game{}, logging.Discard(), nil)
	s.SetDB(db)
	for _, tn := range rates.Tunables() {
		if got := s.tunableF(tn.Key, math.NaN()); got != tn.Value {
			t.Errorf("%s = %v, attendu %v", tn.Key, got, tn.Value)
		}
	}
}

// TestBoostNoWear rejoue combat, glissement du frein, capture et touche sur leurre
// souple : à 0, aucune durabilité ne doit bouger, moulinet et leurre compris.
func TestBoostNoWear(t *testing.T) {
	plain, boosted, rates := boostedServers(t)
	if *rates.Wear.Fight != 0 || *rates.Wear.Catch != 0 {
		t.Skip("l'usure n'est pas coupée dans custom_rates.json")
	}
	ctx := context.Background()
	run := func(s *Server) (slip, stress, lure float64) {
		w := fightReelWear{valid: true, dragKg: 5, pullKg: 20, oilWear: 1, oilMatch: 1}
		_, slip, _, slipSecs := s.fightReelTickWear(w, 5)
		if slipSecs != 5 {
			t.Errorf("le frein doit toujours glisser : %g s", slipSecs)
		}
		for cat := range reelStressRateTunables {
			stress += s.reelStressRateFor(cat)
		}
		stress += s.leaderStressWearPerSec()

		rod := baitTestRod(t, s)
		_, child := baitTestMount(t, s, rod, "softplastic_2627", 3, 350)
		before, _ := s.DB.GetItemByGUID(ctx, child)
		if _, err := s.consumeBaitEvent(ctx, 1000001, rod, "touche", []string{child}, false); err != nil {
			t.Fatal(err)
		}
		after, _ := s.DB.GetItemByGUID(ctx, child)
		lure = before.Durability - after.Durability

		rows, err := s.prepareCatchWear(ctx, 1000001, rod)
		if err != nil {
			t.Fatal(err)
		}
		if (len(rows) > 0) != (s == plain) {
			t.Errorf("capture : %d pièces usées", len(rows))
		}
		return
	}
	a, b, c := run(plain)
	if a <= 0 || b <= 0 || c <= 0 {
		t.Fatalf("usure d'origine attendue, obtenu %g %g %g", a, b, c)
	}
	if a, b, c := run(boosted); a != 0 || b != 0 || c != 0 {
		t.Errorf("usure restante : frein %g, pièces %g, leurre souple %g", a, b, c)
	}
}

// Le gain de compétence boosté vaut aussi pour la fabrication (grade 0).
func TestBoostSkillGain(t *testing.T) {
	plain, boosted, rates := boostedServers(t)
	for grade := int64(0); grade <= 4; grade++ {
		before := plain.skillProficiencyGainForGradeRoll(2, grade, 0, 0, 0)
		after := boosted.skillProficiencyGainForGradeRoll(2, grade, 0, 0, 0)
		ratio(t, "gain de compétence", before, after, *rates.Progress.Skills, 1e-9)
	}
}
