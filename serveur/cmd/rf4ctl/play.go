package main

import (
	"bufio"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"time"

	"rf4server/internal/config"
	"rf4server/internal/joinconfig"
)

// « jouer » lance le jeu sur ce serveur depuis la même machine.
//
// RF4 Hub refuse « Rejoindre un ami » dès qu'un programme occupe les ports du
// jeu sur le PC, ce qui est toujours le cas quand le serveur y tourne. On parle
// donc directement à son composant de connexion (join.exe), avec le protocole
// que RF4 Hub utilise lui-même : une ligne JSON en entrée, des états en sortie.

// playSettings est local/jouer.json, modifiable à la main.
type playSettings struct {
	Join   string `json:"composant_rf4_hub"`
	Game   string `json:"jeu"`
	Region string `json:"region"`
	HUD    string `json:"affichage"` // position, ou « non »
	Sound  bool   `json:"affichage_son"`
}

func (p paths) play() string    { return filepath.Join(p.local, "jouer.json") }
func (p paths) session() string { return filepath.Join(p.local, "run", "session-officielle.json") }

func play(p paths, account string) error {
	if runtime.GOOS != "windows" {
		return errors.New("le jeu ne se lance que sous Windows")
	}
	if gameRunning() {
		return errors.New("RF4 est déjà ouvert : fermez-le d'abord, y compris le jeu officiel")
	}
	// Une partie précédente a pu être coupée avant la remise en place.
	if err := restoreSession(p); err != nil {
		return err
	}
	set, err := findGame(p)
	if err != nil {
		return err
	}
	if err := checkGame(set); err != nil {
		return err
	}
	if i, err := running(p); err != nil || !i.Ready {
		if err := start(p); err != nil {
			return err
		}
	}
	server, key, err := ownInvitation(p)
	if err != nil {
		return err
	}
	name, password := firstPlayer, ""
	if account != "" {
		name = account
	}
	if name == firstPlayer {
		password = savedPassword(p)
	}
	title("Lancement du jeu")
	fmt.Printf("  Jeu       %s\n  Compte    %s\n  Région    %s (modifiable dans %s)\n\n", set.Game, name, set.Region, p.play())
	for {
		if password == "" {
			fmt.Printf("Mot de passe de %s sur CE serveur (jamais celui de Steam ou du RF4 officiel) : ", name)
			line, err := stdin.ReadString('\n')
			if password = strings.TrimSpace(line); password == "" {
				return errors.Join(errors.New("aucun mot de passe donné"), err)
			}
		}
		err := playOnce(p, set, server, key, name, password)
		if !errors.Is(err, errDenied) {
			return err
		}
		fmt.Println("Mot de passe refusé.")
		password = ""
	}
}

var stdin = bufio.NewReader(os.Stdin)

var errDenied = errors.New("mot de passe refusé")

func playOnce(p paths, set playSettings, server, key, name, password string) error {
	if err := saveSession(p, set.Region); err != nil {
		return err
	}
	cmd := exec.Command(set.Join, "--hub-session", "--server", server, "--config-key", key, "--region", set.Region)
	cmd.Dir = filepath.Dir(set.Join)
	for _, e := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(e), "RF4_") {
			cmd.Env = append(cmd.Env, e)
		}
	}
	cmd.Env = append(cmd.Env, "RF4_HUB_MANAGED=1", "RF4_HUB_SURFACE=lan")
	detach(cmd) // fermer cette fenêtre ne doit pas couper le jeu
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return errors.Join(fmt.Errorf("impossible de lancer %s : %w", set.Join, err), restoreSession(p))
	}
	status, talkErr := talk(bufio.NewScanner(out), func() error {
		return json.NewEncoder(in).Encode(map[string]string{"World": "", "Server": server, "Key": key,
			"Game": set.Game, "Account": name, "Password": password, "Ticket": ""})
	})
	if status == "started" {
		signal.Ignore(os.Interrupt, syscall.SIGTERM)
		if exe, err := os.Executable(); err == nil {
			defer startHUD(set, exe, p.server, name)()
		}
		fmt.Println("\nLe jeu est lancé. Laissez cette fenêtre ouverte : elle remet votre session")
		fmt.Println("officielle en place quand vous quittez le jeu. Bonne pêche !")
	} else {
		in.Close() // demande l'annulation si le composant attend encore
	}
	waitErr := cmd.Wait()
	restoreErr := restoreSession(p)
	switch {
	case status == "started":
		if waitErr != nil {
			restoreErr = errors.Join(restoreErr, errors.New("la connexion d'origine n'a pas été remise en place : voir « Après la partie » dans GUIDE_SERVEUR.md avant de lancer le RF4 officiel"))
		}
		if restoreErr == nil {
			fmt.Println("\nJeu fermé, connexion et session officielles remises en place.")
		}
		return restoreErr
	case talkErr != nil:
		return errors.Join(talkErr, restoreErr)
	case status == "denied" || status == "credentials":
		return errors.Join(errDenied, restoreErr)
	}
	msg, ok := joinErrors[status]
	if !ok {
		msg = "réponse inattendue de RF4 Hub"
	}
	return errors.Join(fmt.Errorf("%s (code : %s)", msg, status), restoreErr)
}

