package main

import (
	"fmt"
	"math"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"rf4server/internal/gameserver"
)

var (
	user32 = windows.NewLazySystemDLL("user32.dll")
	gdi32  = windows.NewLazySystemDLL("gdi32.dll")

	setDpiContext    = user32.NewProc("SetProcessDpiAwarenessContext")
	registerClass    = user32.NewProc("RegisterClassExW")
	createWindow     = user32.NewProc("CreateWindowExW")
	defWindowProc    = user32.NewProc("DefWindowProcW")
	setLayered       = user32.NewProc("SetLayeredWindowAttributes")
	setWindowPos     = user32.NewProc("SetWindowPos")
	setTimer         = user32.NewProc("SetTimer")
	getMessage       = user32.NewProc("GetMessageW")
	dispatchMessage  = user32.NewProc("DispatchMessageW")
	postQuit         = user32.NewProc("PostQuitMessage")
	postMessage      = user32.NewProc("PostMessageW")
	findWindow       = user32.NewProc("FindWindowW")
	invalidateRect   = user32.NewProc("InvalidateRect")
	beginPaint       = user32.NewProc("BeginPaint")
	endPaint         = user32.NewProc("EndPaint")
	getClientRect    = user32.NewProc("GetClientRect")
	clientToScreen   = user32.NewProc("ClientToScreen")
	getSystemMetrics = user32.NewProc("GetSystemMetrics")
	fillRect         = user32.NewProc("FillRect")
	drawText         = user32.NewProc("DrawTextW")
	messageBeep      = user32.NewProc("MessageBeep")

	createCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	createCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	selectObject           = gdi32.NewProc("SelectObject")
	deleteObject           = gdi32.NewProc("DeleteObject")
	deleteDC               = gdi32.NewProc("DeleteDC")
	bitBlt                 = gdi32.NewProc("BitBlt")
	createSolidBrush       = gdi32.NewProc("CreateSolidBrush")
	createFont             = gdi32.NewProc("CreateFontW")
	setTextColor           = gdi32.NewProc("SetTextColor")
	setBkMode              = gdi32.NewProc("SetBkMode")
)

const (
	hudClass = "RF4RobinAffichage"
	gameExe  = "rf4_x64.exe"
)

type rect struct{ left, top, right, bottom int32 }
type point struct{ x, y int32 }

type wndClassEx struct {
	size, style         uint32
	proc                uintptr
	clsExtra, wndExtra  int32
	instance, icon      uintptr
	cursor, background  uintptr
	menuName, className *uint16
	iconSmall           uintptr
}

type paintStruct struct {
	dc                 uintptr
	erase              int32
	area               rect
	restore, incUpdate int32
	reserved           [32]byte
}

type message struct {
	window  uintptr
	id      uint32
	wparam  uintptr
	lparam  uintptr
	time    uint32
	at      point
	private uint32
}

// Couleurs au format 0xBBGGRR.
const (
	colBack  = 0x1F1812
	colTrack = 0x40342A
	colText  = 0xFFFFFF
	colSoft  = 0xC8BCB0
	colBite  = 0x20B0FF // ambre
	colHook  = 0xF0B450 // bleu
	colTired = 0x6ECF3E // vert
	colOver  = 0x6A6AFF // rouge clair
)

// Tailles pour un écran de 1080 lignes ; elles suivent la hauteur du jeu.
const (
	hudWidth, rowWait, rowFish, hudMargin = 400, 30, 128, 6
)

type overlay struct {
	window   uintptr
	data     *atomic.Pointer[hudData]
	names    map[string]string
	set      playSettings
	demo     bool
	scale    float64
	visible  bool
	started  time.Time
	greeted  time.Time // première fois où le jeu était au premier plan
	lastGame time.Time
	checked  time.Time
	biting   map[string]bool
	fonts    map[int]uintptr
	fontsFor float64
	fg       uintptr // dernière fenêtre au premier plan, et si c'est le jeu
	fgGame   bool
}

func utf16(s string) *uint16 {
	p, _ := windows.UTF16PtrFromString(s)
	return p
}

