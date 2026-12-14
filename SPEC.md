# Ronron — spécification

Ronron est une peluche musicale pour enfants : un petit boîtier caché dans la peluche joue en boucle des sons choisis par les parents.

Le projet a deux parties :

1. **Le serveur Ronron** : une application Go avec une interface web Datastar. On la lance d'un double clic, et on choisit les sons et les réglages de chaque peluche.
2. **Le firmware** : il tourne sur la peluche. À l'allumage, il récupère sons et réglages par le Wi-Fi, coupe le Wi-Fi, puis joue.

Le projet est familial et non commercial.

---

## 1. Matériel : M5StickS3 (K150)

| Élément | Détail |
|---|---|
| Puce | ESP32-S3-PICO-1-N8R8, double cœur 240 MHz |
| Mémoire | 8 Mo de flash, 8 Mo de PSRAM, pas de microSD |
| Wi-Fi | 2,4 GHz |
| Audio | Codec ES8311 (haut-parleur et micro), ampli AW8737, haut-parleur 8 Ω 1 W |
| Écran | ST7789P3 1,14", 135 × 240 |
| Alimentation | Puce M5PM1, batterie 250 mAh |
| Boutons | **A** gros bouton en façade, sous l'écran ; **B** milieu du côté droit ; **Alim** en bas du côté gauche |
| Horloge | **Aucune qui tourne éteint** : l'heure se reprend à chaque allumage (voir *Journal*) |

**Flash** : une application de 2 Mo (sans mise à jour par le Wi-Fi), le reste (~5,9 Mo) en LittleFS pour les sons. **Quota : 5 Mo de sons par peluche**, sons d'accueil et de sortie compris, soit environ 11 minutes.

---

## 2. Format audio

Le serveur convertit tous les sons, **en Go pur, sans ffmpeg** :

- en entrée : MP3, WAV, OGG Vorbis, FLAC ;
- en sortie : MP3 **mono, 64 kbit/s, 44,1 kHz**, au **niveau sonore normalisé** ;
- encodage avec `shine-mp3`, pris sur un commit de sa branche `main` : la v0.2.0 a un bug sur le mono (trames qui débordent), corrigé depuis mais pas encore dans une version taguée. Un test vérifie que les trames s'enchaînent.

Le quota compte la taille **après** conversion.

---

## 3. Serveur

### Lancement

- Un seul exécutable, pour Windows, Linux et macOS. Il démarre le serveur HTTP et **ouvre le navigateur** sur l'interface.
- Les données sont dans `ronron-data/`, à côté de l'exécutable.
- Pas de mot de passe : tout reste sur le réseau de la maison.

### Vocabulaire

- **Serveur Ronron** : le programme sur l'ordi (jamais « Ronron » tout seul).
- **Maison** : un endroit, donc à peu près un Wi-Fi.
- **Réveil au bruit** : le micro réagit à un bruit fort, pas spécialement à un enfant.

### Interface

En français, pour des gens qui ne sont pas techniques. **Style** doux et joueur : chaque peluche est un ourson dessiné dans sa couleur, dont la pièce de ventre se remplit avec l'espace utilisé ; les sons forment une « ronde » de galets ; les réglages sont des pastilles à toucher ; les messages s'affichent en bulles.

