# Ronron 🧸

Une peluche musicale pour enfants. Un petit boîtier caché dans la peluche joue les sons choisis par les parents depuis une page web : comptines, berceuses, pluie, la voix de mamie…

- **Le serveur** tourne sur l'ordi de la maison. On le lance d'un double clic, et le navigateur s'ouvre sur l'interface.
- **La peluche** se met à jour par le Wi-Fi à chaque allumage, puis coupe le Wi-Fi et joue ses sons. Hors de la maison, elle joue ce qu'elle a déjà.

Ce qu'elle sait faire :

- jouer ses sons en boucle, dans l'ordre ou au hasard, avec des fondus entre eux ;
- des sons en boucle pour bercer toute la nuit, et des comptines « pas de dodo » qu'on écoute jusqu'au bout ;
- un son d'accueil à l'allumage et un son d'au revoir ;
- se mettre en pause toute seule, écouter, et relancer la musique si l'enfant pleure ;
- s'éteindre toute seule quand il ne se passe plus rien ;
- noter les siestes et les réveils, à voir sur sa page ;
- plusieurs peluches et plusieurs maisons, sans mot de passe.

![L'interface web : la page d'une peluche et sa ronde de sons](docs/capture.png)

Tous les détails (règles, API, comportements) sont dans [SPEC.md](SPEC.md).

## Le matériel

Un **M5StickS3** (réf. K150) de M5Stack :

- ESP32-S3, 8 Mo de flash, 8 Mo de PSRAM ;
- haut-parleur et micro (codec ES8311), écran 135 × 240, batterie ;
- 3 boutons : le gros bouton en façade, un bouton sur le côté droit, le bouton d'allumage sur le côté gauche ;
- un câble **USB-C** (données, pas seulement charge) pour le flasher.

## Lancer le serveur

**Pour tout le monde** : télécharger le programme de son système sur la [page des versions](https://github.com/lobre/ronron/releases/latest), puis le lancer.

| Système | Fichier | Pour le lancer |
|---|---|---|
| Windows | `ronron-windows.exe` | Double-cliquer. Si Windows prévient, « Informations complémentaires » puis « Exécuter quand même ». Accepter le pare-feu, pour que les peluches trouvent le serveur. |
| macOS (Apple Silicon : M1, M2…) | `ronron-macos.tar.gz` | Double-cliquer pour le décompresser, puis **clic droit sur `ronron-macos` → Ouvrir** la première fois (le programme n'est pas signé par Apple). |
| macOS (Intel) | `ronron-macos-intel.tar.gz` | Pareil. |
| Linux | `ronron-linux.tar.gz` (`-arm64` pour un Raspberry Pi) | Décompresser, puis lancer `./ronron-linux`. |

Le navigateur s'ouvre sur http://localhost:8737. Si Ronron tourne déjà, le relancer rouvre juste la page. Les données vont dans `ronron-data/`, à côté du programme. Laisser la fenêtre ouverte pendant que les peluches se mettent à jour.

**Pour développer** (Go 1.26) :

```bash
make run    # lance le serveur avec ./ronron-data
make test   # tests
make dist   # programmes Windows, Linux et macOS dans dist/
make release  # les fichiers d'une version GitHub dans dist/release/
```

Options : `-port 8737`, `-data <dossier>`, `-no-browser`.

L'ordi et la peluche doivent être sur le même Wi-Fi. La peluche trouve le serveur par une annonce UDP (port 41234), puis lui parle en HTTP (port 8737).

## Flasher la peluche

Le firmware est dans `firmware/`, avec [PlatformIO](https://platformio.org).

**1. Installer PlatformIO** (une seule fois) :

```bash
pipx install platformio
```

Sous Linux, l'utilisateur doit avoir accès au port série :

```bash
sudo usermod -aG dialout $USER
```

Puis se déconnecter et se reconnecter.

**2. Brancher le M5StickS3** en USB-C.

La toute première fois, il tourne encore le firmware d'usine, qui ne se laisse pas flasher tout seul. Il faut le mettre en mode téléchargement : maintenir le bouton d'allumage environ 2 s, jusqu'à ce que la LED verte clignote. L'écran reste noir, c'est normal. Ensuite, ce n'est plus nécessaire : le firmware Ronron redémarre tout seul en mode téléchargement.

**3. Flasher** :

```bash
cd firmware
pio run -t upload
```

La première compilation télécharge les outils et les bibliothèques. C'est long une fois, puis une vingtaine de secondes. Pour lire les messages de la peluche : `pio device monitor`.

**4. Première mise en route** : la peluche n'a pas encore de Wi-Fi, donc elle crée le sien, **« Ronron-XXXX »**.

1. Se connecter dessus avec un téléphone.
2. Choisir le Wi-Fi de la maison sur la page qui s'ouvre.
3. La peluche redémarre, trouve le serveur et apparaît dans l'interface.

Elle adopte ce serveur. Les autres serveurs Ronron du réseau sont ignorés.

> 💡 Avant le tout premier flash, on peut garder une copie du firmware d'usine :
> `esptool.py --chip esp32s3 -b 2000000 read_flash 0 0x800000 usine.bin`

### Autres firmwares

| Commande | Rôle |
|---|---|
| `pio run -e mictest -t upload` | Écran de test du micro, pour régler les seuils de bruit |

Le dossier `firmware/diag/` garde un petit firmware de diagnostic : mémoire, batterie, boutons.

## Organisation

| Dossier | Rôle |
|---|---|
| `internal/audio` | Conversion en Go pur : MP3/WAV/OGG/FLAC vers MP3 mono 64 kbit/s, normalisé |
| `internal/store` | Peluches, sons, quota de 5 Mo, manifeste, sauvegarde JSON |
| `internal/openverse` | Recherche de sons libres avec Openverse, sans clé |
| `internal/web` | Interface [Datastar](https://data-star.dev), API des peluches, découverte UDP |
| `firmware/src` | Firmware : lecture avec fondus, en boucle et pas de dodo, Wi-Fi, synchro, micro, écran |

### Tester sans peluche

```bash
# une "peluche" se connecte et récupère son manifeste
curl -H 'X-Ronron-Batterie: 80' localhost:8737/api/peluches/AA:BB:CC:DD:EE:01/manifest
```
