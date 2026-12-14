// What the plush holds: the manifest from the server, the sound files on
// LittleFS, and a little state in NVS.
#pragma once
#include <Arduino.h>

#include <vector>

struct Sound {
  String hash;
  String title;
  size_t size;
  bool cocon;  // plays in a loop, and never comes up by itself
  bool noNap;  // no automatic pause while it plays, and never comes up by itself
};

struct Manifest {
  String version;
  String name;   // as set in the web interface
  String color;  // "miel", "rose", "menthe", "lilas", "ciel" or "nuage"
  bool random = false;
  int pauseAfter = 5;    // minutes, 0 = never
  int shutdownAfter = 10;  // minutes listening after the automatic pause (the nap)
  int idleOff = 1;  // minutes before turning off when nothing happens (paused by hand, no sounds, meter)
  int noise = 1;  // -1 off, else an index into kNoiseMargins (0 = loud only)
  String welcome;  // hash, empty when none
  String goodbye;  // hash, empty when none
  size_t welcomeSize = 0;
  size_t goodbyeSize = 0;
  std::vector<Sound> sounds;

  // Every file the plush must hold: the loop, welcome and goodbye sounds.
  std::vector<Sound> files() const {
    std::vector<Sound> all = sounds;
    if (!welcome.isEmpty()) all.push_back({welcome, "", welcomeSize, false, false});
    if (!goodbye.isEmpty()) all.push_back({goodbye, "", goodbyeSize, false, false});
    return all;
  }
};

namespace storage {

bool begin();

// Reads /m.json. Returns an empty manifest if there is none.
Manifest load();

// Parses a manifest from the server's JSON. False if it is not valid.
bool parse(const String& json, Manifest& m);

// Writes the raw JSON as /m.json.
bool save(const String& json);

String soundPath(const String& hash);
bool has(const String& hash);

// Removes the sound files (and leftover downloads) that m does not use.
void removeUnused(const Manifest& m);

size_t freeBytes();

// Saved state, written only when it changes.
// Where the music is, to go on from there at the next start. Saved only
// when nothing plays (a pause, the nap, turning off): writing to flash
// would crackle the sound.
struct State {
  String sound;      // hash of the current sound
  uint32_t pos = 0;  // where in it, in bytes
  int volume = 1;    // 0 .. kVolumeSteps-1
};
State loadState();
void saveState(const State& s);

// Forgets what the server gave: sounds, manifest, state and the adopted
// server. The Wi-Fi networks stay.
void wipe();

// Erases everything, Wi-Fi networks included: the plush is as new.
void eraseAll();

}  // namespace storage
