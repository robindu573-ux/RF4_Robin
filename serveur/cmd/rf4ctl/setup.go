package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha1"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"rf4server/internal/boost"
	"rf4server/internal/config"
	"rf4server/internal/gameserver"
	"rf4server/internal/joinconfig"
	"rf4server/internal/seed"
	"rf4server/internal/store"
)

const firstPlayer = "pecheur"

// Les chemins sont relatifs à serveur/, pour que le projet reste déplaçable.
// Seuls les ports du jeu écoutent hors de 127.0.0.1, et le mode réseau filtre
// qui peut les joindre.
const configTemplate = `# Configuration de votre serveur, créée par « rf4 installer ».
# CONTIENT DES SECRETS : ne partagez pas ce fichier (Git l'ignore).
# Modèle d'origine : serveur/config.example.yaml

env: prod
log:
  level: info
  format: text

sqlite:
  path: "../local/data/rf4server.db"
  static_path: "server_data/static.sqlite3"

gateway:
  login_addr: ":443"
  login_compat_addr: ""            # ancien accès non chiffré, coupé
  realtime_addr: ":9341"
  cert_file: "../local/certs/server.crt"
  key_file: "../local/certs/server.key"
  join_config_key_file: "../local/certs/join-config.key"
  userid_map_file: "../local/data/gateway_ip_uids.json"
  advertise_host: "auto"           # renvoie l'adresse par laquelle le joueur est arrivé
  advertise_port: 9341
  region: "CN"
  language: "en"
  server_name: "RF4 Robin"
  login_domain: "api.rf4game.ru"
  obs_addr: "127.0.0.1:9501"
  login_account: "player"          # nom réservé ; sans mot de passe, ce compte par défaut est coupé
  login_password: ""
  player_register_enabled: false   # les comptes se créent avec « rf4 joueur ajouter »
  tunnel:
    addr: "127.0.0.1:9401"
    psk: "%[1]s"

game:
  obs_addr: "127.0.0.1:9502"
  tunnel:
    addr: "127.0.0.1:9401"
    psk: "%[1]s"

admin:
  http_addr: "127.0.0.1:8080"      # console : cette machine uniquement
  obs_addr: "127.0.0.1:9503"
  username: "admin"
  password: "%[2]s"
  jwt_secret: "%[3]s"
`

// randomText tire un secret sans caractères ambigus (0/O, 1/l/I).
func randomText(n int) string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnpqrstuvwxyz23456789"
	out := make([]byte, 0, n)
	buf := make([]byte, 64)
	for len(out) < n {
		rand.Read(buf) // ne renvoie jamais d'erreur (Go 1.24+)
		for _, b := range buf {
			if int(b) < 256-256%len(alphabet) && len(out) < n {
				out = append(out, alphabet[int(b)%len(alphabet)])
			}
		}
	}
	return string(out)
}

func install(p paths) error {
	if _, err := running(p); err == nil {
		return errors.New("le serveur tourne : lancez d'abord stop")
	}
	// Vérifié en premier : une faute dans le fichier ne doit pas laisser une
	// installation à moitié faite.
	r, err := boost.Load(p.rates())
	if err != nil {
		return err
	}
	for _, dir := range []string{"data", "certs", "logs", "run"} {
		if err := os.MkdirAll(filepath.Join(p.local, dir), 0o700); err != nil {
			return err
		}
	}
	if !exists(p.config()) {
		text := fmt.Sprintf(configTemplate, randomText(40), randomText(20), randomText(48))
		if err := os.WriteFile(p.config(), []byte(text), 0o600); err != nil {
			return err
		}
		fmt.Println("Configuration créée, avec des mots de passe aléatoires.")
	}
	if !exists(p.mode()) {
		if err := os.WriteFile(p.mode(), []byte(config.NetworkSolo+"\n"), 0o600); err != nil {
			return err
		}
	}
	cfg, err := config.Load(p.config())
	if err != nil {
		return err
	}
	fresh := !exists(p.db())
	fmt.Println("Préparation de la base de données...")
	ctx := context.Background()
	if _, err := seed.Ensure(ctx, cfg, cfg.SQLite.StaticPath, "", "", quiet{}); err != nil {
		return err
	}
	if _, err := joinconfig.EnsurePrivateKey(cfg.Gateway.JoinConfigKeyFile); err != nil {
		return err
	}
	db, err := openDB(p)
	if err != nil {
		return err
	}
	defer db.Close()
	if fresh {
		if err := boost.Apply(ctx, db, r); err != nil {
			return err
		}
		fmt.Println("Taux de custom_rates.json appliqués.")
	}
	accounts, err := db.ListAccounts(ctx)
	if err != nil {
		return err
	}
	if len(accounts) == 0 {
		pass, err := createPlayer(ctx, db, cfg, firstPlayer)
		if err != nil {
			return err
		}
		if err := writeCredentials(p, cfg, firstPlayer, pass); err != nil {
			return err
		}
	}
	fmt.Printf("\nInstallation prête. Identifiants : %s\n", p.credentials())
	return nil
}

