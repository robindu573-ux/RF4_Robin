# Guide du serveur RF4 « Mode Boosté / Fun »

1. [Démarrer](#1-démarrer)
2. [Commandes](#2-commandes)
3. [Console d'administration](#3-console-dadministration)
4. [Taux boostés, avant et après](#4-taux-boostés-avant-et-après)
5. [Connecter votre copie isolée du jeu](#5-connecter-votre-copie-isolée-du-jeu)
6. [Inviter des amis](#6-inviter-des-amis)
7. [Dépannage](#7-dépannage)
8. [Revenir en arrière](#8-revenir-en-arrière)

## 1. Démarrer

Il faut Windows 10 ou 11 en 64 bits et environ 1 Go libre, sans compter le jeu.

1. Placez le projet dans un dossier au chemin court, par exemple `C:\RF4-Serveur`, hors de Steam et de OneDrive.
2. Double-cliquez sur **`start.cmd`**.

Au premier lancement, le script télécharge Go s'il manque (77 Mo, rangé dans `local\go`, rien n'est installé dans Windows), compile le serveur, crée la base, tire des mots de passe au hasard et applique les taux. Comptez quelques minutes. Ensuite, le démarrage prend quelques secondes.

Si le pare-feu Windows pose une question, **refusez** tant que vous jouez seul.

La fenêtre peut être fermée : le serveur continue jusqu'à `stop.cmd`.

> Sous Linux ou macOS, utilisez les fichiers `.sh`. Go 1.21 ou plus récent est nécessaire, ainsi que le droit d'ouvrir le port 443.

## 2. Commandes

| Action | Windows | Linux / macOS |
|---|---|---|
| Démarrer | `start.cmd` | `./start.sh` |
| **Jouer sur ce PC** | `jouer.cmd` | — |
| Arrêter proprement | `stop.cmd` | `./stop.sh` |
| Sauvegarder les joueurs | `backup.cmd` | `./backup.sh` |
| Appliquer les taux | `apply-rates.cmd` | `./apply-rates.sh` |

Le reste se tape dans un terminal ouvert dans le dossier (sous Linux, `./rf4.sh` au lieu de `.\rf4.cmd`) :

| Commande | Effet |
|---|---|
| `.\rf4.cmd statut` | état, adresses, mode réseau |
| `.\rf4.cmd affichage essai` | montre 15 secondes l'affichage de pêche |
| `.\rf4.cmd taux` | compare le fichier de taux et la base |
| `.\rf4.cmd joueur ajouter Paul` | crée un compte et affiche son mot de passe |
| `.\rf4.cmd joueur motdepasse Paul` | donne un nouveau mot de passe |
| `.\rf4.cmd joueur liste` | liste les comptes |
| `.\rf4.cmd restaurer backups\joueurs\FICHIER.db` | remet une sauvegarde (serveur arrêté) |
| `.\rf4.cmd reseau` | affiche ou change le mode réseau |
| `.\rf4.cmd invitation` | affiche les invitations pour RF4 Hub |

**Sauvegardes.** Elles vont dans `backups/joueurs/`, même serveur allumé, et chaque fichier est relu pour vérifier qu'il est sain. Rien n'est supprimé automatiquement : comptez environ 40 Mo par sauvegarde. Avant une restauration, la base en place est mise de côté dans `backups/avant-restauration/`.

**Mettre à jour.** Copiez la nouvelle version par-dessus l'ancienne, en gardant `local/`, puis lancez `start` ou `jouer` : le serveur s'arrête, se recompile et redémarre. Les taux du fichier sont appliqués à ce moment-là s'ils ont changé. Vos joueurs sont conservés. (Linux : `./stop.sh`, `./rf4.sh compiler`, `./start.sh`.)

**Changer de PC.** Copiez aussi le dossier `local/`, sans `local/bin` ni `local/go`. Il contient vos comptes, vos mots de passe et les clés du serveur : ne le partagez pas. Git l'ignore, tout comme vos sauvegardes : **GitHub ne contient donc aucune copie de vos joueurs.**

## 3. Console d'administration

- Adresse : **<http://127.0.0.1:8080>**, sur le PC du serveur uniquement
- Utilisateur : **`admin`**
- Mot de passe : tiré au hasard à l'installation, écrit dans **`local/IDENTIFIANTS.txt`** avec celui du compte de jeu `pecheur`

L'interface existe en français (menu en haut à droite). Cliquez sur « Connexion » pour voir les joueurs et modifier les réglages.

Pour changer le mot de passe, modifiez `password:` dans la partie `admin:` de `local/config.yaml`, puis relancez le serveur. `IDENTIFIANTS.txt` garde l'ancien : corrigez-le aussi. Le serveur refuse de démarrer avec un mot de passe vide ou par défaut, ou si la console est ouverte au réseau.

Le compte d'origine `player` / `player123` est coupé.

## 4. Taux boostés, avant et après

Tout se règle dans **`custom_rates.json`**. Modifiez, enregistrez, lancez `apply-rates` : l'effet arrive en 30 secondes au plus, sans redémarrage. Une faute de frappe ou une valeur absurde est refusée avec une explication, et rien n'est alors modifié.

| Réglage dans le fichier | Avant | Après |
|---|---:|---:|
| **Touches** | | |
| `delai_x` : délai entre les touches | × 1 | **× 0,5** |
| `delai_max_s` : attente maximale, avant ce multiplicateur | 20 s | **14 s** |
| `relance_apres_echec_x` : attente après un essai sans poisson | × 1 | **× 0,5** |
| `secours_apres_echecs` : coup de pouce après N essais vides | jamais | **2** |
| **Appâts et spots** | | |
| `influence_appat_x` : avantage du bon appât | × 1 | **× 1,25** |
| `amorcage_actif` : l'amorce attire les poissons | non | **oui** |
| `amorcage_gain` : force de l'amorce | 1,5 | **2** |
| `amorcage_plafond_x` : bonus maximal | × 2,6 | **× 3,2** |
| `amorcage_rayons_m` : plein effet, 60 %, plus rien | 4 / 7 / 10 m | **6 / 10 / 14 m** |
| `amorcage_surdosage_portions` : trop d'amorce au-delà de | 15 | **25** |
| **Taille des poissons** | | |
| `petits_pct` | 3 % | **2 %** |
| `qualifies_pct` | 87,5 % | **88 %** |
| `trophees_pct` : trophées | 9 % (1 sur 11) | **6,67 % (1 sur 15)** |
| `super_trophees_pct` : trophées rares | 0,5 % (1 sur 200) | **3,33 % (1 sur 30)** |
| `poids_x` : poids des poissons | × 1 | × 1 |
| **Combat** | | |
| `fatigue_poissons_x` : vitesse à laquelle les poissons se fatiguent | × 1 | **× 6** |
| `annonce_poisson_ferre` : espèce et poids annoncés dans le chat | non | **oui** |
| `decrochage_impossible` : les poissons ferrés restent accrochés | non | **oui** |
| **Béluga** | | |
| `poids_min_kg` et `poids_max_kg` : poids tirés au sort | environ 1,4 à 1 150 | **450 à 2 500** |
| `part_des_touches_au_jig_pct` : part du béluga dans les touches au jig | environ 2 | **10** |
| **Économie** | | |
| `prix_marche_x` : vente au marché | × 1 | **× 4** |
| `primes_cafe_x` : commandes du café | × 1 | **× 4** |
| `cout_reparation_x` : réparations et pièces d'atelier | × 1 | **× 0,7** |
| **Progression** | | |
| `xp_joueur_x` | × 1 | **× 2** |
| `xp_poisson_relache_ratio` : part d'XP d'un poisson relâché | 0,5 | 0,5 |
| `gain_competences_x` : pêche, fabrication, récolte d'appâts | × 1 | **× 10** |
| **Usure** | | |
| `combat_x` : moulinet, frein, anneaux, blank, bas de ligne | × 1 | **0 (aucune)** |
| `par_capture_x` : canne, flotteur, leurres, autres pièces | × 1 | **0 (aucune)** |

**Mesuré sur le serveur**, avec ces valeurs :

| | Avant | Après |
|---|---:|---:|
| Attente moyenne au flotteur ou au fond | 15,2 s | **6,1 s** |
| Attente moyenne au leurre | 3,8 s | **1,9 s** |
| Vente d'une brème de 6 kg au premier lac | 54,13 | **216,52** |
| Les 10 commandes du café du premier lac | 492,21 | **1 968,84** |
| Réparation d'un moulinet usé à 50 % | 1,65 | **1,15** |
| XP d'une brème trophée de 6 kg | 9 080 | **18 160** |

L'attente mesurée ne compte ni la météo, ni l'hameçon, ni vos compétences, qui la modifient en jeu.

Bon à savoir :

- Les quatre pourcentages de taille doivent faire 100.
- L'abonnement premium et le « happy hour » du jeu (60 minutes par jour) s'ajoutent à l'XP boostée.
- L'usure est coupée, **pas la casse** : une charge trop forte peut encore rompre le fil ou casser la canne ou le moulinet. Les appâts naturels et l'amorce se consomment toujours.
- Le matériel déjà usé le reste : réparez-le une dernière fois à l'atelier.
- `fatigue_poissons_x` divise l'endurance des poissons : à 6, un combat de 6 heures doit descendre vers 1 heure. C'est une estimation : le frein, la canne et votre façon de pêcher comptent aussi.
- `decrochage_impossible` règle la tenue de l'hameçon. Si le jeu décroche quand même un poisson, le serveur renvoie le même environ 6 secondes plus tard, 5 fois au plus, tant que la ligne est à l'eau. Le fil, le bas de ligne et l'hameçon peuvent toujours **casser**.
- Béluga : trophée à partir de 500 kg, super trophée à partir de 1 000 kg, comme à l'origine. Les pourcentages de taille s'appliquent : environ 9 bélugas sur 10 pèsent entre 450 et 500 kg. À Akhtuba, il faut pêcher entre 1 et 15 m de profondeur.
- Un réglage changé dans la console est remplacé au prochain `apply-rates`, ou au démarrage qui suit une modification du fichier. Un délai réglé pour un plan d'eau précis prime sur le fichier ; `rf4 taux` le signale.
- Une prime de café saisie à la main dans la console est payée telle quelle, sans multiplicateur.

### Matériel renforcé

Les noms, les images et le niveau requis viennent des fichiers du jeu : le serveur ne peut pas créer d'objet inédit. Trois modèles existants sont donc renforcés, **sous leur nom d'origine** :

| Nom dans la boutique | Rôle | Avant | Après | Prix | Niveau |
|---|---|---:|---:|---:|---:|
| Ultima CST-M100HH | canne casting | 142 kg | **200 kg** | 1 000 | 32 |
| Electro Raptor 40 Emperor | moulinet « taille 50 » | frein 38 kg | **frein 50 kg** | 40 000 | 34 |
| Electro Raptor 40 Gold | moulinet « taille 60 » | frein 38 kg | **frein 60 kg** | 50 000 | 34 |

Ils sont dans les magasins de pêche généraux des plans d'eau. Le compte `pecheur` reçoit une seule fois 100 000 pièces, le niveau 34 et toutes les compétences à 100 % ; pour un ami, changez niveau et argent dans la console. Les autres Electro Raptor ne changent pas. Pour d'autres valeurs : `serveur/internal/store/custom_items.go`, puis `rf4 compiler`. Un exemplaire déjà acheté garde les siennes.

Le montage cède toujours au plus faible : avec une canne de 200 kg, prenez aussi une ligne, un bas de ligne et un hameçon solides.

## 5. Connecter votre copie isolée du jeu

> `jouer.cmd` a été essayé avec le vrai composant de RF4 Hub v0.4.7 et un faux jeu, sous Wine. **Il n'a pas été essayé avec le vrai jeu.**

### Ce qu'il faut

- **RF4 version 4.0.25034, exactement.** Le serveur est prévu pour elle seule.
- **RF4 Hub**, le lanceur du même projet : <https://github.com/OpenFisherCommunity/RF4_HUB/releases/latest>. Prenez le fichier `RF4-Hub-Desktop-…-win-x64.zip` et décompressez-le dans son propre dossier.
- Une **copie** du jeu, hors de Steam, par exemple `C:\RF4-Local\Game`, avec `rf4_x64.exe` et `package.conf`. Prévoyez environ 45 Go.

**Point incertain : une copie issue de Steam peut être refusée.** RF4 Hub compare les fichiers à un catalogue et demande la version autonome 4.0.25034 (build `cn-25034-65bf62963b34`) pour lancer le jeu. S'il signale `steam_api64.dll`, supprimez ce fichier **dans la copie uniquement**. S'il signale encore des différences, cette copie ne convient pas. Ne modifiez jamais le dossier Steam pour contourner ce message.

### Protéger votre jeu officiel

1. Fermez RF4, puis Steam.
2. Tapez `%APPDATA%` dans l'Explorateur et copiez le dossier `RussianFishingLLC` ailleurs. Il contient votre session officielle.
3. Dans RF4 Hub, ne choisissez **jamais** le dossier `steamapps\common\RussianFishing4`.
4. `jouer.cmd` protège votre session officielle tout seul. Si vous passez par RF4 Hub (cas de vos amis), une région autre que CN remplace celle de `RussianFishing4Steam` : d'où la sauvegarde de l'étape 2.
5. Ne tapez jamais votre mot de passe Steam ou RF4 officiel : seul le compte de `local/IDENTIFIANTS.txt` sert ici.

Pendant la partie, RF4 Hub redirige `api.rf4game.ru` et `api.rf4game.com` vers votre serveur (fichier `hosts` de Windows) et ajoute un certificat pour votre compte Windows. Il les retire ensuite. **Ne lancez pas le RF4 officiel en même temps.**

### Se connecter depuis le PC du serveur

1. Posez côte à côte le dossier du serveur, la copie du jeu et le dossier de RF4 Hub (v0.4.7).
2. Fermez Steam et RF4 Hub.
3. Double-cliquez sur **`jouer.cmd`**. Il démarre le serveur si besoin, trouve le jeu et RF4 Hub, puis connecte le compte `pecheur`.
4. Acceptez les demandes de Windows, et laissez la fenêtre ouverte pendant la partie.

**N'utilisez pas « Rejoindre un ami » sur ce PC** : RF4 Hub répond « Fermez d'abord l'environnement ou le jeu en cours » dès que le serveur tourne sur la même machine. `jouer.cmd` passe directement par le composant de connexion de RF4 Hub. Vos amis, eux, utilisent bien « Rejoindre un ami ». N'utilisez pas non plus « Jouer en solo » ni « Télécharger et jouer » : ils lancent un autre serveur, sans vos taux.

Le jeu démarre avec la région **FR**. Elle partage son fichier de session avec la version Steam : `jouer.cmd` le met de côté et le remet en fermant le jeu (ou au prochain `jouer.cmd` ou `stop.cmd` si la fenêtre a été fermée trop tôt). Pour changer la région ou les dossiers, modifiez `local/jouer.json`. Pour un autre compte : `.\rf4.cmd jouer NOM`.

### Affichage de pêche

`jouer.cmd` ouvre une petite fenêtre par-dessus le jeu, que les clics traversent. Pour chaque canne à l'eau, elle montre :

- **« en attente »**, puis **« TOUCHE ! »** avec un son ;
- l'espèce, le poids, et s'il s'agit d'un trophée ;
- la barre d'endurance : vide, le poisson est épuisé ;
- la force avec laquelle il tire et ce que votre montage supporte, en rouge s'il tire plus fort.

Pendant le combat, le jeu envoie ces mesures toutes les 2 secondes environ. L'affichage disparaît quand le jeu n'est pas au premier plan. **S'il ne se voit pas**, passez le jeu en mode fenêtré ou plein écran fenêtré : un vrai plein écran exclusif le cache. Le chat du jeu annonce de toute façon l'espèce et le poids du poisson ferré.

Dans `local/jouer.json`, `affichage` choisit la place (`haut`, `haut-gauche`, `haut-droite`, `gauche`, `droite`) ou `non` pour le couper, et `affichage_son` vaut `true` ou `false`. Vos amis n'ont pas cette fenêtre, qui dépend du serveur installé sur ce PC.

### Après la partie

Quittez le jeu, puis RF4 Hub, avant de relancer le RF4 officiel. S'il ne se connecte plus :

1. ouvrez `C:\Windows\System32\drivers\etc\hosts` en administrateur et retirez les lignes contenant `rf4game` ;
2. remettez votre copie de `RussianFishingLLC`.

## 6. Inviter des amis

Le mode réseau décide qui peut atteindre le jeu :

| Mode | Qui peut se connecter |
|---|---|
| `solo` (par défaut) | ce PC seulement |
| `lan` | + les machines de votre réseau local |
| `tailscale` | + les machines de votre réseau Tailscale |
| `lan+tailscale` | + les deux |

Les adresses Internet publiques sont toujours refusées. La console et les ports internes restent sur `127.0.0.1` dans tous les modes. **N'ouvrez aucun port sur votre box.**

Un appareil autorisé par le mode réseau peut aussi entrer sans compte : le jeu lui attribue alors un profil d'invité. N'invitez que des personnes de confiance.

### Avec Tailscale

**De votre côté**

1. Installez [Tailscale](https://tailscale.com/download) et connectez-vous.
2. Dans la console Tailscale, partagez **uniquement ce PC** avec votre ami (menu du PC, « Share »). Il utilise son propre compte Tailscale et ne voit pas vos autres appareils.
3. Passez en mode Tailscale :

   ```
   .\stop.cmd
   .\rf4.cmd reseau tailscale
   .\start.cmd
   ```

4. Ouvrez le pare-feu pour Tailscale seulement, dans PowerShell **en administrateur** :

   ```powershell
   New-NetFirewallRule -DisplayName "RF4 local (Tailscale)" -Direction Inbound -Protocol TCP -LocalPort 443,9341 -RemoteAddress 100.64.0.0/10 -Action Allow
   ```

   Si vous aviez refusé la question du pare-feu, supprimez d'abord les règles de blocage `rf4ctl` dans « Pare-feu Windows avec fonctions avancées », règles de trafic entrant : un blocage l'emporte sur une autorisation.
5. Créez son compte avec `.\rf4.cmd joueur ajouter SonNom`.
6. Lancez `.\rf4.cmd invitation` et envoyez-lui en privé la ligne `100.x.y.z:443|CLÉ`, son nom et son mot de passe.

**De son côté** : Tailscale connecté, sa propre copie de RF4 4.0.25034 et RF4 Hub, puis « Rejoindre un ami ». Les précautions de la partie 5 valent aussi pour lui.

### Sur le réseau local

Même chose avec `reseau lan`, l'adresse locale (`192.168.x.y:443`) et cette règle :

```powershell
New-NetFirewallRule -DisplayName "RF4 local (LAN)" -Direction Inbound -Protocol TCP -LocalPort 443,9341 -RemoteAddress LocalSubnet -Action Allow
```

Pour refermer : `.\rf4.cmd reseau solo`, puis `stop` et `start`.

## 7. Dépannage

| Problème | Solution |
|---|---|
| « port 443 déjà utilisé » | Fermez le programme en cause (IIS, VMware, serveur web, serveur de RF4 Hub). Pour le trouver : `netstat -ano \| findstr :443` |
| « port 8080 déjà utilisé » | Changez `http_addr` dans la partie `admin:` de `local/config.yaml`, en gardant `127.0.0.1` |
| Le serveur s'arrête au démarrage | La fin du journal s'affiche. Journal complet : `local/logs/serveur.log`, en partie en chinois |
| Un ami n'atteint pas le serveur | Vérifiez `rf4 statut`, la règle de pare-feu, et que Tailscale est connecté des deux côtés |
| Mot de passe oublié | `rf4 joueur motdepasse NOM` ; celui de la console est dans `local/config.yaml` |
| Les taux semblent sans effet | `rf4 taux`, puis attendez 30 s. Pour le café, changez de plan d'eau et revenez |
| Vous avez modifié le code | `rf4 compiler`, serveur arrêté |

## 8. Revenir en arrière

- **Valeurs d'origine** : `.\rf4.cmd taux origine`, sans toucher au code ni à vos joueurs. `apply-rates` remet le mode boosté.
- **Joueurs** : `.\rf4.cmd restaurer …`
- **Code d'origine** : voir [`backups/original/LISEZMOI.md`](backups/original/LISEZMOI.md).
- **Tout retirer** : `stop.cmd`, puis supprimez le dossier et les règles de pare-feu ajoutées.