// talk suit l'échange jusqu'au lancement ou à l'échec, et renvoie le dernier état.
func talk(out *bufio.Scanner, send func() error) (string, error) {
	for out.Scan() {
		status, ok := strings.CutPrefix(strings.TrimSpace(out.Text()), "RF4HUB/1 ")
		if !ok {
			return "", errors.New("version de RF4 Hub incompatible : utilisez la v0.4.7")
		}
		switch status {
		case "ready":
			if err := send(); err != nil {
				return "", err
			}
		case "identity":
			fmt.Println("Vérification du serveur...")
		case "auth":
			fmt.Println("Connexion du compte...")
		case "connection":
			fmt.Println("Préparation de la connexion : acceptez les demandes de Windows (RF4 Hub / join.exe).")
		default:
			return status, nil
		}
	}
	return "", errors.New("le composant de RF4 Hub s'est arrêté sans réponse ; vérifiez que l'antivirus ne le bloque pas")
}

var joinErrors = map[string]string{
	"busy":               "RF4 ou une autre connexion RF4 Hub est déjà ouvert : fermez-le et réessayez",
	"game":               "RF4 Hub refuse ce dossier de jeu : vérifiez rf4_x64.exe, et que steam_api64.dll est absent de la copie",
	"identityFailed":     "le serveur n'a pas pu être vérifié : lancez stop puis start et réessayez",
	"gateway":            "le serveur ne répond pas à la connexion : voir local/logs/serveur.log",
	"disabled":           "ce compte est désactivé dans la console",
	"canceled":           "lancement annulé",
	"lowIntegrity":       "Windows bride RF4 Hub : décompressez-le dans un dossier normal",
	"configWriteFailed":  "RF4 Hub ne peut pas écrire dans son dossier",
	"certificateInvalid": "certificat du serveur inutilisable : vérifiez l'heure du PC",
	"certificateFailed":  "le certificat n'a pas été installé : acceptez la demande de Windows",
	"hostsConflict":      "le fichier hosts contient déjà une adresse RF4 : voir « Après la partie » dans GUIDE_SERVEUR.md",
	"hostsFailed":        "le fichier hosts n'a pas été modifié : acceptez la demande de Windows, ou vérifiez l'antivirus",
	"dllFailed":          "GameAssembly.dll n'est pas l'original : refaites la copie du jeu",
	"modsFailed":         "RF4 Hub n'a pas pu préparer le dossier du jeu",
	"proxyFailed":        "le port 443 est pris par un autre programme",
	"sessionWriteFailed": "Session.dat n'a pas pu être écrit dans AppData",
	"processFailed":      "Windows n'a pas pu lancer rf4_x64.exe",
	"earlyExit":          "le jeu s'est fermé tout de suite après son lancement",
	"launchFailed":       "le lancement a échoué",
	"expired":            "la session a expiré : réessayez",
	"restoreFailed":      "la connexion précédente n'a pas pu être nettoyée : acceptez la demande de Windows et réessayez",
}

// --- Jeu et composant ---

func loadPlay(p paths) (playSettings, error) {
	set := playSettings{Region: "FR", HUD: "haut", Sound: true}
	if raw, err := os.ReadFile(p.play()); err == nil {
		if err := json.Unmarshal(raw, &set); err != nil {
			return set, fmt.Errorf("%s est illisible (supprimez-le pour repartir de zéro) : %w", p.play(), err)
		}
	}
	if err := checkHUD(&set); err != nil {
		return set, fmt.Errorf("%s : %w", p.play(), err)
	}
	return set, nil
}