func writeCredentials(p paths, cfg *config.Config, name, pass string) error {
	text := fmt.Sprintf(`IDENTIFIANTS DE VOTRE SERVEUR (ne pas partager)

Console d'administration (sur cette machine)
  Adresse       http://%s
  Utilisateur   %s
  Mot de passe  %s

Compte de jeu
  Utilisateur   %s
  Mot de passe  %s

Ces comptes n'existent que sur ce serveur. N'y mettez jamais votre mot de passe
Steam ou RF4 officiel.
`, cfg.Admin.HTTPAddr, cfg.Admin.Username, cfg.Admin.Password, name, pass)
	text = strings.ReplaceAll(text, "\n", "\r\n") // lisible dans tout Bloc-notes
	return os.WriteFile(p.credentials(), []byte(text), 0o600)
}

// quiet masque le détail de l'import ; seuls les problèmes s'affichent.
type quiet struct{}

func (quiet) Info(string)    {}
func (quiet) Warn(m string)  { fmt.Fprintln(os.Stderr, "Attention :", m) }
func (quiet) Error(m string) { fmt.Fprintln(os.Stderr, "Erreur :", m) }

func openDB(p paths) (*store.DB, error) {
	if !exists(p.db()) {
		return nil, errors.New("base introuvable : lancez d'abord start (ou rf4 installer)")
	}
	return store.Open(p.db())
}

func loadConfig(p paths) (*config.Config, string, error) {
	if !exists(p.config()) {
		return nil, "", errors.New("serveur non installé : lancez d'abord start (ou rf4 installer)")
	}
	cfg, err := config.Load(p.config())
	if err != nil {
		return nil, "", err
	}
	raw, err := os.ReadFile(p.mode())
	if errors.Is(err, os.ErrNotExist) {
		return cfg, config.NetworkSolo, nil // au moindre doute, le plus fermé
	}
	if err != nil {
		return nil, "", err
	}
	mode, err := config.ParseNetworkMode(string(raw))
	return cfg, mode, err
}

// --- Taux ---

func rates(p paths, action string) error {
	r, err := boost.Load(p.rates())
	if err != nil {
		return err
	}
	db, err := openDB(p)
	if err != nil {
		return err
	}
	defer db.Close()
	ctx := context.Background()
	switch action {
	case "", "voir":
	case "appliquer":
		if err := boost.Apply(ctx, db, r); err != nil {
			return err
		}
	case "origine":
		if err := boost.Reset(ctx, db, r); err != nil {
			return err
		}
	default:
		return fmt.Errorf("action inconnue : taux %s (choix : appliquer, origine)", action)
	}
	cur, err := boost.Current(ctx, db, r)
	if err != nil {
		return err
	}
	fmt.Printf("  %-52s %10s %10s %10s\n", "Réglage", "origine", "fichier", "en base")
	differ := 0
	for _, t := range r.Tunables() {
		mark := ""
		if cur[t.Key] != t.Value {
			mark, differ = "  <- différent du fichier", differ+1
		}
		fmt.Printf("  %-52s %10s %10s %10s%s\n", t.Label, boost.Format(t.Default), boost.Format(t.Value), boost.Format(cur[t.Key]), mark)
	}
	warnings, err := boost.Overrides(ctx, db)
	if err != nil {
		return err
	}
	for _, w := range warnings {
		fmt.Println("\nAttention :", w+".")
	}
	switch {
	case action == "appliquer":
		fmt.Println("\nTaux appliqués. Un serveur allumé les utilise dans les 30 secondes, sans redémarrage.")
	case action == "origine":
		fmt.Println("\nValeurs d'origine rétablies. custom_rates.json n'est pas modifié ; apply-rates le réactive.")
	case differ > 0:
		fmt.Printf("\n%d réglage(s) différent(s) du fichier. Pour l'appliquer : apply-rates\n", differ)
	default:
		fmt.Println("\nLe serveur utilise bien custom_rates.json.")
	}
	return nil
}