func showHUD(data *atomic.Pointer[hudData], names map[string]string, set playSettings, demo bool) error {
	runtime.LockOSThread()
	if setDpiContext.Find() == nil {
		setDpiContext.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2 : tailles en vrais pixels
	}
	// Un affichage resté d'une partie précédente ferait double emploi.
	const wmClose = 0x10
	if old, _, _ := findWindow.Call(uintptr(unsafe.Pointer(utf16(hudClass))), 0); old != 0 {
		postMessage.Call(old, wmClose, 0, 0)
	}
	o := &overlay{data: data, names: names, set: set, demo: demo, scale: 1,
		started: time.Now(), lastGame: time.Now(), biting: map[string]bool{}}
	var instance windows.Handle
	if err := windows.GetModuleHandleEx(0, nil, &instance); err != nil {
		return err
	}
	class := wndClassEx{proc: syscall.NewCallback(o.handle), instance: uintptr(instance), className: utf16(hudClass)}
	class.size = uint32(unsafe.Sizeof(class))
	if atom, _, err := registerClass.Call(uintptr(unsafe.Pointer(&class))); atom == 0 {
		return err
	}
	const (
		// toujours devant, transparente aux clics, hors barre des tâches, jamais active
		exStyle = 0x8 | 0x20 | 0x80 | 0x80000 | 0x08000000
		popup   = 0x80000000
	)
	window, _, err := createWindow.Call(exStyle, uintptr(unsafe.Pointer(class.className)),
		uintptr(unsafe.Pointer(utf16("RF4 Robin - affichage"))), popup, 0, 0, 10, 10, 0, 0, uintptr(instance), 0)
	if window == 0 {
		return err
	}
	o.window = window
	const lwaAlpha = 2
	setLayered.Call(window, 0, 225, lwaAlpha)
	setTimer.Call(window, 1, 200, 0)
	o.tick()
	var m message
	for {
		r, _, err := getMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) == -1 {
			return err
		}
		if r == 0 {
			return nil
		}
		dispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func (o *overlay) handle(window, id, wparam, lparam uintptr) uintptr {
	const wmDestroy, wmPaint, wmErase, wmTimer = 0x2, 0xF, 0x14, 0x113
	switch id {
	case wmPaint:
		o.paint(window)
		return 0
	case wmErase:
		return 1
	case wmTimer:
		if o.window != 0 {
			o.tick()
		}
		return 0
	case wmDestroy:
		postQuit.Call(0)
		return 0
	}
	r, _, _ := defWindowProc.Call(window, id, wparam, lparam)
	return r
}

// rows choisit les lignes à montrer.
func (o *overlay) rows() []gameserver.HUDRod { return o.data.Load().rods }

func (o *overlay) notice() string {
	switch {
	case o.data.Load().offline:
		return "Serveur injoignable"
	case len(o.rows()) == 0 && !o.greeted.IsZero() && time.Since(o.greeted) < 20*time.Second:
		return "Affichage de pêche prêt"
	}
	return ""
}

func (o *overlay) tick() {
	now := time.Now()
	if o.demo && now.Sub(o.started) > 15*time.Second {
		postQuit.Call(0)
		return
	}
	area, ok := o.gameArea()
	if !o.demo {
		if ok {
			o.lastGame = now
		} else if now.Sub(o.checked) > 5*time.Second {
			o.checked = now
			if processRunning(gameExe) {
				o.lastGame = now
			} else if now.Sub(o.lastGame) > 30*time.Second {
				postQuit.Call(0)
				return
			}
		}
	}
	o.beep()
	if ok && o.greeted.IsZero() {
		o.greeted = now
	}
	height := 0.0
	if o.notice() != "" {
		height += rowWait
	}
	for _, r := range o.rows() {
		if height += rowWait; r.State != gameserver.HUDWaiting {
			height += rowFish - rowWait
		}
	}
	if !ok || height == 0 {
		o.place(0, 0, 0, 0)
		return
	}
	o.scale = max(0.7, float64(area.bottom-area.top)/1080)
	w, h, gap := o.px(hudWidth), o.px(height+2*hudMargin), o.px(24)
	x, y := area.left+(area.right-area.left-w)/2, area.top+gap
	if strings.Contains(o.set.HUD, "gauche") {
		x = area.left + gap
	} else if strings.Contains(o.set.HUD, "droite") {
		x = area.right - w - gap
	}
	if !strings.HasPrefix(o.set.HUD, "haut") {
		y = area.top + (area.bottom-area.top-h)/2
	}
	o.place(x, y, w, h)
	invalidateRect.Call(o.window, 0, 0)
}

func (o *overlay) px(v float64) int32 { return int32(math.Round(v * o.scale)) }

func (o *overlay) place(x, y, w, h int32) {
	const noSize, noMove, noActivate, show, hide = 1, 2, 0x10, 0x40, 0x80
	topmost := ^uintptr(0)
	if w == 0 {
		if o.visible {
			setWindowPos.Call(o.window, topmost, 0, 0, 0, 0, noSize|noMove|noActivate|hide)
			o.visible = false
		}
		return
	}
	setWindowPos.Call(o.window, topmost, uintptr(x), uintptr(y), uintptr(w), uintptr(h), noActivate|show)
	o.visible = true
}

// beep sonne une fois par touche.
func (o *overlay) beep() {
	now := map[string]bool{}
	for _, r := range o.rows() {
		if r.State != gameserver.HUDBite {
			continue
		}
		key := fmt.Sprint(r.Slot, r.Species, r.WeightG)
		now[key] = true
		if !o.biting[key] && o.set.Sound {
			const exclamation = 0x30
			messageBeep.Call(exclamation)
		}
	}
	o.biting = now
}

// gameArea donne la zone du jeu s'il est au premier plan : l'affichage ne doit
// pas rester devant une autre fenêtre.
func (o *overlay) gameArea() (rect, bool) {
	if o.demo {
		w, _, _ := getSystemMetrics.Call(0)
		h, _, _ := getSystemMetrics.Call(1)
		return rect{right: int32(w), bottom: int32(h)}, true
	}
	fg := windows.GetForegroundWindow()
	if uintptr(fg) != o.fg {
		o.fg, o.fgGame = uintptr(fg), isGame(fg)
	}
	var r rect
	var origin point
	if !o.fgGame {
		return r, false
	}
	if ok, _, _ := getClientRect.Call(uintptr(fg), uintptr(unsafe.Pointer(&r))); ok == 0 {
		return r, false
	}
	clientToScreen.Call(uintptr(fg), uintptr(unsafe.Pointer(&origin)))
	r = rect{r.left + origin.x, r.top + origin.y, r.right + origin.x, r.bottom + origin.y}
	return r, r.right-r.left > 300 && r.bottom-r.top > 200
}

func isGame(window windows.HWND) bool {
	var pid uint32
	if window == 0 {
		return false
	}
	if _, err := windows.GetWindowThreadProcessId(window, &pid); err != nil {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return false
	}
	return strings.EqualFold(filepath.Base(windows.UTF16ToString(buf[:n])), gameExe)
}

func processRunning(name string) bool {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return true // dans le doute, on reste ouvert
	}
	defer windows.CloseHandle(snap)
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if strings.EqualFold(windows.UTF16ToString(e.ExeFile[:]), name) {
			return true
		}
	}
	return false
}