En haut à droite de chaque page : le nom du serveur Ronron (le nom de l'ordi) et la roue des réglages ; son identifiant s'affiche au survol.

**Accueil**

- Les peluches, chacune avec son nom, sa dernière synchro et son remplissage. Une peluche apparaît **toute seule** à sa première connexion (« Peluche 1 »…) et peut être renommée.
- Une **FAQ** en pastilles, chacune dans une grande fenêtre :
  - **Comment ça marche ?** : la peluche dessinée ; on clique sur un bouton pour voir ses gestes de tous les jours (les gestes à l'allumage sont dans leur propre fiche) ;
  - **La toute première fois** : de la recharge à la première synchro ;
  - **La peluche change de maison ?** : le portail Wi-Fi ;
  - **Changer de serveur Ronron ?** : allumer en tenant le gros bouton ;
  - **Les deux modes d'un son** : 🔁 en boucle et ☀️ pas de dodo, où on les trouve et à quoi ils servent ;
  - **La sieste et le réveil au bruit** : la pause, l'écoute, régler le réveil avec le mètre du micro, les siestes notées (il faut le Wi-Fi à l'allumage) ;
  - **Remettre la peluche à zéro** : *libérer* depuis sa page, ou *tout effacer* sur la peluche.

  **Des fiches courtes**, pour des parents pressés : quelques étapes ou deux cartes côte à côte, une ou deux petites notes, pas de détails techniques.

  **La page d'une peluche reste légère** : pas de longues explications, un petit « ? » à côté des titres ouvre la fiche de FAQ qui va avec. On parle toujours de **🔁 en boucle** et de **☀️ pas de dodo** (dans le manifeste : `cocon` et `sans_dodo`).

**Page d'une peluche**

- **Jauge** de remplissage (Mo sur 5 Mo, durée totale), qui change de couleur près de la limite.
- **La ronde des sons**, dans l'ordre de lecture, réorganisable par glisser-déposer, avec pré-écoute et suppression. Chaque galet a deux interrupteurs : **🔁 en boucle** et **☀️ pas de dodo** (voir *En boucle et pas de dodo*). Une pastille le rappelle sous le titre : « 🔁 en boucle », « ☀️ pas de dodo », ou « 🔁☀️ sans fin » pour les deux.
- **Ajouter un son**, de trois façons :
  - **envoyer un fichier** ;
  - **chercher sur Internet** avec [Openverse](https://openverse.org), sans clé ni compte : chansons de Jamendo, bruits de Freesound et Wikimedia, sous licence libre. Filtre *Tout / Musique / Bruits*, suggestions en français. L'auteur est gardé à titre indicatif ;
  - **enregistrer** au micro du navigateur (voir plus bas).
- Un son qui ferait dépasser le quota est **refusé**, avec un message clair.
- **Son d'accueil** et **son de sortie** : mêmes trois sources, un interrupteur chacun (le fichier reste gardé quand il est coupé).
- **Réglages** :

  | Réglage | Choix | Par défaut |
  |---|---|---|
  | Ordre des sons | Dans l'ordre / Au hasard | Dans l'ordre |
  | Pause après | Jamais / 1 / 5 / 15 / 30 / 45 / 60 min | 5 min |
  | Puis dodo (extinction) après | 1 / 5 / 10 / 20 / 30 min | 10 min |
  | Quand il ne se passe rien, je m'éteins après | 1 / 2 / 5 / 10 / 15 min | 1 min |
  | Relance au bruit | Rien / Très gros bruits (+28 dB) / Pleurs, appels (+22 dB) / Petits bruits (+16 dB) | Pleurs, appels |

  *Puis dodo* est le temps de la sieste : la peluche y reste à l'écoute. *Quand il ne se passe rien* couvre tout le reste (voir *Batterie*). Une petite histoire résume les habitudes, avec les valeurs choisies en couleur.
- **Batterie** : niveau au dernier démarrage, avec sa date.
- **Siestes et réveils**, jour par jour :
  - **la semaine** en 7 pastilles, chacune avec le nombre de siestes 😴 et de réveils au bruit 🔔 ; un clic ouvre le jour, « ‹ » et « › » changent de semaine. Elle s'ouvre sur aujourd'hui (une semaine passée, sur son dernier jour avec une sieste) ;
  - **le jour choisi**, avec une frise **zoomée sur ses siestes** (un quart d'heure autour, une heure au moins) : les siestes en barres, une pastille rose au bout quand un bruit l'a réveillée ;
  - **la liste de ses siestes**, une par ligne : début → fin, durée, et comment elle a fini : 🔔 réveillée par un bruit, 👆 quelqu'un a appuyé, 🌙 endormie pour de bon, ⏻ éteinte (bouton d'allumage ou batterie), ❔ fin pas notée (seulement une marque sur la frise).
  - Les heures sont celles de l'ordi. Une note explique qu'il faut le Wi-Fi à l'allumage.
- **Ce que je sais** : ce que la peluche a dit à sa dernière synchro : ses maisons (📍 sur celle utilisée), son serveur Ronron et, pour les grands, son identifiant, son IP et sa version de firmware.
- **Libérer cette peluche** (avec confirmation) : elle ne l'apprend qu'à son prochain démarrage. En attendant, la demande se voit : bandeau 🕊️ en haut de sa page (le reste grisé), bulle « Bientôt libre ! », mention sur l'accueil. Le bandeau permet de **changer d'avis**, ou d'**effacer la peluche d'ici** si elle ne reviendra jamais (si elle revient quand même, elle réapparaît vide).

**Enregistrement**

- Le navigateur capture le son en PCM (Web Audio) et envoie un WAV : le serveur n'a pas à décoder l'Opus ou l'AAC.
- Les navigateurs n'ouvrent le micro que sur une page sécurisée (HTTPS ou `localhost`). L'enregistrement marche donc sur l'ordi du serveur ; ailleurs, le bouton est grisé et propose d'enregistrer avec le dictaphone du téléphone puis d'envoyer le fichier.

**Page Réglages**

- Nom et identifiant du serveur Ronron.
- Les adresses où ouvrir l'interface depuis un téléphone, marquées 📶 Wi-Fi ou 🔌 câble quand on peut le savoir (sûr sous Linux, d'après le nom de la carte sous Windows, rien sous macOS).
- Le dossier des données.

### Stockage

```
ronron-data/
  sons/<hash>.mp3        # sons convertis, rangés par empreinte (partagés entre peluches)
  peluches/<mac>.json    # nom, couleur, sons, réglages, ce que la peluche a dit
  journal/<mac>.json     # siestes et réveils, tout l'historique (effacé avec la peluche)
  serveur-id             # identité de ce serveur, tirée au hasard une fois
```

### API pour les peluches

- **Port HTTP** 8737 (ou le suivant libre). **Découverte** en UDP broadcast sur le port 41234 : la peluche envoie `RONRON?`, le serveur répond `RONRON <port> <identité>`.
- `GET /api/ping` : répond `ronron <identité>`. La peluche vérifie ainsi qu'une adresse retenue est bien **son** serveur.
- `GET /api/peluches/<mac>/manifest` : enregistre la peluche si elle est nouvelle et renvoie :

  ```json
  {
    "version": "5d244c3d483e",
    "nom": "Peluche 3",
    "couleur": "menthe",
    "settings": {
      "mode": "ordre",
      "pause_apres_min": 5,
      "extinction_apres_min": 10,
      "inactif_apres_min": 1,
      "relance_bruit": "moyen"
    },
    "accueil": { "hash": "ab12…", "taille": 48213 },
    "sortie": { "hash": "ef56…", "taille": 31877 },
    "sons": [
      { "hash": "cd34…", "titre": "Berceuse", "taille": 812345 },
      { "hash": "9f01…", "titre": "Pluie", "taille": 402311, "cocon": true },
      { "hash": "77ab…", "titre": "Une souris verte", "taille": 120044, "sans_dodo": true }
    ]
  }
  ```

  `accueil` et `sortie` sont absents quand ils sont coupés ou vides. La peluche envoie dans des en-têtes sa batterie (`X-Ronron-Batterie`), son firmware (`X-Ronron-Firmware`), la version qu'elle a (`X-Ronron-Version`), ses Wi-Fi retenus (`X-Ronron-Wifi`, encodés en pourcent, séparés par des virgules), celui utilisé (`X-Ronron-Reseau`) et le serveur qu'elle a adopté (`X-Ronron-Serveur`). La réponse donne l'heure (`X-Ronron-Heure`, secondes unix). Une peluche en cours de libération reçoit **410** et sa fiche est effacée.
- `GET /api/sons/<hash>.mp3` : un son, avec les requêtes `Range`.
- `POST /api/peluches/<mac>/journal` : les événements notés, un par ligne, `<heure unix> <type>` : `S` début de sieste ; pour sa fin, `R` réveil au bruit, `E` un bouton, `O` endormie pour de bon, `X` coupée. Réponse 204 une fois enregistrés. Le serveur ignore ceux qu'il a déjà, et les dates avant 2025 ou dans le futur.
- `POST /api/peluches/<mac>/synchro?version=<version>` : la peluche a tous les fichiers de cette version ; elle passe « à jour » dans l'interface.

---

## 4. Firmware

### Démarrage

1. **Son d'accueil** tout de suite, s'il existe : on entend que la peluche est allumée. La suite se fait pendant qu'il joue (le son est décodé sur un cœur, le Wi-Fi tourne sur l'autre).
2. **Wi-Fi** : le dernier réseau utilisé, directement (~1,5 s) ; sinon un balayage choisit le réseau connu le plus fort. Dès la connexion, la peluche demande l'heure sur Internet (NTP).
3. **Serveur** : la dernière adresse retenue, puis le broadcast UDP (3 essais de 0,5 s). **Le serveur est souvent éteint** : ce cas reste rapide, la musique démarre ~5 s après l'allumage.
4. **Synchro** :
   - envoyer le journal des siestes ;
   - récupérer le manifeste, puis **seulement les sons nouveaux ou modifiés** : chacun est reçu en entier en PSRAM sur 4 connexions en parallèle (requêtes `Range`), puis écrit d'un coup dans un fichier temporaire renommé à la fin. Wi-Fi sans économie d'énergie pendant ce temps. Mesuré : un son de 480 Ko ≈ 4 à 7 s de réception + 6,5 s d'écriture ;
   - supprimer les sons qui ne sont plus listés, enregistrer le manifeste **seulement si tout s'est bien passé** (sinon l'ancien état reste, cohérent) ;
   - **écrire en flash bloque les deux cœurs** et ferait craquer le son : quand il y a quelque chose à écrire, la peluche attend la fin du son d'accueil (« J'écoute la fin de mon bonjour »).
