package gameserver

import (
	"context"
	"math"
	"strconv"
	"strings"

	"rf4server/internal/boost"
	"rf4server/internal/store"
)

const (
	boostScaleMin = 0.01
	boostScaleMax = 100
)

// boostScaleOr1 écarte les valeurs absurdes : mieux vaut le prix d'origine
// qu'un prix nul, négatif ou infini.
func boostScaleOr1(v float64) float64 {
	if math.IsNaN(v) || v < boostScaleMin || v > boostScaleMax {
		return 1
	}
	return v
}

func (s *Server) boostScale(key string) float64 {
	return boostScaleOr1(s.tunableF(key, 1))
}

// boostCents applique un multiplicateur à un montant en centimes, sans descendre
// sous 1 centime.
func boostCents(cents int64, scale float64) int64 {
	if scale == 1 || cents <= 0 {
		return cents
	}
	return int64(math.Max(1, math.Round(float64(cents)*scale)))
}

// boostedMarketPrice est le prix de vente réel d'un poisson. La cotation (20/1) et
// la vente (20/2) passent toutes deux par ici : le prix affiché est le prix payé.
//
// scale doit être lu avant d'ouvrir une transaction : la base n'a qu'une seule
// connexion, et relire les réglages pendant la transaction bloquerait le serveur.
func boostedMarketPrice(e *store.KeepnetEntry, now float64, mapKey string, scale float64) int64 {
	return boostCents(marketPriceCentsForMap(e, now, mapKey), scale)
}

// catchWear est la perte de durabilité d'une pièce à chaque capture.
func (s *Server) catchWear(key string) float64 {
	return wearPerCatch[key] * s.boostScaleOrZero(boost.CatchWearKey)
}

// boostScaleOrZero accepte aussi 0, qui coupe complètement l'effet.
func (s *Server) boostScaleOrZero(key string) float64 {
	v := s.tunableF(key, 1)
	if v == 0 {
		return 0
	}
	return boostScaleOr1(v)
}

// cafeBoostVersionStep sépare les commandes créées sous des multiplicateurs
// différents. Les commandes sont enregistrées avec leur prime, sous une clé qui
// contient pricing_version : sans ce décalage, celles déjà créées garderaient
// l'ancienne prime. Le pas dépasse les plages d'origine (500 000+ et 1 000 000+).
const cafeBoostVersionStep int64 = 1_000_000_000

// applyCafeBoost multiplie les primes des commandes intégrées. La base est lue
// directement pour que le jeu et la console d'administration affichent la même
// prime. Les primes saisies à la main dans la console ne passent pas par ici.
func applyCafeBoost(ctx context.Context, db *store.DB, rows []store.CafeOrderTemplate) []store.CafeOrderTemplate {
	raw, ok, err := db.TunableGet(ctx, boost.CafeKey)
	if err != nil || !ok {
		return rows
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil {
		return rows
	}
	scale := boostScaleOr1(v)
	if scale == 1 {
		return rows
	}
	for i := range rows {
		rows[i].RewardCents = boostCents(rows[i].RewardCents, scale)
		rows[i].PricingVersion += cafeBoostVersionStep * int64(math.Round(scale*100))
	}
	return rows
}