// gifts sont les cadeaux donnés une seule fois, au démarrage du serveur.
var gifts = []struct {
	account string
	gift    gameserver.Gift
}{
	{firstPlayer, gameserver.Gift{ID: "pecheur-100000-pieces", Coins: 100_000}},
	{firstPlayer, gameserver.Gift{ID: "pecheur-niveau-34", Level: 34}},
	{firstPlayer, gameserver.Gift{ID: "pecheur-competences-100", Skills: true}},
}

// catchUp met la base à niveau avant le démarrage : taux modifiés dans le
// fichier, puis cadeaux pas encore reçus.
func catchUp(p paths) error {
	db, err := openDB(p)
	if err != nil {
		return err
	}
	defer db.Close()
	ctx := context.Background()
	// Une faute dans le fichier ne doit pas empêcher de jouer : la base garde
	// les derniers taux valables.
	if r, err := boost.Load(p.rates()); err != nil {
		fmt.Fprintln(os.Stderr, "Attention, taux inchangés :", err)
	} else if done, err := boost.ApplyIfChanged(ctx, db, r); err != nil {
		return err
	} else if done {
		fmt.Println("Nouveaux taux de custom_rates.json appliqués.")
	}
	accounts, err := db.ListAccounts(ctx)
	if err != nil {
		return err
	}
	for _, g := range gifts {
		for _, a := range accounts {
			if a.Username != g.account {
				continue
			}
			given, err := gameserver.GrantOnce(ctx, db, a.Userid, g.gift)
			if err != nil {
				return err
			}
			if given && g.gift.Coins > 0 {
				fmt.Printf("%d pièces ajoutées au joueur %s.\n", g.gift.Coins, a.Username)
			}
			if given && g.gift.Skills {
				fmt.Printf("Toutes les compétences de %s sont à 100 %%.\n", a.Username)
			}
			if given && g.gift.Level > a.ProfileLevel {
				fmt.Printf("%s passe au niveau %d.\n", a.Username, g.gift.Level)
			}
		}
	}
	return nil
}

// --- Joueurs ---

var playerName = regexp.MustCompile(`^[A-Za-z0-9_]{3,20}$`)

// Le format SHA-1 est imposé par le jeu, qui n'envoie que cette empreinte.
func passwordHash(pass string) string { return fmt.Sprintf("%x", sha1.Sum([]byte(pass))) }

func createPlayer(ctx context.Context, db *store.DB, cfg *config.Config, name string) (string, error) {
	if !playerName.MatchString(name) {
		return "", errors.New("nom invalide : 3 à 20 lettres sans accent, chiffres ou _")
	}
	if strings.EqualFold(name, cfg.Gateway.LoginAccount) {
		return "", fmt.Errorf("le nom %q est réservé", name)
	}
	pass := randomText(12)
	_, err := db.CreateAccount(ctx, store.AccountInput{Username: name, PasswordSHA1: passwordHash(pass), CreatedBy: "rf4ctl"}, cfg.Gateway.UseridStart)
	if errors.Is(err, store.ErrAccountExists) {
		return "", fmt.Errorf("le compte %q existe déjà", name)
	}
	return pass, err
}

