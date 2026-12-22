package gameserver

import (
	"math"
	"testing"

	"rf4server/internal/proto"
	"rf4server/internal/store"
)

func near(a, b float64) bool { return math.Abs(a-b) < 0.01 }

// Achète les modèles renforcés comme le ferait le jeu et vérifie ce qu'il reçoit.
func TestCustomGearBoughtInShop(t *testing.T) {
	srv, db := newTungusShopTestServer(t)
	ctx := t.Context()
	uid := tungusShopTestUID
	const coins = 100_000
	if _, err := db.SQL.Exec(`UPDATE profile SET silver=? WHERE uid=?`, coins*100, uid); err != nil {
		t.Fatal(err)
	}
	stores := []string{"fishing_store_01", "fishing_store_02", "fishing_store_19"}
	for i, id := range []string{"cast_10163_M100HH", "elcon_6001", "elcon_6002"} {
		want, _ := store.CustomItemFor(id)
		for _, s := range stores {
			if p, err := db.ShopItemGet(ctx, s, id); err != nil || p.Silver != want.Silver || p.Gold != 0 || p.Stock <= 0 {
				t.Fatalf("%s dans %s : %+v %v", id, s, p, err)
			}
		}
		body, err := proto.EncodeValue(proto.Args524(proto.StrVal(stores[i]), proto.StrVal(id), proto.U64(1)), srv.Table())
		if err != nil {
			t.Fatal(err)
		}
		req := tungusShopBuyRequest(srv, id, 2)
		tree, _, err := proto.DecodeValue(body, 0, srv.Table())
		if err != nil {
			t.Fatal(err)
		}
		req.Body, req.Tree = body, tree
		if res := srv.dispatch.executeRequest(req, true); res.failed || res.nativeFailure || !res.hasResponse {
			t.Fatalf("achat de %s refusé : %+v", id, res)
		}
	}
	var left int64
	if err := db.SQL.QueryRow(`SELECT silver FROM profile WHERE uid=?`, uid).Scan(&left); err != nil || left != (coins-91_000)*100 {
		t.Fatalf("reste %d centimes %v", left, err)
	}
	if _, err := srv.RepairReelEnginePower(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.RepairReelComponents(ctx); err != nil {
		t.Fatal(err)
	}
	items, err := db.ListItemsByContainer(ctx, uid, "backpack")
	if err != nil || len(items) != 3 {
		t.Fatalf("%d objets, %v", len(items), err)
	}
	for _, it := range items {
		checkGear(t, srv, it)
	}
	// Le modèle ordinaire partage disque et moteur : il ne doit pas bouger.
	plain, err := srv.CreateItem(ctx, uid, "elcon_6003", "backpack", 1)
	if err != nil {
		t.Fatal(err)
	}
	drag, motor, body := reelValues(t, srv, plain)
	if !near(drag, 38.1) && math.Abs(drag-38.1) > 0.1 || math.Abs(motor-47) > 0.5 || math.Abs(body-411) > 1 {
		t.Fatalf("Electro Raptor ordinaire modifié : frein %.1f moteur %.1f corps %.1f", drag, motor, body)
	}
}

func checkGear(t *testing.T, srv *Server, it *store.Item) {
	t.Helper()
	want, _ := store.CustomItemFor(it.ItemID)
	if want.RodKg > 0 {
		tree, err := srv.ItemToTree(t.Context(), it)
		if err != nil {
			t.Fatal(err)
		}
		if kg, _ := wireFloatAt(tree, csStrength); !near(kg, want.RodKg) {
			t.Fatalf("canne : %.1f kg, attendu %.0f", kg, want.RodKg)
		}
		return
	}
	drag, motor, body := reelValues(t, srv, it)
	if !near(drag, want.DragKg) || !near(motor, want.MotorKg) || !near(body, want.BodyKg) {
		t.Fatalf("%s : frein %.1f moteur %.1f corps %.1f, attendu %+v", it.ItemID, drag, motor, body, want)
	}
	if rated, ok := srv.reelWasherRatedFromRow(t.Context(), it); !ok || !near(rated, want.DragKg) {
		t.Fatalf("%s : frein nominal %.1f", it.ItemID, rated)
	}
	fields, err := FieldsFromJSON(it.FieldsJSON)
	if err != nil {
		t.Fatal(err)
	}
	if lives, ok := srv.reelPartLivesInFields(t.Context(), it, fields); !ok || !near(lives[reelPartCatWasher], 1) {
		t.Fatalf("%s : disque annoncé usé : %v", it.ItemID, lives)
	}
}

func reelValues(t *testing.T, srv *Server, it *store.Item) (drag, motor, body float64) {
	t.Helper()
	it, err := srv.DB.GetItemByGUID(t.Context(), it.GUID)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := srv.ItemToTree(t.Context(), it)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = wireFloatAt(tree, csStrength)
	for _, f := range tree.Fields {
		if f.Val == nil || f.Val.Kind != proto.KindObj {
			continue
		}
		switch f.Val.Class {
		case "loedbndnill":
			drag, _, _ = frictionWasherDrag(f.Val)
		case "kbpmmclfipg":
			motor, _ = wireFloatAt(f.Val, "npnlhobgfen")
		}
	}
	return drag, motor, body
}

func TestCoinGiftGivenOnce(t *testing.T) {
	srv, _, ctx := newMiscProbe(t)
	silver := func(uid int64) (n int64) {
		srv.DB.SQL.QueryRow(`SELECT silver FROM profile WHERE uid=?`, uid).Scan(&n)
		return n
	}
	if ok, err := GrantOnce(ctx, srv.DB, 42, Gift{ID: "essai", Coins: 100_000}); ok || err != nil {
		t.Fatalf("joueur sans profil : %v %v", ok, err)
	}
	before := silver(1000001)
	for i, want := range []bool{true, false} {
		if ok, err := GrantOnce(ctx, srv.DB, 1000001, Gift{ID: "essai", Coins: 100_000}); ok != want || err != nil {
			t.Fatalf("essai %d : %v %v", i, ok, err)
		}
	}
	if got := silver(1000001) - before; got != 100_000*100 {
		t.Fatalf("crédit de %d centimes", got)
	}
}

func TestLevelGiftNeverLowers(t *testing.T) {
	srv, _, ctx := newMiscProbe(t)
	const uid = 1000001
	give := func(id string, level int64) (int64, int64) {
		t.Helper()
		if ok, err := GrantOnce(ctx, srv.DB, uid, Gift{ID: id, Level: level}); !ok || err != nil {
			t.Fatal(ok, err)
		}
		p, err := srv.DB.EnsureProfile(ctx, uid)
		if err != nil {
			t.Fatal(err)
		}
		return p.Level, p.XP
	}
	if level, xp := give("a", 34); level != 34 || levelForXp(xp) != 34 {
		t.Fatalf("niveau %d, XP %d", level, xp)
	}
	if level, _, _ := srv.grantXpMonotonic(ctx, uid, 10); level != 34 {
		t.Fatalf("niveau %d après une prise", level)
	}
	if level, xp := give("b", 10); level != 34 || xp != baseXp(34)+10 {
		t.Fatalf("niveau abaissé : %d, XP %d", level, xp)
	}
}

func TestHUDFollowsAFight(t *testing.T) {
	s, _ := newRigTestServer(t)
	sess, peer := newTunnelProbe(t, s)
	collectHookedChat(peer)
	s.sessions[sess.ID] = sess
	rod, err := s.CreateItem(t.Context(), sess.Userid, "spin_10001_S60L", "backpack", 1)
	if err != nil {
		t.Fatal(err)
	}
	st := s.selectFishingRod(sess.Userid, rod.GUID)
	fish := &RolledFish{FishGUID: newFishGUID(), Species: "beluga", WeightG: 300_000, Grade: 3}
	set := func(fn func()) HUDRod {
		t.Helper()
		st.mu.Lock()
		fn()
		st.mu.Unlock()
		rods := s.HUD(t.Context(), sess.Userid)
		if len(rods) != 1 {
			t.Fatalf("%d lignes", len(rods))
		}
		return rods[0]
	}
	if n := len(s.HUD(t.Context(), sess.Userid)); n != 0 {
		t.Fatalf("%d lignes avant le lancer", n)
	}
	if r := set(func() { st.GearGuid, st.CastActive, st.InWater = rod.GUID, true, true }); r.State != HUDWaiting {
		t.Fatalf("%+v", r)
	}
	if r := set(func() { st.Pending = fish }); r.State != HUDWaiting {
		t.Fatalf("poisson annoncé avant d'être envoyé au jeu : %+v", r)
	}
	if r := set(func() { st.PushSent = true }); r.State != HUDBite || r.Name != "Beluga" || r.WeightG != 300_000 || r.Energy != 1 {
		t.Fatalf("%+v", r)
	}
	full := set(func() { st.Hooked = true })
	if full.State != HUDHooked || full.PullKg <= 0 {
		t.Fatalf("%+v", full)
	}
	st.recordFight(fish, loadFrame(t, 0.775, 142)) // à mi-fatigue
	if r := set(func() {}); !near(r.Energy, 0.5) || !near(r.PullKg, full.PullKg*0.775) || r.LimitKg != 142 {
		t.Fatalf("%+v", r)
	}
	st.recordFight(fish, loadFrame(t, 0.1, 142))
	if r := set(func() {}); r.Energy > 1e-6 {
		t.Fatalf("poisson épuisé : %+v", r)
	}
	next := *fish
	next.FishGUID = newFishGUID()
	if r := set(func() { st.Pending = &next }); r.Energy != 1 || r.LimitKg != 0 {
		t.Fatalf("mesures du poisson précédent gardées : %+v", r)
	}
	if r := set(func() { st.Resolved = true }); r.State != HUDWaiting || r.Species != "" {
		t.Fatalf("%+v", r)
	}
}
