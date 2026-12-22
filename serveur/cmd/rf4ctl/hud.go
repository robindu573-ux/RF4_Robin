package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"rf4server/internal/gameserver"
)

// « affichage » pose sur le jeu une petite fenêtre qui montre les touches, le
// poisson, son poids et son endurance. Elle demande ces données au serveur et ne
// lit ni ne modifie le jeu. Les clics la traversent.

//go:embed poissons_fr.json
var fishNamesJSON []byte

var hudPositions = []string{"haut", "haut-gauche", "haut-droite", "gauche", "droite", "non"}

// hudData est ce que la fenêtre doit montrer.
type hudData struct {
	rods    []gameserver.HUDRod
	offline bool
}

// pollHUD relit l'état des lignes sans jamais bloquer la fenêtre.
func pollHUD(p paths, account string, out *atomic.Pointer[hudData]) {
	path := "/lignes?compte=" + url.QueryEscape(account)
	server, err := running(p)
	for ; ; time.Sleep(300 * time.Millisecond) {
		var d hudData
		var resp *http.Response
		if err == nil {
			resp, err = server.call(http.MethodGet, path)
		}
		if err == nil {
			err = json.NewDecoder(resp.Body).Decode(&d.rods)
			resp.Body.Close()
		}
		if err != nil {
			d = hudData{offline: true}
			server, err = running(p) // le serveur a pu redémarrer ailleurs
		}
		out.Store(&d)
	}
}

func hud(p paths, account string) error {
	set, err := loadPlay(p)
	if err != nil {
		return err
	}
	if account == "" {
		account = firstPlayer
	}
	var names map[string]string
	if err := json.Unmarshal(fishNamesJSON, &names); err != nil {
		return err
	}
	var data atomic.Pointer[hudData]
	demo := account == "essai"
	if demo {
		data.Store(&hudData{rods: demoRods})
		fmt.Println("Essai de l'affichage pendant 15 secondes.")
	} else {
		data.Store(&hudData{})
		go pollHUD(p, account, &data)
	}
	return showHUD(&data, names, set, demo)
}

var demoRods = []gameserver.HUDRod{
	{Slot: 1, State: gameserver.HUDHooked, Species: "beluga", WeightG: 312_450, Grade: 3, Energy: 0.62, PullKg: 148, LimitKg: 142},
	{Slot: 2, State: gameserver.HUDBite, Species: "e.pikeperch", WeightG: 4_820, Grade: 2, Energy: 1},
	{Slot: 3, State: gameserver.HUDWaiting, Energy: 1},
}

// startHUD lance l'affichage à côté du jeu et renvoie de quoi le fermer.
func startHUD(set playSettings, exe, dir, account string) func() {
	if set.HUD == "non" {
		return func() {}
	}
	cmd := exec.Command(exe, "affichage", account)
	cmd.Dir = dir
	detach(cmd)
	if err := cmd.Start(); err != nil {
		fmt.Println("Attention : l'affichage de pêche n'a pas pu s'ouvrir :", err)
		return func() {}
	}
	return func() {
		cmd.Process.Kill()
		cmd.Wait()
	}
}

func checkHUD(set *playSettings) error {
	set.HUD = strings.ToLower(strings.TrimSpace(set.HUD))
	if !slices.Contains(hudPositions, set.HUD) {
		return errors.New("affichage : choisissez " + strings.Join(hudPositions, ", "))
	}
	return nil
}

// --- Textes ---

func weightText(g int64) string {
	if g < 1000 {
		return fmt.Sprintf("%d g", g)
	}
	return strings.Replace(fmt.Sprintf("%.2f kg", float64(g)/1000), ".", ",", 1)
}

func gradeText(grade int64) string {
	switch grade {
	case 1:
		return "Petit"
	case 3:
		return "TROPHÉE"
	case 4:
		return "TROPHÉE RARE"
	}
	return ""
}

func rodText(r gameserver.HUDRod) string {
	if r.Slot > 0 {
		return fmt.Sprintf("Canne %d", r.Slot)
	}
	return "Canne"
}

func fishText(r gameserver.HUDRod, names map[string]string) string {
	if fr := names[r.Species]; fr != "" {
		return fr
	}
	return r.Name
}
