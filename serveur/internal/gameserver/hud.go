package gameserver

import (
	"context"
	"math"
	"sort"
	"strings"

	"rf4server/internal/i18n"
	"rf4server/internal/store"
)

// Données de l'affichage de pêche : une fenêtre posée sur le jeu les relit
// plusieurs fois par seconde. Lecture seule, rien n'y change la partie.

const (
	HUDWaiting = "attente"
	HUDBite    = "touche"
	HUDHooked  = "ferre"
)

// HUDRod décrit une ligne à l'eau.
type HUDRod struct {
	Slot    int64   `json:"raccourci"` // 0 si la canne n'a pas de raccourci
	State   string  `json:"etat"`
	Species string  `json:"espece,omitempty"`
	Name    string  `json:"nom,omitempty"` // nom anglais, à défaut de traduction
	WeightG int64   `json:"poids_g,omitempty"`
	Grade   int64   `json:"taille,omitempty"` // 1 petit, 2 qualifié, 3 trophée, 4 super trophée
	Energy  float64 `json:"endurance"`        // 1 = frais, 0 = épuisé
	PullKg  float64 `json:"force_kg,omitempty"`
	LimitKg float64 `json:"montage_kg,omitempty"`
}

// fightReading est la dernière mesure 14/8 d'un poisson.
type fightReading struct {
	fishGUID       string
	force, limitKg float64
}

func (st *FishState) recordFight(fish *RolledFish, body []byte) {
	force, ok := fishStaminaFromLoad(body)
	if !ok {
		return
	}
	limit, _ := fishRigLimitFromLoad(body)
	st.mu.Lock()
	st.fight = fightReading{fish.FishGUID, force, limit}
	st.mu.Unlock()
}

// fishEnergy convertit la force restante en endurance. Le jeu calcule
// force = 1 - fatigue², avec un plancher de 0,1 : la force baisse à peine au
// début puis s'effondre. La fatigue, elle, monte régulièrement ; c'est elle que
// la barre doit montrer.
func fishEnergy(force float64) float64 {
	const floor = 0.1
	return clampUnit(1 - math.Sqrt((1-clampUnit(force))/(1-floor)))
}

// HUD renvoie les lignes à l'eau d'un joueur connecté.
func (s *Server) HUD(ctx context.Context, uid int64) []HUDRod {
	if len(s.sessionsForUID(uid)) == 0 {
		return nil
	}
	var shortcuts []store.Shortcut
	if s.DB != nil {
		shortcuts, _ = s.DB.ListShortcuts(ctx, uid)
	}
	var out []HUDRod
	for _, st := range s.fishingStatesFor(uid) {
		st.mu.Lock()
		rod, gear, ok := s.hudRodLocked(st)
		st.mu.Unlock()
		if !ok {
			continue
		}
		for _, sc := range shortcuts {
			if strings.EqualFold(sc.GUID, gear) {
				rod.Slot = sc.Slot
				break
			}
		}
		out = append(out, rod)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Slot < out[j].Slot })
	return out
}

func (s *Server) hudRodLocked(st *FishState) (HUDRod, string, bool) {
	if !st.CastActive {
		return HUDRod{}, "", false
	}
	rod := HUDRod{State: HUDWaiting, Energy: 1}
	f := st.Pending
	if f == nil || st.Resolved || !(st.PushSent || st.Hooked) {
		return rod, st.GearGuid, st.InWater
	}
	rod.State = HUDBite
	if st.Hooked {
		rod.State = HUDHooked
	}
	rod.Species, rod.Name = f.Species, i18n.FishName("en", f.Species, f.Species)
	rod.WeightG, rod.Grade = f.WeightG, int64(f.Grade)
	force := 1.0
	if st.fight.fishGUID == f.FishGUID {
		force, rod.LimitKg = st.fight.force, st.fight.limitKg
		rod.Energy = fishEnergy(force)
	}
	rod.PullKg = s.fishFightPullKgfFor(f) * force
	return rod, st.GearGuid, true
}
