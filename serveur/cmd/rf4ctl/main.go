// rf4ctl pilote le serveur local : installation, démarrage, arrêt, sauvegarde,
// taux, réseau et comptes. Tout ce qui est propre à cette machine (base, mots de
// passe, certificats, journaux) vit dans local/, à la racine du projet.
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const usage = `Utilisation : rf4 <commande>

  installer                 prépare local/ (base, mots de passe, taux) ; sans danger si déjà fait
  demarrer                  lance le serveur et la console d'administration
  arreter                   arrêt propre
  jouer [compte]            lance le jeu sur ce serveur, depuis ce PC (avec RF4 Hub)
  affichage essai           montre 15 s l'affichage de pêche (touche, poisson, endurance)
  statut                    état du serveur, adresses, mode réseau

  taux                      compare custom_rates.json à ce que le serveur utilise
  taux appliquer            applique custom_rates.json (serveur allumé ou éteint)
  taux origine              revient aux valeurs d'origine

  sauvegarder               copie la base des joueurs dans backups/joueurs/
  restaurer <fichier>       remet une sauvegarde en place (serveur éteint)

  joueur ajouter <nom>      crée un compte et affiche son mot de passe
  joueur motdepasse <nom>   donne un nouveau mot de passe à un compte
  joueur liste              liste les comptes

  reseau [mode]             affiche ou change qui peut se connecter :
                            solo, lan, tailscale, lan+tailscale
  invitation                affiche les invitations à donner à RF4 Hub
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "\nERREUR :", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		fmt.Print(usage)
		return nil
	}
	p, err := findPaths()
	if err != nil {
		return err
	}
	// Le serveur d'origine cherche ses données dans server_data/, relatif au
	// dossier courant.
	if err := os.Chdir(p.server); err != nil {
		return err
	}
	cmd, rest := args[0], args[1:]
	arg := func(i int) string {
		if i < len(rest) {
			return rest[i]
		}
		return ""
	}
	switch cmd {
	case "installer":
		return install(p)
	case "demarrer":
		return start(p)
	case "servir": // interne : processus lancé par « demarrer »
		return serve(p)
	case "arreter":
		return stop(p)
	case "jouer":
		return play(p, arg(0))
	case "affichage": // lancé par « jouer »
		return hud(p, arg(0))
	case "statut":
		return status(p)
	case "sauvegarder":
		_, err := backup(p, "joueurs")
		return err
	case "restaurer":
		if arg(0) == "" {
			return errors.New("indiquez le fichier à restaurer (voir backups/joueurs/)")
		}
		return restore(p, p.fromCaller(arg(0)))
	case "taux":
		return rates(p, arg(0))
	case "joueur":
		return player(p, arg(0), arg(1))
	case "reseau":
		return network(p, arg(0))
	case "invitation":
		return invitation(p)
	case "aide", "-h", "--help", "help":
		fmt.Print(usage)
		return nil
	}
	fmt.Print(usage)
	return fmt.Errorf("commande inconnue : %s", cmd)
}

// paths regroupe les emplacements du projet.
type paths struct {
	root, server, local, caller string
}

func (p paths) config() string      { return filepath.Join(p.local, "config.yaml") }
func (p paths) db() string          { return filepath.Join(p.local, "data", "rf4server.db") }
func (p paths) credentials() string { return filepath.Join(p.local, "IDENTIFIANTS.txt") }
func (p paths) rates() string       { return filepath.Join(p.root, "custom_rates.json") }
func (p paths) log() string         { return filepath.Join(p.local, "logs", "serveur.log") }
func (p paths) mode() string        { return filepath.Join(p.local, "reseau.txt") }
func (p paths) state() string       { return filepath.Join(p.local, "run", "serveur.json") }

func (p paths) fromCaller(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(p.caller, path)
}

// findPaths remonte depuis l'exécutable (local/bin/) jusqu'au projet.
func findPaths() (paths, error) {
	caller, err := os.Getwd()
	if err != nil {
		return paths{}, err
	}
	exe, err := os.Executable()
	if err != nil {
		return paths{}, err
	}
	for _, from := range []string{filepath.Dir(exe), caller} {
		for dir := from; ; dir = filepath.Dir(dir) {
			server := filepath.Join(dir, "serveur")
			if exists(filepath.Join(server, "server_data", "static.sqlite3")) && exists(filepath.Join(dir, "custom_rates.json")) {
				return paths{root: dir, server: server, local: filepath.Join(dir, "local"), caller: caller}, nil
			}
			if filepath.Dir(dir) == dir {
				break
			}
		}
	}
	return paths{}, errors.New("dossier du projet introuvable : il doit contenir serveur/ et custom_rates.json")
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func title(s string) { fmt.Printf("\n%s\n%s\n", s, strings.Repeat("-", len([]rune(s)))) }
