package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"rf4server/internal/admin"
	"rf4server/internal/config"
	"rf4server/internal/gamehost"
	"rf4server/internal/gameserver"
	"rf4server/internal/gatewayhost"
	"rf4server/internal/logging"
	"rf4server/internal/store"
)

// instance décrit le serveur en marche. L'arrêt passe par une adresse locale
// protégée par un jeton, et non par un numéro de processus : un fichier périmé
// ne peut donc jamais faire arrêter un autre programme.
type instance struct {
	PID     int    `json:"pid"`
	Control string `json:"control"`
	Token   string `json:"token"`
	Mode    string `json:"mode"`
	Ready   bool   `json:"-"`
}

func (i instance) call(method, path string) (*http.Response, error) {
	req, err := http.NewRequest(method, "http://"+i.Control+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+i.Token)
	// Sans proxy : ces appels ne doivent jamais quitter la machine.
	client := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("réponse %d", resp.StatusCode)
	}
	return resp, nil
}

var errStopped = errors.New("le serveur est arrêté")

// running renvoie le serveur en marche, ou errStopped.
func running(p paths) (instance, error) {
	var i instance
	raw, err := os.ReadFile(p.state())
	if err != nil || json.Unmarshal(raw, &i) != nil {
		return i, errStopped
	}
	resp, err := i.call(http.MethodGet, "/etat")
	if err != nil {
		return i, errStopped
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
	i.Ready = string(body) == "pret"
	return i, nil
}

// --- Processus serveur ---

func serve(p paths) error {
	cfg, mode, err := loadConfig(p)
	if err != nil {
		return err
	}
	if err := config.SetNetworkMode(mode); err != nil {
		return err
	}
	if !loopbackOnly(cfg.Admin.HTTPAddr) || !loopbackOnly(cfg.Admin.ObsAddr) || !loopbackOnly(cfg.Gateway.ObsAddr) || !loopbackOnly(cfg.Game.ObsAddr) {
		return errors.New("config.yaml : la console et les adresses obs_addr doivent rester sur 127.0.0.1")
	}
	if len(cfg.Admin.WeakWarnings()) > 0 {
		return errors.New("config.yaml : mot de passe ou jwt_secret de la console vide ou par défaut")
	}
	log := logging.New(cfg.Log.Level, cfg.Log.Format)
	log.Info("démarrage", "mode_reseau", mode)

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	ready := make(chan struct{})
	var game atomic.Pointer[gamehost.Runtime]
	closeControl, err := listenControl(p, mode, ready, cancel, &game)
	if err != nil {
		return err
	}
	defer closeControl()

	// Ordre : jeu, puis passerelle, puis console. Si l'un tombe, tout s'arrête
	// proprement ; un serveur à moitié vivant serait plus déroutant.
	var wg sync.WaitGroup
	failures := make(chan error, 3)
	launch := func(name string, fn func() error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer cancel()
			if err := fn(); err != nil {
				failures <- fmt.Errorf("%s : %w", name, err)
			}
		}()
	}
	wait := func(ch <-chan struct{}) bool {
		select {
		case <-ch:
			return true
		case <-ctx.Done():
			return false
		}
	}

	gameReady, gateReady, adminReady := make(chan struct{}), make(chan struct{}), make(chan struct{})
	launch("jeu", func() error {
		return gamehost.Run(ctx, cfg, log.With("service", "jeu"), gamehost.Hooks{
			ConfigureRuntime: func(ctx context.Context, rt gamehost.Runtime) (func(), error) {
				game.Store(&rt)
				go relay(ctx, rt.Ready, gameReady)
				return nil, nil
			},
		})
	})
	if wait(gameReady) {
		launch("passerelle", func() error {
			return gatewayhost.Run(ctx, cfg, log.With("service", "passerelle"), gatewayhost.Hooks{
				Configure: func(ctx context.Context, rt gatewayhost.Runtime) (func(), error) {
					go relay(ctx, rt.Ready, gateReady)
					return nil, nil
				},
			})
		})
	}
	if wait(gateReady) {
		launch("console", func() error { return serveAdmin(ctx, cfg, log.With("service", "console"), adminReady) })
	}
	if wait(adminReady) {
		close(ready)
		log.Info("serveur prêt")
	}
	<-ctx.Done()
	log.Info("arrêt en cours")
	wg.Wait()
	close(failures)
	var errs []error
	for err := range failures {
		log.Error("arrêt sur erreur", "err", err)
		errs = append(errs, err)
	}
	log.Info("serveur arrêté")
	return errors.Join(errs...)
}