5. **Coupure du Wi-Fi**, après au plus 5 s d'attente de l'heure (mesuré : elle arrive ~4,5 s après la connexion, souvent pendant la recherche du serveur).
6. **Lecture**, dès la fin du son d'accueil.

Sans Wi-Fi ou sans serveur, la peluche joue ce qu'elle a déjà.

**Écran de démarrage** : le titre « Démarrage » en gras, l'étape en cours dessous (« Je cherche le Wi-Fi », « Je cherche mon serveur », « Je reçois mes sons — Son 2 / 3 : 45 % »…), et une barre qui avance jusqu'à la fin de la synchro.

### Un seul serveur par peluche

- À sa première synchro, la peluche **adopte** le premier serveur trouvé et garde son identité. Elle ignore ensuite les autres : si elle ne trouve qu'eux, elle affiche « Pas mon serveur » et joue ses sons.
- **Allumer en tenant A** : elle oublie son serveur et adopte le prochain trouvé.
- **Libération** : sur le 410, elle efface ses sons, son manifeste et son état (elle **garde ses Wi-Fi**), affiche « Je suis libre ! » et cherche aussitôt un autre serveur. Elle **refuse pour toujours** celui qui l'a libérée ; allumer en tenant A ou tout effacer lève ce refus.

### Mode configuration Wi-Fi