func findGame(p paths) (playSettings, error) {
	set, err := loadPlay(p)
	if err != nil {
		return set, err
	}
	set.Region = strings.ToUpper(strings.TrimSpace(set.Region))
	if !regexp.MustCompile(`^(GL|RU|DE|EN|CN|FR|PL|US|JP|KR|ES|IT|ID)$`).MatchString(set.Region) {
		return set, fmt.Errorf("%s : région « %s » inconnue (FR, EN, RU, DE, PL, ES, IT, CN...)", p.play(), set.Region)
	}
	if !exists(set.Join) || !exists(set.Game) {
		fmt.Println("Recherche du jeu et de RF4 Hub à côté du serveur...")
		// Le dossier du ZIP est souvent en double : on cherche deux niveaux au-dessus.
		for dir, i := filepath.Dir(p.root), 0; i < 2 && filepath.Dir(dir) != dir; dir, i = filepath.Dir(dir), i+1 {
			search(dir, p.root, &set)
		}
	}
	for _, want := range []struct {
		path        *string
		file, label string
	}{{&set.Game, "rf4_x64.exe", "votre COPIE du jeu"}, {&set.Join, "RF4Hub.exe", "RF4 Hub"}} {
		if exists(*want.path) {
			continue
		}
		fmt.Printf("\nDossier de %s (celui qui contient %s) : ", want.label, want.file)
		line, _ := stdin.ReadString('\n')
		dir := strings.Trim(strings.TrimSpace(line), `"`)
		if dir == "" || !exists(filepath.Join(dir, want.file)) {
			return set, fmt.Errorf("%s introuvable dans « %s »", want.file, dir)
		}
		*want.path = filepath.Join(dir, want.file)
		if want.path == &set.Join {
			*want.path = filepath.Join(dir, "compatibility", "bin", "join.exe")
		}
	}
	raw, err := json.MarshalIndent(set, "", "  ")
	if err != nil {
		return set, err
	}
	return set, os.WriteFile(p.play(), append(raw, '\n'), 0o600)
}

// search complète set avec ce qui se trouve sous dir, à 4 niveaux au plus.
func search(dir, skip string, set *playSettings) {
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return fs.SkipDir
		}
		if d.IsDir() {
			rel, _ := filepath.Rel(dir, path)
			name := strings.ToLower(d.Name())
			if path == skip || strings.Count(rel, string(filepath.Separator)) >= 4 || name == "library" || name == "steamapps" {
				return fs.SkipDir
			}
			return nil
		}
		switch strings.ToLower(d.Name()) {
		case "rf4_x64.exe":
			if !exists(set.Game) {
				set.Game = path
			}
		case "rf4hub.exe":
			if join := filepath.Join(filepath.Dir(path), "compatibility", "bin", "join.exe"); !exists(set.Join) && exists(join) {
				set.Join = join
			}
		}
		return nil
	})
}

// checkGame reprend les contrôles de RF4 Hub : composant intact, copie hors de
// Steam, et version autonome 4.0.25034 déclarée par package.conf.
func checkGame(set playSettings) error {
	if strings.Contains(strings.ToLower(filepath.ToSlash(set.Game)), "/steamapps/") {
		return errors.New("ce jeu est dans le dossier de Steam : utilisez une copie")
	}
	dir := filepath.Dir(set.Game)
	if exists(filepath.Join(dir, "steam_api64.dll")) {
		return fmt.Errorf("supprimez steam_api64.dll dans la copie du jeu (%s), jamais dans le dossier de Steam", dir)
	}
	hub := filepath.Dir(filepath.Dir(filepath.Dir(set.Join)))
	var manifest struct {
		Protocol int    `json:"session_protocol"`
		SHA      string `json:"session_sha256"`
	}
	if err := readJSON(filepath.Join(hub, "compatibility", "rf4hub-compatibility.json"), &manifest); err != nil {
		return fmt.Errorf("RF4 Hub incomplet, décompressez-le à nouveau : %w", err)
	}
	if sum, err := sha(set.Join); err != nil || manifest.Protocol != 1 || !strings.EqualFold(sum, manifest.SHA) {
		return errors.Join(errors.New("le composant join.exe de RF4 Hub est modifié ou d'une version incompatible (attendu : v0.4.7)"), err)
	}
	var ref struct {
		Files []struct{ Path, SHA256 string } `json:"files"`
	}
	if err := readJSON(filepath.Join(hub, "catalog", "clients", "standalone-win64", "4.0.25034-cn.json"), &ref); err != nil {
		return fmt.Errorf("RF4 Hub incomplet, décompressez-le à nouveau : %w", err)
	}
	for _, f := range ref.Files {
		if f.Path != "package.conf" && f.Path != "rf4_x64.exe" {
			continue
		}
		if sum, err := sha(filepath.Join(dir, f.Path)); err != nil || !strings.EqualFold(sum, f.SHA256) {
			return errors.Join(fmt.Errorf("%s ne correspond pas à la version autonome 4.0.25034 demandée par RF4 Hub", f.Path), err)
		}
	}
	return nil
}