func relay(ctx context.Context, from <-chan struct{}, to chan<- struct{}) {
	select {
	case <-from:
		close(to)
	case <-ctx.Done():
	}
}

func loopbackOnly(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return strings.EqualFold(host, "localhost") || ip != nil && ip.IsLoopback()
}

// serveAdmin reprend cmd/admin/main.go, sans son port d'observation.
func serveAdmin(ctx context.Context, cfg *config.Config, log *slog.Logger, ready chan<- struct{}) error {
	db, err := store.OpenWithStatic(cfg.SQLite.Path, cfg.SQLite.StaticPath)
	if err != nil {
		return err
	}
	defer db.Close()
	user, pass := cfg.Admin.EffectiveCredentials()
	if _, err := db.UpsertAdminPassword(ctx, user, pass); err != nil {
		return err
	}
	srv := admin.NewServer(cfg.Admin, db, log, admin.WebFS())
	errs, err := srv.Start()
	if err != nil {
		return err
	}
	close(ready)

	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			if raw, ok, _ := db.KVGet(ctx, "stats:sessions"); ok {
				if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
					srv.SetSessionCount(n)
				}
			}
			continue
		case err = <-errs:
		case <-ctx.Done():
			err = nil
		}
		break
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return errors.Join(err, srv.Shutdown(stopCtx))
}

func listenControl(p paths, mode string, ready <-chan struct{}, stop func(), game *atomic.Pointer[gamehost.Runtime]) (func(), error) {
	if _, err := running(p); err == nil {
		return nil, errors.New("le serveur tourne déjà")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	i := instance{PID: os.Getpid(), Control: ln.Addr().String(), Token: randomText(32), Mode: mode}
	guard := func(fn http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+i.Token {
				http.Error(w, "refusé", http.StatusForbidden)
				return
			}
			fn(w, r)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /etat", guard(func(w http.ResponseWriter, _ *http.Request) {
		select {
		case <-ready:
			io.WriteString(w, "pret")
		default:
			io.WriteString(w, "demarrage")
		}
	}))
	mux.HandleFunc("POST /arret", guard(func(w http.ResponseWriter, _ *http.Request) { stop() }))
	mux.HandleFunc("GET /lignes", guard(func(w http.ResponseWriter, r *http.Request) { serveHUD(w, r, game.Load()) }))
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go srv.Serve(ln)

	raw, err := json.Marshal(i)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(p.state()), 0o700)
	}
	if err == nil {
		err = os.WriteFile(p.state(), raw, 0o600)
	}
	if err != nil {
		srv.Close()
		return nil, err
	}
	return func() {
		os.Remove(p.state())
		srv.Close()
	}, nil
}

