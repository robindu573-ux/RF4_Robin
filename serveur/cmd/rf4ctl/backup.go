package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"rf4server/internal/store"
)

// backup copie la base même quand le serveur tourne : VACUUM INTO produit un
// fichier cohérent, contrairement à une simple copie.
func backup(p paths, kind string) (string, error) {
	db, err := openDB(p)
	if err != nil {
		return "", err
	}
	defer db.Close()
	dir := filepath.Join(p.root, "backups", kind)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	target := filepath.Join(dir, "joueurs-"+time.Now().Format("2006-01-02_15h04m05")+".db")
	if exists(target) {
		return "", errors.New("une sauvegarde vient d'être faite, réessayez dans une seconde")
	}
	if _, err := db.SQL.ExecContext(context.Background(), `VACUUM INTO ?`, target); err != nil {
		os.Remove(target)
		return "", fmt.Errorf("sauvegarde impossible : %w", err)
	}
	summary, err := inspect(target)
	if err != nil {
		os.Remove(target)
		return "", fmt.Errorf("sauvegarde illisible, supprimée : %w", err)
	}
	fmt.Printf("Sauvegarde vérifiée (%s) :\n  %s\n", summary, target)
	return target, nil
}

// inspect vérifie qu'un fichier est une base saine de ce serveur. Il travaille
// sur une copie : ouvrir une base peut écrire à côté d'elle.
func inspect(path string) (string, error) {
	dir, err := os.MkdirTemp("", "rf4-verif-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	tmp := filepath.Join(dir, "copie.db")
	if err := copyFile(path, tmp); err != nil {
		return "", err
	}
	db, err := store.Open(tmp)
	if err != nil {
		return "", err
	}
	defer db.Close()
	var result string
	if err := db.SQL.QueryRow(`PRAGMA integrity_check`).Scan(&result); err != nil {
		return "", err
	}
	if result != "ok" {
		return "", errors.New(result)
	}
	var accounts, profiles, items int
	if err := db.SQL.QueryRow(`SELECT (SELECT COUNT(*) FROM gw_account),(SELECT COUNT(*) FROM profile),(SELECT COUNT(*) FROM item)`).
		Scan(&accounts, &profiles, &items); err != nil {
		return "", fmt.Errorf("ce n'est pas une base de ce serveur : %w", err)
	}
	return fmt.Sprintf("%d comptes, %d profils, %d objets", accounts, profiles, items), nil
}

func restore(p paths, source string) error {
	if _, err := running(p); err == nil {
		return errors.New("le serveur tourne : lancez d'abord stop")
	}
	summary, err := inspect(source)
	if err != nil {
		return fmt.Errorf("%s : %w", source, err)
	}
	// La copie est prête à côté de la base avant de toucher à quoi que ce soit.
	next := p.db() + ".nouvelle"
	defer os.Remove(next)
	if err := copyFile(source, next); err != nil {
		return err
	}
	if exists(p.db()) {
		fmt.Println("Mise de côté de la base actuelle :")
		if _, err := backup(p, "avant-restauration"); err != nil {
			// Base abîmée : c'est justement là qu'on restaure. On garde ses
			// fichiers tels quels plutôt que de bloquer.
			fmt.Println("  Base actuelle illisible, copie brute à la place :", err)
			if err := keepRaw(p); err != nil {
				return fmt.Errorf("base actuelle non mise de côté, rien n'a été changé : %w", err)
			}
		}
	}
	// Les fichiers -wal et -shm appartiennent à l'ancienne base ; laissés en
	// place, ils corrompraient la nouvelle.
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Remove(p.db() + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := os.Rename(next, p.db()); err != nil {
		return err
	}
	fmt.Printf("Base restaurée (%s).\nElle contient les taux du jour de la sauvegarde : lancez apply-rates pour remettre ceux de custom_rates.json.\n", summary)
	return nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func keepRaw(p paths) error {
	dir := filepath.Join(p.root, "backups", "avant-restauration", "brute-"+time.Now().Format("2006-01-02_15h04m05"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if from := p.db() + suffix; exists(from) {
			if err := copyFile(from, filepath.Join(dir, filepath.Base(from))); err != nil {
				return err
			}
		}
	}
	fmt.Println("  " + dir)
	return nil
}