// --- Dessin ---

const (
	fontSmall = iota
	fontNormal
	fontBig
)

func (o *overlay) font(kind int) uintptr {
	if o.fontsFor != o.scale {
		for _, f := range o.fonts {
			deleteObject.Call(f)
		}
		o.fonts, o.fontsFor = map[int]uintptr{}, o.scale
	}
	if o.fonts[kind] == 0 {
		size, weight := []float64{15, 17, 25}[kind], []uintptr{400, 600, 700}[kind]
		const cleartype = 5
		o.fonts[kind], _, _ = createFont.Call(uintptr(-o.px(size)), 0, 0, 0, weight, 0, 0, 0, 1, 0, 0, cleartype, 0,
			uintptr(unsafe.Pointer(utf16("Segoe UI"))))
	}
	return o.fonts[kind]
}

func (o *overlay) paint(window uintptr) {
	var ps paintStruct
	dc, _, _ := beginPaint.Call(window, uintptr(unsafe.Pointer(&ps)))
	defer endPaint.Call(window, uintptr(unsafe.Pointer(&ps)))
	var r rect
	getClientRect.Call(window, uintptr(unsafe.Pointer(&r)))
	// Dessin hors écran, copié d'un coup : pas de scintillement.
	mem, _, _ := createCompatibleDC.Call(dc)
	bmp, _, _ := createCompatibleBitmap.Call(dc, uintptr(r.right), uintptr(r.bottom))
	oldBmp, _, _ := selectObject.Call(mem, bmp)
	oldFont, _, _ := selectObject.Call(mem, o.font(fontSmall))
	const transparent, srcCopy = 1, 0xCC0020
	setBkMode.Call(mem, transparent)
	fill(mem, r, colBack)

	y := float64(hudMargin)
	if n := o.notice(); n != "" {
		o.text(mem, n, fontNormal, colSoft, y, rowWait, false)
		y += rowWait
	}
	for _, rod := range o.rows() {
		y += o.rod(mem, rod, y)
	}

	bitBlt.Call(dc, 0, 0, uintptr(r.right), uintptr(r.bottom), mem, 0, 0, srcCopy)
	selectObject.Call(mem, oldFont)
	selectObject.Call(mem, oldBmp)
	deleteObject.Call(bmp)
	deleteDC.Call(mem)
}