// serveHUD donne l'état des lignes d'un compte à l'affichage de pêche.
func serveHUD(w http.ResponseWriter, r *http.Request, game *gamehost.Runtime) {
	if game == nil {
		http.Error(w, "démarrage", http.StatusServiceUnavailable)
		return
	}
	accounts, err := game.DB.ListAccounts(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	rods := []gameserver.HUDRod{}
	for _, a := range accounts {
		if strings.EqualFold(a.Username, r.FormValue("compte")) {
			rods = append(rods, game.Server.HUD(r.Context(), a.Userid)...)
		}
	}
	json.NewEncoder(w).Encode(rods)
}

// --- Commandes ---

func start(p paths) error {
	// Première utilisation, ou installation interrompue.
	if !exists(p.config()) || !exists(p.db()) || !exists(p.credentials()) {
		if err := install(p); err != nil {
			return err
		}
	}
	cfg, mode, err := loadConfig(p)
	if err != nil {
		return err
	}
	if i, err := running(p); err == nil {
		fmt.Println("Le serveur tourne déjà.")
		return describe(p, cfg, i)
	}
	if err := checkPorts(cfg); err != nil {
		return err
	}
	if err := catchUp(p); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p.log()), 0o700); err != nil {
		return err
	}
	if exists(p.log()) { // garde le journal de la session précédente
		previous := strings.TrimSuffix(p.log(), ".log") + ".precedent.log"
		os.Remove(previous)
		os.Rename(p.log(), previous)
	}
	out, err := os.OpenFile(p.log(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	cmd := exec.Command(exe, "servir")
	cmd.Stdout, cmd.Stderr, cmd.Dir = out, out, p.server
	detach(cmd)
	fmt.Printf("Démarrage (mode réseau : %s)...\n", mode)
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	deadline := time.After(2 * time.Minute)
	for {
		select {
		case <-exited:
			return fmt.Errorf("le serveur s'est arrêté au démarrage. Fin du journal :\n%s", tail(p.log(), 8))
		case <-deadline:
			return fmt.Errorf("le serveur n'est pas prêt après 2 minutes ; voir %s", p.log())
		case <-time.After(200 * time.Millisecond):
			if i, err := running(p); err == nil && i.Ready {
				return describe(p, cfg, i)
			}
		}
	}
}

// checkPorts repère un port occupé avant de lancer quoi que ce soit.
func checkPorts(cfg *config.Config) error {
	var errs []error
	for _, s := range []struct{ name, addr string }{
		{"connexion du jeu", cfg.Gateway.LoginAddr},
		{"temps réel du jeu", cfg.Gateway.RealtimeAddr},
		{"liaison interne", cfg.Game.Tunnel.Addr},
		{"console d'administration", cfg.Admin.HTTPAddr},
	} {
		// Sous Windows, écouter sur toutes les adresses peut réussir alors qu'un
		// autre programme tient déjà 127.0.0.1 : on essaie aussi de s'y connecter.
		_, port, _ := net.SplitHostPort(s.addr)
		busy := false
		if c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", port), 300*time.Millisecond); err == nil {
			c.Close()
			busy = true
		}
		ln, err := net.Listen("tcp", s.addr)
		if err == nil {
			ln.Close()
		}
		switch {
		case busy:
			errs = append(errs, fmt.Errorf("port %s (%s) déjà utilisé par un autre programme", port, s.name))
		case errors.Is(err, os.ErrPermission):
			errs = append(errs, fmt.Errorf("port %s (%s) : droits insuffisants. Sous Linux : sudo setcap cap_net_bind_service=+ep local/bin/rf4ctl", port, s.name))
		case err != nil:
			errs = append(errs, fmt.Errorf("port %s (%s) : %w", port, s.name, err))
		}
	}
	return errors.Join(errs...)
}

func stop(p paths) error {
	// Utile si la fenêtre de « jouer » a été fermée avant la fin de la partie.
	if exists(p.session()) && !gameRunning() {
		if err := restoreSession(p); err != nil {
			fmt.Fprintln(os.Stderr, "Attention :", err)
		}
	}
	i, err := running(p)
	if err != nil {
		fmt.Println("Le serveur est déjà arrêté.")
		return nil
	}
	resp, err := i.call(http.MethodPost, "/arret")
	if err != nil {
		return err
	}
	resp.Body.Close()
	fmt.Println("Arrêt en cours...")
	for range 300 { // 30 s : chaque service dispose de 10 s pour se fermer
		time.Sleep(100 * time.Millisecond)
		if !exists(p.state()) {
			fmt.Println("Serveur arrêté proprement.")
			return nil
		}
	}
	return fmt.Errorf("le serveur ne s'est pas arrêté en 30 s ; voir %s", p.log())
}

func status(p paths) error {
	cfg, mode, err := loadConfig(p)
	if err != nil {
		return err
	}
	i, err := running(p)
	if err != nil {
		fmt.Printf("Serveur arrêté. Mode réseau au prochain démarrage : %s (%s)\n", mode, modeText[mode])
		return nil
	}
	return describe(p, cfg, i)
}

func describe(p paths, cfg *config.Config, i instance) error {
	state := "PRÊT"
	if !i.Ready {
		state = "en cours de démarrage"
	}
	_, port, _ := net.SplitHostPort(cfg.Gateway.LoginAddr)
	title("Serveur " + state)
	fmt.Printf("  Jeu            127.0.0.1:%s\n", port)
	fmt.Printf("  Console        http://%s\n", cfg.Admin.HTTPAddr)
	fmt.Printf("  Identifiants   %s\n", p.credentials())
	fmt.Printf("  Mode réseau    %s (%s)\n", i.Mode, modeText[i.Mode])
	fmt.Printf("  Journal        %s\n", p.log())
	return nil
}

func tail(path string, n int) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err.Error()
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	return strings.Join(lines[max(0, len(lines)-n):], "\n")
}