- Il s'ouvre si **aucun réseau n'est enregistré**, ou si on **tient B** à l'allumage. Des réseaux enregistrés mais absents (en voyage) ne l'ouvrent pas : la peluche joue.
- La peluche crée un point d'accès « Ronron-XXXX » avec un portail captif ; on choisit le réseau avec un téléphone. Elle retient **plusieurs réseaux**.
- Sans réglage pendant 5 minutes, le portail se ferme et la peluche joue.

### Boutons

| Bouton | Clic | Double clic | Appui 2 s |
|---|---|---|---|
| **A** | Lecture / pause (reprend où le son s'était arrêté) | Son suivant de la liste, sons 🔁 et ☀️ compris | « Bonne nuit » : son de sortie, puis extinction |
| **B** | Volume au cran suivant (4 crans, de −18 à 0 dB) | Ouvre / ferme le mètre du micro | — |
| **Alim** | Allumer / redémarrer (donc synchroniser) | Éteindre, sans son | — |

À l'allumage :

- **tenir B** : mode configuration Wi-Fi ;
- **tenir A** : changer de serveur Ronron ;
- **tenir A et B** : **tout effacer**, Wi-Fi compris, après un compte à rebours de 3 s (lâcher avant annule). Volontairement impossible depuis le web : sans Wi-Fi, il faut la peluche en main. Le serveur garde sa fiche et lui renverra ses sons.

Le bouton Alim est invisible pour le firmware : la M5PM1 coupe le courant directement. Le son de sortie ne passe donc que par l'appui de 2 s sur A.

### Lecture

- Elle démarre seule et tourne en boucle, dans l'ordre ou au hasard.
- **Reprise** : au rallumage, la peluche repart sur le dernier son joué, **là où il en était**, quel qu'il soit. Si ce son n'est plus dans la liste, elle repart du premier.
- Le son, la position et le volume sont gardés en NVS **seulement dans un moment silencieux** (pause, veille, extinction par « bonne nuit » ou automatique) : écrire en flash pendant la lecture fait craquer le son. Le bouton Alim étant invisible pour le firmware, éteindre avec lui perd ce qui a changé depuis le dernier moment silencieux.

### En boucle et pas de dodo

Deux interrupteurs par son, qui se combinent. Un son qui a l'un ou l'autre **sort de la boucle** : le passage automatique ne le choisit jamais, on y arrive (et on en sort) au double clic sur A.

| | Le son se répète | La pause automatique | Pour… |
|---|---|---|---|
| 🔁 en boucle | oui | s'applique | un bruit doux pour s'endormir |
| ☀️ pas de dodo | non : à la fin, la peluche **se met en pause** (puis s'éteint après *Quand il ne se passe rien*) ; un clic le rejoue | ne s'applique pas | une comptine qu'on écoute |
| 🔁 + ☀️ | oui | ne s'applique pas : il joue **sans fin**, jusqu'à un appui ou la batterie vide | une chanson en boucle |

- Si tous les sons sont à part, la boucle est vide : la peluche joue le premier son de la liste.
- À l'écran : un son en boucle a un bouton violet et un anneau terminé par une flèche ; un son « pas de dodo » a un petit soleil à côté de son numéro.

### Fondus

- **Fondu enchaîné de 3 s** entre deux sons, les deux sons jouant ensemble sur deux canaux du haut-parleur. Les sons de moins de 9 s s'enchaînent sans fondu.
- 0,6 s sur « son suivant », 0,4 s sur pause et reprise, 8 s pour la pause automatique, 2,5 s d'entrée quand un bruit relance la musique.
- **Contre les craquements** :
  - rien n'est écrit en flash pendant la lecture (voir *Reprise*) : avant, le numéro du son était enregistré à chaque fondu ;
  - M5.Speaker ne garde qu'un tampon d'avance par canal, seule marge quand l'autre son se décode : les tampons sont envoyés en **mono** (les sons le sont) et longs (~93 ms) ;
  - le fichier suivant s'ouvre sans bloquer le son qui joue, et la fin de l'ancien son (presque muette) est coupée au lieu d'être attendue.

### Écran

- Éteint par défaut ; il s'allume à chaque appui (son, volume, lecture ou pause, batterie) pendant 6 s.
- Un **bandeau de la couleur de la peluche** porte son nom.
- Autour du bouton lecture/pause, un **anneau** se remplit au fil du son.
- En bas, en petit : *pause après* et *dodo après* (les valeurs choisies), et le volume en 4 barres.

### Pause automatique et veille

1. Au bout de *Pause après* minutes sans appui, la musique s'arrête avec un fondu de 8 s (jamais sur un son « pas de dodo »).
2. **Veille d'écoute** pendant *Puis dodo* :
   - l'ampli est coupé ; si *Relance au bruit* est activé, un bruit qui dépasse le bruit de fond de la pièce de la marge choisie, pendant au moins 0,1 s, **relance la musique** et le compteur ;
   - **écoute par cycles**, pour la batterie : en continu les 2 premières minutes (la peluche y apprend le bruit de fond), puis toutes les 20 s : le micro se rallume, attend 0,8 s qu'il se calme (mesuré : ~450 ms), écoute 3 s et se coupe. Un pleur est entendu en 20 s au pire. Le bruit de fond n'est pas réappris à chaque reprise, pour qu'un pleur ne le devienne pas ;
   - sans bruit, la peluche **s'éteint**, sans son de sortie.
3. Un appui sur A relance aussi la musique.

**Pause à la main** : le micro n'écoute pas, et la peluche s'éteint après *Quand il ne se passe rien*.

### Journal des siestes

- La peluche note dans `/j.txt` le début de chaque veille (`S`) et sa fin : réveil au bruit (`R`), un bouton (`E`), ou la fin de *Puis dodo*, quand elle s'éteint toute seule (`O`). Ouvrir le mètre du micro ne coupe pas la sieste.
- **Coupée en pleine sieste** (bouton d'allumage, que le firmware ne voit pas, ou batterie vide) : pendant la veille, elle note « je dors toujours » chaque minute (en NVS, rien ne joue). Au démarrage suivant, une sieste restée ouverte est fermée à cette dernière minute (`X`).
- **L'heure** : sans horloge qui tourne éteinte, elle vient d'Internet (NTP : `pool.ntp.org`, `time.cloudflare.com`) à chaque allumage avec Wi-Fi, **sans besoin du serveur Ronron**, ou du serveur s'il répond. Elle est en UTC et se perd à l'extinction. **Sans Wi-Fi à l'allumage, rien n'est noté**, plutôt qu'une date fausse.
- Le journal attend sur la peluche jusqu'à ce qu'elle retrouve son serveur. Il n'est effacé qu'après la réponse 204, une fois le son d'accueil fini. Au plus ~2 000 événements (26 Ko) : au-delà, la plus vieille moitié part.

### Mètre du micro

- **Double clic sur B**, à tout moment : un écran plein montre ce que le micro entend, le bruit de fond et les 3 niveaux de relance (celui choisi en gras). Un bruit qui dépasse le niveau choisi affiche « Ça me réveillerait ! » et est compté.
- La musique s'arrête pendant ce temps (haut-parleur et micro ne marchent pas ensemble).
- Un nouveau double clic revient où on en était.

### Batterie

- **Rien n'attend sans limite.** La veille s'éteint après *Puis dodo*. Tout le reste s'éteint après *Quand il ne se passe rien*, avec « Bonne nuit ! » : la pause à la main, une peluche sans aucun son, le mètre du micro, un son qui refuse de se lancer. Un appui relance le compte. Seule la lecture continue sans fin : pause automatique sur « Jamais », ou un son 🔁☀️.
- Le **Wi-Fi est coupé** après la synchro ; le Bluetooth n'est jamais allumé.
- Le processeur passe ensuite de 240 à **80 MHz**.
- En pause, l'**ampli** se coupe 1,5 s après le fondu, et l'**écran** est éteint hors appui.
- En pause, écran éteint et micro coupé, le processeur dort en **sommeil léger** ; il se réveille à l'appui sur A ou B, à la prochaine écoute ou à l'heure de s'éteindre. Branchée en USB, la peluche ne dort pas : le sommeil couperait la liaison et empêcherait de la flasher.
