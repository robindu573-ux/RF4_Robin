# Fichiers d'origine

Copies exactes, prises avant toute modification, des fichiers changés dans `serveur/`.

- Source : https://github.com/OpenFisherCommunity/rf4_server_simulator (licence MIT)
- Commit : `e1814dcafac156b2c793fd5f10a330f7203aaf52`

| Fichier | Changement |
|---|---|
| `internal/gameserver/econ_market.go` | prix du marché et coût des réparations multipliés |
| `internal/gameserver/cafe_pricing.go` | primes du café multipliées |
| `internal/gameserver/catch_settlement.go`, `progress_ops.go` | usure par capture multipliée |
| `internal/gameserver/reel_fight_wear.go`, `bait_consumption.go` | usure du frein et des leurres souples |
| `internal/gameserver/skills_ops.go`, `baitdig.go` | gain de compétence en fabrication et en récolte |
| `internal/store/item_catalog.go`, `shop_catalog.go`, `shop_augment_rod_test.go` | matériel renforcé et ses prix |
| `internal/gameserver/materialize.go`, `items.go`, `item_repair.go`, `reel_*.go` | frein, moteur et corps des moulinets renforcés |
| `internal/gameserver/fishing.go`, `fishing_roll_cache.go`, `fish_hunt.go`, `handlers_game.go` | mesures du combat pour l'affichage, décrochage impossible, poids et touches du béluga |
| `internal/config/netguard.go` | filtre des connexions selon le mode réseau |
| `config.example.yaml` | inchangé, gardé comme référence |

Fichiers ajoutés : `internal/boost/`, `internal/gameserver/boost_*.go`, `hud.go` et `gift.go` (même dossier), `internal/store/custom_items.go`, `internal/config/peerpolicy*.go`, `cmd/rf4ctl/`.

**Pour retrouver l'économie d'origine, `rf4 taux origine` suffit.** Pour rétablir aussi le code : arrêtez le serveur, copiez `internal/` d'ici par-dessus `serveur/internal/`, puis lancez `rf4 compiler`. Attention : le mode réseau n'a alors plus d'effet, et toute machine de vos réseaux privés peut atteindre les ports du jeu.