func readJSON(path string, v any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(strings.TrimPrefix(string(raw), "\ufeff")), v)
}

func sha(path string) (string, error) {
	raw, err := os.ReadFile(path)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), err
}

func gameRunning() bool {
	out, err := exec.Command("tasklist", "/FI", "IMAGENAME eq rf4_x64.exe", "/NH").Output()
	return err == nil && strings.Contains(strings.ToLower(string(out)), "rf4_x64.exe")
}

// --- Compte et adresse ---

// ownInvitation donne une adresse de cette machine : join.exe refuse 127.0.0.1.
func ownInvitation(p paths) (server, key string, err error) {
	cfg, _, err := loadConfig(p)
	if err != nil {
		return "", "", err
	}
	private, err := joinconfig.EnsurePrivateKey(cfg.Gateway.JoinConfigKeyFile)
	if err != nil {
		return "", "", err
	}
	_, port, err := net.SplitHostPort(cfg.Gateway.LoginAddr)
	if err != nil {
		return "", "", err
	}
	ips := config.LocalLANIPs()
	if len(ips) == 0 {
		return "", "", errors.New("ce PC n'a pas d'adresse réseau : connectez-le à votre box, même sans Internet")
	}
	return net.JoinHostPort(ips[0].String(), port), joinconfig.EncodePublicKey(private.Public().(ed25519.PublicKey)), nil
}

// savedPassword relit le compte de jeu dans IDENTIFIANTS.txt.
func savedPassword(p paths) string {
	raw, err := os.ReadFile(p.credentials())
	if err != nil {
		return ""
	}
	_, account, ok := strings.Cut(string(raw), "Compte de jeu")
	m := regexp.MustCompile(`Utilisateur\s+` + firstPlayer + `\s+Mot de passe[ \t]+(\S+)`).FindStringSubmatch(account)
	if !ok || m == nil {
		return ""
	}
	return m[1]
}

// --- Session officielle ---

// sessionBackup garde le Session.dat officiel pendant la partie : hors région CN,
// le jeu local utilise le même fichier que la version Steam.
type sessionBackup struct {
	Path    string
	Existed bool
	Data    []byte
}

func saveSession(p paths, region string) error {
	folder := "RussianFishing4Steam"
	if region == "CN" {
		folder = "RussianFishing4CN"
	}
	appData := os.Getenv("APPDATA")
	if appData == "" {
		return errors.New("dossier AppData introuvable")
	}
	b := sessionBackup{Path: filepath.Join(appData, "RussianFishingLLC", folder, "Session.dat")}
	data, err := os.ReadFile(b.Path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	b.Existed, b.Data = err == nil, data
	raw, err := json.Marshal(b)
	if err != nil {
		return err
	}
	tmp := p.session() + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p.session())
}

func restoreSession(p paths) error {
	raw, err := os.ReadFile(p.session())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	var b sessionBackup
	if err == nil {
		err = json.Unmarshal(raw, &b)
	}
	if err == nil && b.Existed {
		err = os.WriteFile(b.Path, b.Data, 0o600)
	} else if err == nil {
		if err = os.Remove(b.Path); errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
	}
	for range 10 { // l'antivirus peut tenir le fichier un instant
		if err != nil {
			break
		}
		if err = os.Remove(p.session()); err == nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
		err = nil
	}
	return errors.Join(fmt.Errorf("votre session RF4 officielle n'a pas été remise en place ; sa copie est dans %s", p.session()), err)
}
