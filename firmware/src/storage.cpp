#include "storage.h"

#include <ArduinoJson.h>
#include <LittleFS.h>
#include <Preferences.h>
#include <nvs_flash.h>

#include <algorithm>

namespace storage {

static const char* kManifest = "/m.json";

bool begin() {
  if (!LittleFS.begin(true)) {
    log_e("LittleFS mount failed");
    return false;
  }
  LittleFS.mkdir("/s");
  log_i("LittleFS: %u / %u bytes used", LittleFS.usedBytes(), LittleFS.totalBytes());
  return true;
}

bool parse(const String& json, Manifest& m) {
  JsonDocument doc;
  if (deserializeJson(doc, json)) return false;
  m = Manifest{};
  m.version = doc["version"] | "";
  if (m.version.isEmpty()) return false;
  m.name = doc["nom"] | "";
  m.color = doc["couleur"] | "miel";
  JsonObject st = doc["settings"];
  m.random = String(st["mode"] | "ordre") == "aleatoire";
  m.pauseAfter = st["pause_apres_min"] | 5;
  m.shutdownAfter = st["extinction_apres_min"] | 10;
  m.idleOff = st["inactif_apres_min"] | 1;
  String noise = st["relance_bruit"] | "moyen";
  if (noise == "non") m.noise = -1;
  else if (noise == "gros" || noise == "peu") m.noise = 0;
  else if (noise == "petit") m.noise = 2;
  else m.noise = 1;
  m.welcome = doc["accueil"]["hash"] | "";
  m.goodbye = doc["sortie"]["hash"] | "";
  m.welcomeSize = doc["accueil"]["taille"] | 0;
  m.goodbyeSize = doc["sortie"]["taille"] | 0;
  for (JsonObject s : doc["sons"].as<JsonArray>()) {
    String hash = s["hash"] | "";
    if (hash.length() == 32) m.sounds.push_back({hash, s["titre"] | "", s["taille"] | 0, s["cocon"] | false, s["sans_dodo"] | false});
  }
  return true;
}

Manifest load() {
  Manifest m;
  File f = LittleFS.open(kManifest, "r");
  if (!f) return m;
  String json = f.readString();
  f.close();
  if (!parse(json, m)) {
    log_w("manifest unreadable");
    return Manifest{};
  }
  return m;
}

bool save(const String& json) {
  File f = LittleFS.open("/m.tmp", "w");
  if (!f) return false;
  bool ok = f.print(json) == json.length();
  f.close();
  if (!ok) return false;
  LittleFS.remove(kManifest);
  return LittleFS.rename("/m.tmp", kManifest);
}

// LittleFS names are limited to 32 characters by the image tool: the first 16
// hex digits of the hash are plenty to tell a plush's sounds apart.
String soundPath(const String& hash) { return "/s/" + hash.substring(0, 16) + ".mp3"; }

bool has(const String& hash) { return !hash.isEmpty() && LittleFS.exists(soundPath(hash)); }

void removeUnused(const Manifest& m) {
  std::vector<String> keep;
  for (const Sound& f : m.files()) keep.push_back(soundPath(f.hash));
  std::vector<String> drop;
  File dir = LittleFS.open("/s");
  for (File f = dir.openNextFile(); f; f = dir.openNextFile()) {
    String path = String("/s/") + f.name();
    f.close();
    if (std::find(keep.begin(), keep.end(), path) == keep.end()) drop.push_back(path);
  }
  dir.close();
  for (const String& path : drop) {
    log_i("remove %s", path.c_str());
    LittleFS.remove(path);
  }
}

size_t freeBytes() { return LittleFS.totalBytes() - LittleFS.usedBytes(); }

State loadState() {
  Preferences p;
  p.begin("ronron", true);
  State s;
  s.sound = p.getString("son", "");
  s.pos = p.getUInt("pos", 0);
  s.volume = p.getInt("vol", 1);
  p.end();
  return s;
}

void saveState(const State& s) {
  State old = loadState();
  Preferences p;
  p.begin("ronron", false);
  if (old.sound != s.sound) p.putString("son", s.sound);
  if (old.pos != s.pos) p.putUInt("pos", s.pos);
  if (old.volume != s.volume) p.putInt("vol", s.volume);
  p.end();
}

void wipe() {
  removeUnused(Manifest());
  LittleFS.remove(kManifest);
  Preferences p;
  p.begin("ronron", false);
  p.clear();
  p.end();
}

void eraseAll() {
  LittleFS.format();
  nvs_flash_erase();
  nvs_flash_init();
}

}  // namespace storage
