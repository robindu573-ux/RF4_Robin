# Fichiers d'origine

Copies exactes, prises avant toute modification, des six fichiers changés dans `serveur/`.

- Source : https://github.com/OpenFisherCommunity/rf4_server_simulator (licence MIT)
- Commit : `e1814dcafac156b2c793fd5f10a330f7203aaf52`

| Fichier | Changement |
|---|---|
| `internal/gameserver/econ_market.go` | prix du marché et coût des réparations multipliés |
| `internal/gameserver/cafe_pricing.go` | primes du café multipliées |
| `internal/gameserver/catch_settlement.go`, `progress_ops.go` | usure par capture multipliée |
| `internal/config/netguard.go` | filtre des connexions selon le mode réseau |
| `config.example.yaml` | inchangé, gardé comme référence |

Fichiers ajoutés : `internal/boost/`, `internal/gameserver/boost_rates*.go`, `internal/config/peerpolicy*.go`, `cmd/rf4ctl/`.

**Pour retrouver l'économie d'origine, `rf4 taux origine` suffit.** Pour rétablir aussi le code : arrêtez le serveur, copiez `internal/` d'ici par-dessus `serveur/internal/`, puis lancez `rf4 compiler`. Attention : le mode réseau n'a alors plus d'effet, et toute machine de vos réseaux privés peut atteindre les ports du jeu.