func player(p paths, action, name string) error {
	cfg, _, err := loadConfig(p)
	if err != nil {
		return err
	}
	db, err := openDB(p)
	if err != nil {
		return err
	}
	defer db.Close()
	ctx := context.Background()
	accounts, err := db.ListAccounts(ctx)
	if err != nil {
		return err
	}
	switch action {
	case "ajouter":
		pass, err := createPlayer(ctx, db, cfg, name)
		if err != nil {
			return err
		}
		fmt.Printf("Compte créé.\n  Utilisateur   %s\n  Mot de passe  %s\nNotez-le : il ne sera plus affiché.\n", name, pass)
		return nil
	case "motdepasse":
		for _, a := range accounts {
			if strings.EqualFold(a.Username, name) {
				pass := randomText(12)
				hash := passwordHash(pass)
				if _, err := db.UpdateAccount(ctx, a.Userid, store.AccountUpdate{PasswordSHA1: &hash}, "rf4ctl"); err != nil {
					return err
				}
				fmt.Printf("Nouveau mot de passe de %s : %s\nNotez-le : il ne sera plus affiché.\n", a.Username, pass)
				return nil
			}
		}
		return fmt.Errorf("aucun compte nommé %q", name)
	case "liste", "":
		for _, a := range accounts {
			fmt.Printf("  %-20s niveau %-3d %s\n", a.Username, a.ProfileLevel, a.Status)
		}
		return nil
	}
	return fmt.Errorf("action inconnue : joueur %s (choix : ajouter, motdepasse, liste)", action)
}

// --- Réseau ---

var modeText = map[string]string{
	config.NetworkSolo:         "cette machine uniquement",
	config.NetworkLAN:          "cette machine et votre réseau local (box, Wi-Fi)",
	config.NetworkTailscale:    "cette machine et votre réseau Tailscale",
	config.NetworkLANTailscale: "cette machine, votre réseau local et votre réseau Tailscale",
}

func network(p paths, raw string) error {
	_, mode, err := loadConfig(p)
	if err != nil {
		return err
	}
	if raw == "" {
		fmt.Printf("Mode réseau : %s (%s)\n", mode, modeText[mode])
		return nil
	}
	if mode, err = config.ParseNetworkMode(raw); err != nil {
		return err
	}
	if err := os.WriteFile(p.mode(), []byte(mode+"\n"), 0o600); err != nil {
		return err
	}
	fmt.Printf("Mode réseau : %s (%s)\n", mode, modeText[mode])
	if _, err := running(p); err == nil {
		fmt.Println("Le serveur tourne encore avec l'ancien mode : lancez stop puis start.")
	}
	return nil
}

func invitation(p paths) error {
	cfg, mode, err := loadConfig(p)
	if err != nil {
		return err
	}
	key, err := joinconfig.EnsurePrivateKey(cfg.Gateway.JoinConfigKeyFile)
	if err != nil {
		return err
	}
	public := joinconfig.EncodePublicKey(key.Public().(ed25519.PublicKey))
	_, port, err := net.SplitHostPort(cfg.Gateway.LoginAddr)
	if err != nil {
		return err
	}
	fmt.Printf("Mode réseau : %s (%s)\n", mode, modeText[mode])
	ips := config.LocalLANIPs()
	if len(ips) == 0 {
		return errors.New("aucune adresse de réseau privé sur cette machine : connectez le Wi-Fi, le câble ou Tailscale")
	}
	for _, ip := range ips {
		who := "vous seulement, depuis cette machine"
		tailscale := config.IsTailscaleIP(ip)
		switch {
		case tailscale && strings.Contains(mode, config.NetworkTailscale):
			who = "vous et vos amis sur Tailscale"
		case !tailscale && !config.IsVirtualLANIP(ip) && (mode == config.NetworkLAN || mode == config.NetworkLANTailscale):
			who = "vous et les machines du réseau local"
		}
		title("Pour " + who)
		fmt.Printf("%s|%s\n", net.JoinHostPort(ip.String(), port), public)
	}
	fmt.Println("\nVos amis collent la ligne dans RF4 Hub, « Rejoindre un ami ». Elle ne contient aucun mot de passe.")
	fmt.Println("Sur ce PC, RF4 Hub la refuse tant que le serveur tourne : lancez plutôt « jouer ».")
	return nil
}
