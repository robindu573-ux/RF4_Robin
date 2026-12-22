package store

import (
	"encoding/json"
	"math"
)

// Matériel du « Mode Boosté / Fun ».
//
// Le jeu lit les noms, les images et le niveau requis dans ses propres fichiers :
// un objet inédit y serait inconnu. On renforce donc des modèles existants. La
// résistance et le frein, eux, viennent du serveur avec chaque exemplaire.

// CustomItem décrit un modèle renforcé. Un champ à zéro garde la valeur d'origine.
type CustomItem struct {
	RodKg   float64 // résistance de la canne
	DragKg  float64 // frein du moulinet, avec ses pièces d'usine
	BodyKg  float64 // résistance du corps du moulinet
	MotorKg float64 // puissance du moteur électrique
	Silver  int64   // prix en boutique, en centimes de pièce
}

const (
	reelWasherAttr = "mlfjkaoicdn"
	reelMotorAttr  = "dfjpnambjcj"
	washerDragAttr = "omghfmdfjpc"
	motorPowerAttr = "afmboidbbaj"
	rodLoadAttr    = "kngaaefkpka"

	customReelWasher = "reef_fb_cnvEG84"
	customReelMotor  = "rengine_2"
)

var customItems = map[string]CustomItem{
	// Ultima CST-M100HH, 142 kg à l'origine.
	"cast_10163_M100HH": {RodKg: 200, Silver: 1_000_00},
	// Electro Raptor 40 Emperor, dans le rôle du « 50 » (frein d'origine : 38,1 kg).
	"elcon_6001": {DragKg: 50, BodyKg: 540, MotorKg: 60, Silver: 40_000_00},
	// Electro Raptor 40 Gold, dans le rôle du « 60 ».
	"elcon_6002": {DragKg: 60, BodyKg: 650, MotorKg: 75, Silver: 50_000_00},
}

// CustomItemFor renvoie le modèle renforcé portant cet identifiant.
func CustomItemFor(itemID string) (CustomItem, bool) {
	c, ok := customItems[itemID]
	return c, ok
}

// CustomReelDragKg donne le frein du disque d'usine monté sur un moulinet
// renforcé. Le même disque équipe les Electro Raptor ordinaires, qui ne doivent
// pas changer : le moulinet hôte décide.
func CustomReelDragKg(reelID, washerID string) (float64, bool) {
	c := customItems[reelID]
	return c.DragKg, c.DragKg > 0 && washerID == customReelWasher
}

// CustomReelMotorKg fait de même pour le moteur.
func CustomReelMotorKg(reelID, motorID string) (float64, bool) {
	c := customItems[reelID]
	return c.MotorKg, c.MotorKg > 0 && motorID == customReelMotor
}

// strengthen reporte les valeurs renforcées dans une définition lue en base.
func (c CustomItem) strengthen(def *ItemDef) error {
	var attrs map[string]json.RawMessage
	if err := json.Unmarshal([]byte(def.AttrsJSON), &attrs); err != nil {
		return err
	}
	bits := func(kg float64) json.RawMessage { // les nombres à virgule y sont codés en IEEE 754
		raw, _ := json.Marshal(math.Float32bits(float32(kg)))
		return raw
	}
	part := func(slot, attr string, kg float64) error {
		if kg <= 0 {
			return nil
		}
		var cfg map[string]json.RawMessage
		if err := json.Unmarshal(attrs[slot], &cfg); err != nil {
			return err
		}
		cfg[attr] = bits(kg)
		raw, err := json.Marshal(cfg)
		attrs[slot] = raw
		return err
	}
	if c.RodKg > 0 {
		attrs[rodLoadAttr] = bits(c.RodKg)
	}
	if err := part(reelWasherAttr, washerDragAttr, c.DragKg); err != nil {
		return err
	}
	if err := part(reelMotorAttr, motorPowerAttr, c.MotorKg); err != nil {
		return err
	}
	raw, err := json.Marshal(attrs)
	if err != nil {
		return err
	}
	def.AttrsJSON = string(raw)
	return nil
}

// priceCustomItems impose le prix des modèles renforcés. Un prix saisi dans la
// console s'applique après et garde donc la priorité.
func priceCustomItems(shelf []*ShopPrice) {
	for _, row := range shelf {
		if row == nil {
			continue
		}
		if c, ok := customItems[row.ItemID]; ok {
			row.Silver, row.Gold = c.Silver, 0
		}
	}
}
