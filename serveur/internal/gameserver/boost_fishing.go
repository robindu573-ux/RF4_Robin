package gameserver

import (
	"slices"

	"rf4server/internal/boost"
)

const (
	belugaKey = "beluga"

	// Le jeu tire au sort le décrochage avec deux valeurs envoyées avec le
	// poisson. tid27.f17 est la chance que l'hameçon tienne au ferrage ; le jeu
	// la multiplie par 0,05 si la canne n'est pas tenue, d'où 20.
	// 1 - tid27.f20 est le risque de décrochage par seconde : il reste juste
	// au-dessus de zéro, valeur dont l'effet dans le jeu n'est pas établi.
	noEscapeSetHold   = 20.0
	noEscapeFightHold = 0.9999999

	// Si le jeu décroche quand même le poisson, le même est renvoyé, au plus
	// noEscapeReturns fois.
	noEscapeReturns = 5
	noEscapeDelay   = fishPushDedupeWindow + fishPushDedupeWindow/5
)

func (s *Server) noEscape() bool {
	return s != nil && s.tunableF(boost.NoEscapeKey, 0) != 0
}

// returnEscapedFishLocked garde un poisson que le jeu vient de décrocher et
// programme son retour. L'appelant détient st.mu.
func (s *Server) returnEscapedFishLocked(uid int64, st *FishState) bool {
	f := st.Pending
	if f == nil || !st.Hooked || st.Resolved || !st.CastActive || !st.InWater ||
		f.EscapeReturns >= noEscapeReturns || !s.noEscape() {
		return false
	}
	f.EscapeReturns++
	st.cancelBiteTimerLocked()
	st.PushSent, st.Hooked = false, false
	if st.pushing == f {
		st.pushing = nil
	}
	s.armPendingTimerLocked(uid, st, noEscapeDelay)
	return true
}

// belugaRange renvoie les limites de poids réglées, en grammes (0 = d'origine).
func (s *Server) belugaRange(key string) (minG, maxG float64) {
	if key != belugaKey {
		return 0, 0
	}
	return s.tunableF(boost.BelugaMinKey, 0) * 1000, s.tunableF(boost.BelugaMaxKey, 0) * 1000
}

// jigLureTypes : leurres souples (3, 8, 9), jigs métalliques (12), têtes jig
// montées (18) et jigs à jupe (19).
var jigLureTypes = map[int64]bool{3: true, 8: true, 9: true, 12: true, 18: true, 19: true}

// applyBelugaJig donne au béluga sa part des touches quand on pêche au jig,
// là où il est présent. Les autres poissons gardent leurs proportions.
func (s *Server) applyBelugaJig(keys []string, wts []float64, c fishRollContext) {
	share := s.tunableF(boost.BelugaJigKey, 0) / 100
	if share <= 0 || c.forcedSpecies != "" || c.runtime == nil || !c.runtime.lureKnown || !jigLureTypes[c.runtime.lure.TypeID] {
		return
	}
	i := slices.Index(keys, belugaKey)
	if i < 0 || wts[i] <= 0 {
		return
	}
	others := 0.0
	for j, w := range wts {
		if j != i && w > 0 {
			others += w
		}
	}
	if others > 0 && share < 1 {
		wts[i] = max(wts[i], others*share/(1-share))
	}
}