func (o *overlay) rod(dc uintptr, r gameserver.HUDRod, y float64) float64 {
	name := rodText(r)
	if r.State == gameserver.HUDWaiting {
		o.text(dc, name+" : en attente", fontNormal, colSoft, y, rowWait, false)
		return rowWait
	}
	accent, state := uint32(colBite), "TOUCHE ! Ferrez"
	if r.State == gameserver.HUDHooked {
		accent, state = colHook, "Poisson ferré"
		if r.Energy <= 0.01 {
			accent, state = colTired, "Épuisé !"
		}
	}
	fill(dc, rect{0, o.px(y + 4), o.px(5), o.px(y + rowFish - 4)}, accent)
	o.text(dc, name+" · "+state, fontNormal, accent, y+2, 26, false)
	o.text(dc, gradeText(r.Grade), fontNormal, colBite, y+2, 26, true)
	weight := weightText(r.WeightG)
	o.text(dc, fishText(r, o.names), fontBig, colText, y+28, 34, false)
	o.text(dc, weight, fontBig, colText, y+28, 34, true)

	bar := rect{o.px(16), o.px(y + 68), o.px(hudWidth - 16), o.px(y + 82)}
	fill(dc, bar, colTrack)
	bar.right = bar.left + int32(float64(bar.right-bar.left)*r.Energy)
	fill(dc, bar, accent)
	o.text(dc, fmt.Sprintf("Endurance %.0f %%", r.Energy*100), fontSmall, colSoft, y+86, 32, false)
	if r.LimitKg > 0 {
		color := uint32(colSoft)
		if r.PullKg > r.LimitKg {
			color = colOver
		}
		o.text(dc, fmt.Sprintf("Tire %.0f kg · montage %.0f kg", r.PullKg, r.LimitKg), fontSmall, color, y+86, 32, true)
	}
	return rowFish
}

func fill(dc uintptr, r rect, color uint32) {
	brush, _, _ := createSolidBrush.Call(uintptr(color))
	fillRect.Call(dc, uintptr(unsafe.Pointer(&r)), brush)
	deleteObject.Call(brush)
}

func (o *overlay) text(dc uintptr, s string, font int, color uint32, y, h float64, right bool) {
	if s == "" {
		return
	}
	const alignRight, vcenter, single, noPrefix, ellipsis = 0x2, 0x4, 0x20, 0x800, 0x8000
	flags := uintptr(vcenter | single | noPrefix | ellipsis)
	r := rect{o.px(16), o.px(y), o.px(hudWidth - 16), o.px(y + h)}
	if right {
		flags |= alignRight
	} else if font == fontBig {
		r.right = o.px(hudWidth - 150) // laisse la place au poids
	}
	selectObject.Call(dc, o.font(font))
	setTextColor.Call(dc, uintptr(color))
	drawText.Call(dc, uintptr(unsafe.Pointer(utf16(s))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), flags)
}
