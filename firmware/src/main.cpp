// Ronron — a musical plush on an M5StickS3.
//
// At start-up it syncs its sounds over Wi-Fi, then plays them in a loop with
// crossfades. Buttons:
//   A (big front button): click = play/pause, double click = next sound,
//                         hold 2 s = goodbye sound, then power off.
//   B (side button):      click = next volume step (wraps to the lowest).
// The power button is handled by the power chip alone: click = restart,
// double click = off (silent).
//
// Going to sleep, in two stages: after "pause après" minutes without a
// button press, the music fades out (automatic pause). Then, for
// "extinction après" minutes, the microphone listens: a noise brings the
// music back, otherwise the plush turns itself off.
#include <LittleFS.h>
#include <driver/gpio.h>
#include <esp_sleep.h>
#include <M5Unified.h>

#include <algorithm>

#include "config.h"
#include "journal.h"
#include "player.h"
#include "net.h"
#include "noise.h"
#include "portal.h"
#include "storage.h"
#include "ui.h"

namespace {

Manifest manifest;
storage::State state;
// The sounds on flash, as indexes into manifest.sounds, in list order. A
// double click on A walks through all of them. A "cocon" sound loops on
// itself; a "no nap" one is never paused automatically (a nursery rhyme to
// listen to). Sounds with either never come up by itself: the others flow
// from one to the next, in list or random order.
std::vector<int> avail;
std::vector<int> flow;  // positions in avail of the flowing sounds, in playing order
int cur = 0;            // position in avail
enum class Mode { Playing, Paused, Standby, Meter };
Mode mode = Mode::Playing;
bool inWelcome = false;
bool fadingToSleep = false;  // automatic pause: fading out
bool micOn = false;
bool micResting = false;  // standby, between two bursts of listening
bool napOpen = false;     // a nap is noted in the journal, its end not yet
uint32_t micSince = 0;    // when the mic last started
uint32_t burstAt = 0;     // when the resting mic starts again
uint32_t standbyAt = 0;
uint32_t aliveAt = 0;  // last "still napping" note
uint32_t lastActivity = 0;  // last button press or resume
uint32_t offAt = 0;         // power off time while paused
Mode beforeMeter = Mode::Playing;  // where to go back when the meter closes
bool speakerOn = true;
uint32_t pausedAt = 0;
int meterHits = 0;
uint32_t hitUntil = 0;
String note;             // a short message shown instead of the title...
uint32_t noteUntil = 0;  // ...until then
bool holdDone = false;
// Where the music stopped, to go on from there: the sound and the byte.
int resumeSound = -1;
uint32_t resumeAt = 0;  // the 2 s hold already handled for this press

// Milliseconds since t, never negative: t may have been set after the loop
// read the clock (a button press resumes, and notes the time, later on).
uint32_t since(uint32_t t) {
  int32_t d = (int32_t)(millis() - t);
  return d > 0 ? d : 0;
}

int currentSound() { return avail.empty() ? -1 : avail[cur]; }
bool currentIsCocon() {
  int i = currentSound();
  return i >= 0 && manifest.sounds[i].cocon;
}
bool currentIsNoNap() {
  int i = currentSound();
  return i >= 0 && manifest.sounds[i].noNap;
}
// A "no nap" sound that does not loop: it plays once, then the plush pauses.
bool currentPlaysOnce() { return currentIsNoNap() && !currentIsCocon(); }

void setVolume() { M5.Speaker.setVolume(kVolumeTable[state.volume]); }

// The sound and the volume changed: saved at the next quiet moment.
bool stateDirty = false;

// Saves where the music is. Only when nothing plays: writing to flash
// stalls both cores, and would crackle the sound (it did, at each
// crossfade). Turning off with the power button cannot be seen by the
// firmware: what changed since the last quiet moment is then lost.
void saveSpot() {
  int i = currentSound();
  if (i < 0) return;
  state.sound = manifest.sounds[i].hash;
  state.pos = (resumeSound == i) ? resumeAt : 0;
  storage::saveState(state);
  stateDirty = false;
}

void shuffleFlow() {
  for (int i = flow.size() - 1; i > 0; --i) std::swap(flow[i], flow[random(i + 1)]);
}

// Builds the lists from the sounds actually on flash, starting with the
// sound playing when the plush turned off, where it was.
void buildOrder() {
  avail.clear();
  flow.clear();
  for (int i = 0; i < (int)manifest.sounds.size(); ++i)
    if (storage::has(manifest.sounds[i].hash)) {
      if (!manifest.sounds[i].cocon && !manifest.sounds[i].noNap) flow.push_back(avail.size());
      avail.push_back(i);
    }
  cur = 0;
  if (avail.empty()) return;
  if (manifest.random) shuffleFlow();
  // The sound playing when the plush turned off, where it was.
  auto it = std::find_if(avail.begin(), avail.end(), [](int i) { return manifest.sounds[i].hash == state.sound; });
  if (it != avail.end()) {
    cur = it - avail.begin();
    if (state.pos > 0) {
      resumeSound = *it;
      resumeAt = state.pos;
    }
  } else if (manifest.random && !flow.empty()) {
    cur = flow[0];
  }
}

ui::View view() {
  ui::View v;
  v.paused = mode != Mode::Playing || fadingToSleep;
  if (fadingToSleep) v.status = "Je fais une pause...";
  else if (mode == Mode::Standby) v.status = micOn ? "Je dors... j'ecoute" : "Je dors...";
  v.pos = cur;
  v.count = avail.size();
  v.cocon = currentIsCocon() && !inWelcome;
  v.noNap = currentIsNoNap() && !inWelcome;
  uint32_t now = millis();
  if ((int32_t)(noteUntil - now) > 0) v.status = note;
  v.pauseMin = manifest.pauseAfter;
  v.offMin = manifest.shutdownAfter;
  if (!inWelcome) {
    if (mode == Mode::Playing && !fadingToSleep) v.progress = player::progress();
    else if (resumeSound == currentSound() && currentSound() >= 0) {
      size_t size = manifest.sounds[currentSound()].size;
      if (size > 0) v.progress = (float)resumeAt / size;
    }
  }
  if (!avail.empty()) v.title = manifest.sounds[currentSound()].title;
  if (inWelcome) v.title = "Bonjour !";
  v.volume = state.volume;
  // The gauge wobbles by a percent or two from one reading to the next:
  // read it every 30 s and smooth it, so the screen stays calm.
  static int battery = -1;
  static bool charging = false;
  static uint32_t batteryAt = 0;
  if (battery < 0 || since(batteryAt) > 30000) {
    int raw = M5.Power.getBatteryLevel();
    battery = battery < 0 ? raw : (battery * 3 + raw + 2) / 4;
    charging = M5.Power.isCharging();
    batteryAt = millis();
  }
  v.battery = battery;
  v.charging = charging;
  return v;
}

// When nothing happens (paused by hand, no sounds, the meter, a broken
// file), the plush turns off after this delay without a press. The nap
// after the automatic pause has its own, longer delay.
uint32_t idleOffMs() { return max(1, manifest.idleOff) * 60000UL; }
void armOff() { offAt = millis() + idleOffMs(); }

// Starts the current sound; fadeMs crossfades from what was playing. After
// a pause, the same sound goes on where it stopped.
void playCurrent(uint32_t fadeMs = 0) {
  int i = currentSound();
  if (i < 0) return;
  journal::flush();  // nothing plays yet: flash may be written
  inWelcome = false;
  uint32_t offset = (i == resumeSound) ? resumeAt : 0;
  resumeSound = -1;
  if (!player::play(storage::soundPath(manifest.sounds[i].hash), fadeMs, offset)) {
    mode = Mode::Paused;  // a broken file: wait for a press, or turn off later
    pausedAt = millis();
    armOff();
  }
  stateDirty = true;
}

// Notes where the music is, before it stops for a pause.
void markResume() {
  if (inWelcome || !player::isPlaying()) return;
  resumeSound = currentSound();
  resumeAt = player::position();
}

// The sound that comes by itself: the same one when it loops, otherwise the
// next flowing sound.
void next(uint32_t fadeMs = 0) {
  if (avail.empty()) return;
  if (!currentIsCocon() && !flow.empty()) {
    auto it = std::find(flow.begin(), flow.end(), cur);
    size_t k = it == flow.end() ? 0 : (it - flow.begin()) + 1;
    if (k >= flow.size()) {
      k = 0;
      if (manifest.random && flow.size() > 1) {
        do shuffleFlow(); while (flow[0] == cur);
      }
    }
    cur = flow[k];
  }
  playCurrent(fadeMs);
}

// A double click on A: the next sound in the list, whatever it is.
void skip() {
  resumeSound = -1;
  if (avail.empty()) return;
  if (++cur >= (int)avail.size()) cur = 0;
}

void micOff() {
  if (!micOn) return;
  noise::end();  // starts the speaker again
  micOn = false;
  speakerOn = true;
  setVolume();
}

// The amplifier is off during quiet pauses; it comes back before a sound.
void speakerUp() {
  if (speakerOn || micOn) return;
  M5.Speaker.begin();
  speakerOn = true;
  setVolume();
}

// The nap noted in the journal ends: 'R' a noise woke the plush up, 'E'
// anything else (a button, turning off).
void endNap(char kind) {
  if (!napOpen) return;
  napOpen = false;
  journal::note(kind);
}

void resume(uint32_t fadeMs) {
  endNap('E');  // before the music: writing to flash would crackle it
  micOff();
  micResting = false;
  speakerUp();
  mode = Mode::Playing;
  fadingToSleep = false;
  lastActivity = millis();
  playCurrent(fadeMs);
}

void pauseByHand() {
  markResume();
  player::stop(kPauseFadeMs);
  mode = Mode::Paused;
  pausedAt = millis();
  armOff();
}

// The automatic pause has faded out: listen, then turn off.
void enterStandby() {
  fadingToSleep = false;
  mode = Mode::Standby;
  offAt = millis() + manifest.shutdownAfter * 60000UL;
  pausedAt = millis();
  standbyAt = millis();
  aliveAt = millis();
  micResting = false;
  // Back from the meter, the same nap goes on.
  if (!napOpen) {
    journal::note('S');
    journal::alive();  // cut in its first minute, it still gets an end
    napOpen = true;
  }
  if (manifest.noise >= 0) {
    noise::begin(kNoiseMargins[manifest.noise]);
    micOn = true;
    micSince = millis();
    speakerOn = false;
  }
  log_i("standby: off in %d min, noise level %d", manifest.shutdownAfter, manifest.noise);
  ui::show(view());
  ui::stayOn(10000);
}

// Plugged in (charging, or on the computer): no light sleep, which would
// cut the USB link and keep the plush from being flashed.
bool onUsb() {
  static bool usb = false;
  static uint32_t checkedAt = 0;
  if (checkedAt == 0 || since(checkedAt) > 2000) {
    usb = M5.Power.getVBUSVoltage() > 4000;  // millivolts
    checkedAt = millis();
  }
  return usb;
}

// Sleeps lightly until a button goes down or ms pass: during a quiet pause
// there is nothing to do, and the processor then uses almost nothing.
void lightSleep(uint32_t ms) {
  const gpio_num_t buttons[] = {GPIO_NUM_11, GPIO_NUM_12};  // A and B, low when pressed
  for (gpio_num_t b : buttons) gpio_wakeup_enable(b, GPIO_INTR_LOW_LEVEL);
  esp_sleep_enable_gpio_wakeup();
  esp_sleep_enable_timer_wakeup((uint64_t)min<uint32_t>(ms, 60000) * 1000);
  esp_light_sleep_start();
  for (gpio_num_t b : buttons) gpio_wakeup_disable(b);
  esp_sleep_disable_wakeup_source(ESP_SLEEP_WAKEUP_ALL);
}

// The meter: a double click on B shows, full screen, what the microphone
// hears and the three thresholds, to choose the noise setting. The music
// stops meanwhile (the StickS3 cannot use speaker and mic together).
void openMeter() {
  beforeMeter = (mode == Mode::Playing && fadingToSleep) ? Mode::Standby : mode;
  if (!fadingToSleep) markResume();
  player::stop();
  fadingToSleep = false;
  if (micOn) noise::end();
  speakerUp();  // noise::begin() expects it on
  noise::begin(kNoiseMargins[manifest.noise >= 0 ? manifest.noise : 1]);
  micOn = true;
  speakerOn = false;
  micResting = false;
  mode = Mode::Meter;
  meterHits = 0;
  log_i("meter on");
}

void closeMeter() {
  micOff();
  lastActivity = millis();
  log_i("meter off");
  switch (beforeMeter) {
    case Mode::Standby: mode = Mode::Playing; enterStandby(); break;
    case Mode::Paused:
      mode = Mode::Paused;
      pausedAt = millis();
      armOff();
      ui::show(view());
      break;
    default: resume(kPauseFadeMs); ui::show(view(), ui::Anim::PlayPause); break;
  }
}

void drawMeter() {
  ui::Meter m;
  m.level = noise::level();
  m.background = noise::background();
  m.choice = manifest.noise;
  m.hit = millis() < hitUntil;
  m.hits = meterHits;
  ui::meter(m);
}

// Crossfading needs enough of the sound: very short ones just play through.
bool longEnoughToCrossfade() {
  int i = currentSound();
  return i >= 0 && manifest.sounds[i].size / 8 > 3 * kCrossfadeMs;  // 8 bytes per ms
}

void goodbye() {
  markResume();
  endNap('E');
  micOff();
  speakerUp();
  player::stop();
  saveSpot();  // the next start goes on from here
  ui::off();
  if (storage::has(manifest.goodbye)) {
    player::play(storage::soundPath(manifest.goodbye));
    uint32_t until = millis() + 20000;
    while (player::isPlaying() && millis() < until) delay(20);
  } else {
    M5.Speaker.tone(660, 120);
    delay(150);
    M5.Speaker.tone(440, 220);
    delay(300);
  }
  while (M5.Speaker.isPlaying()) delay(10);
  M5.Power.powerOff();
}

// A start-up screen: the bold title stays, the step changes under it, and
// the bar fills up to the end of the sync.
void step(const String& line, float progress) { ui::message("Demarrage", line, progress); }

// The welcome sound plays during the start-up sync. Sync writes to flash only
// once it has ended: writing stalls both cores and would make it crackle.
void waitWelcome() {
  if (!inWelcome || !player::isPlaying()) return;
  step("Du nouveau ! J'ecoute la fin de mon bonjour", 0.7f);
  uint32_t until = millis() + 30000;
  while (player::isPlaying() && millis() < until) delay(20);
}

// Both buttons held while starting: after a countdown, the plush erases
// everything, Wi-Fi included, and starts again as new. Letting go before the
// end keeps everything. It needs the plush in hand: no web button does it.
void askFullReset() {
  uint32_t start = millis();
  int shown = -1;
  while (M5.BtnA.isPressed() && M5.BtnB.isPressed() && since(start) < kFullResetMs) {
    int left = (kFullResetMs - since(start) + 999) / 1000;
    if (left != shown) {
      shown = left;
      ui::message("Tout effacer ?", "Garde les deux boutons appuyes.", -1, String(left));
    }
    delay(20);
    M5.update();
  }
  bool erase = since(start) >= kFullResetMs;
  if (erase) {
    ui::message("J'efface tout...");
    log_w("full reset");
    storage::eraseAll();
    ui::setIdentity("", "");
    ui::message("Tout est efface !", "Lache les boutons : je redemarre comme neuve.");
  } else {
    ui::message("On garde tout", "Ouf !");
  }
  while (M5.BtnA.isPressed() || M5.BtnB.isPressed()) {
    delay(20);
    M5.update();
  }
  delay(1000);
  if (erase) ESP.restart();
}

// The server released the plush from its page: it forgets that server and
// all it gave (sounds, settings, place in the list), and keeps its Wi-Fi.
void becomeFree() {
  player::stop();  // the welcome sound may be playing: its file goes away
  player::takeFinished();
  inWelcome = false;
  storage::wipe();
  journal::clear();
  manifest = Manifest();
  state = storage::loadState();
  setVolume();
  ui::setIdentity("", "");
  log_i("released by the server");
  ui::message("Je suis libre !", "J'ai tout oublie. Je cherche un autre serveur.");
  delay(2500);
}

// Turns off without the goodbye sound: the delay without a press is over.
void powerOffQuietly(const String& why = "Je m'endors.") {
  log_i("idle: power off");
  markResume();
  endNap('O');  // nobody pressed: asleep for good
  micOff();
  player::stop();
  saveSpot();
  ui::message("Bonne nuit !", why);
  delay(2500);
  ui::off();
  M5.Power.powerOff();
}

// Start-up sync: Wi-Fi, find the computer, fetch what changed. Any failure
// just leaves the sounds already on flash. again: the plush has just been
// released, and looks for another server.
void syncFromServer(bool again = false) {
  if (!again) {
    step("Je cherche le Wi-Fi", 0.15f);
    if (!net::connect()) {
      step("Pas de Wi-Fi. Je joue les sons que j'ai deja.", 1);
      delay(700);
      return;
    }
    journal::startNtp();  // the time, for the naps: even with no Ronron server
    step("Je cherche mon serveur", 0.4f);
  }
  String base;
  net::Found found = net::findServer(base);
  if (found == net::Found::OtherOnly && net::isFree()) {
    // Only the server that released it answers: it stays free.
    ui::message("Je suis libre !", "Pour revenir : allume-moi en tenant le gros bouton.");
    delay(4000);
    return;
  }
  if (found == net::Found::OtherOnly) {
    ui::message("Pas mon serveur", "Pour changer, allume-moi en tenant le gros bouton.");
    delay(4000);
    return;
  }
  if (found == net::Found::None) {
    if (again) step("Pas d'autre serveur pour l'instant.", 1);
    else step("Serveur introuvable. Je joue les sons que j'ai deja.", 1);
    delay(again ? 2500 : 700);
    return;
  }
  step("Je regarde s'il y a du nouveau", 0.65f);
  Manifest before = manifest;
  static int received;
  received = 0;
  net::Sync result = net::sync(base, manifest, [](int file, int files, float filePart, float allPart) {
    // Redrawn at most 4 times a second, and at each new sound.
    static uint32_t drawn = 0;
    static int lastFile = 0;
    received = files;
    if (file == lastFile && filePart < 1 && millis() - drawn < 250) return;
    drawn = millis();
    lastFile = file;
    String line = "Je recois mes sons\nSon " + String(file) + " / " + String(files) + " : ";
    line += String((int)(filePart * 100)) + " %";
    step(line, 0.65f + 0.35f * allPart);
  }, waitWelcome);
  if (result == net::Sync::Released) {
    String old = net::serverId();
    becomeFree();
    // For good: this server is never adopted again. Another one may be,
    // right now if one answers.
    net::refuse(old);
    if (!again) syncFromServer(true);
    return;
  }
  auto hashes = [](const Manifest& m) {
    String all;
    for (const Sound& f : m.files()) all += f.hash;
    return all;
  };
  if (result != net::Sync::Ok) step("Oups, synchro ratee. Je joue les sons que j'ai deja.", 1);
  else if (again) step("Nouveau serveur ! " + String(manifest.sounds.size()) + " sons", 1);
  else if (manifest.version == before.version) step("Rien de nouveau, je suis a jour.", 1);
  else if (received > 0)
    step("Des nouveaux sons ! " + String(received) + (received > 1 ? " sons recus." : " son recu."), 1);
  else if (hashes(manifest) != hashes(before)) step("Ma liste a change : " + String(manifest.sounds.size()) + " sons.", 1);
  else step("Nouveaux reglages, bien recus.", 1);
  delay(1200);
}

}  // namespace

#ifndef RONRON_MICTEST
void setup() {
  auto cfg = M5.config();
  M5.begin(cfg);
  // The hold threshold is also how long M5Unified waits for a second click,
  // so it stays short; the 2 s hold is detected with pressedFor().
  M5.BtnA.setHoldThresh(kDoubleClickMs);
  M5.BtnB.setHoldThresh(kDoubleClickMs);
  ui::begin();
  randomSeed(esp_random());

  storage::begin();
  journal::closeCut();
  manifest = storage::load();
  ui::setIdentity(manifest.name, manifest.color);
  M5.Speaker.begin();

  M5.update();
  if (M5.BtnA.isPressed() && M5.BtnB.isPressed()) askFullReset();

  // The welcome sound starts right away: you hear the plush is on, even
  // inside the fur. Decoding runs in its own task while Wi-Fi works.
  state = storage::loadState();
  state.volume = constrain(state.volume, 0, kVolumeSteps - 1);
  setVolume();
  player::begin();
  lastActivity = millis();
  if (storage::has(manifest.welcome)) inWelcome = player::play(storage::soundPath(manifest.welcome));

  // Hold B while starting, or no network saved yet: Wi-Fi setup.
  // Hold A while starting: forget the server, adopt the next one found.
  // (Both: full reset, above.)
  M5.update();
  if (M5.BtnA.isPressed() && !M5.BtnB.isPressed()) {
    net::forgetServer();
    ui::message("Nouveau serveur", "J'oublie l'ancien, je cherche le nouveau.");
    log_i("server forgotten");
    while (M5.BtnA.isPressed()) { delay(20); M5.update(); }
    delay(1200);
    holdDone = true;  // that press is not a goodbye
  }
  bool holdB = M5.BtnB.isPressed();
  bool noNetwork = net::networks().empty();
  if (holdB || noNetwork) {
    log_w("Wi-Fi setup: %s", holdB ? "side button held" : "no network saved");
    portal::run();
  } else {
    syncFromServer();
  }
  journal::waitNtp(5000);  // measured: ~4.5 s after the Wi-Fi is up
  net::off();
  setCpuFrequencyMhz(kCpuMhz);
  ui::setIdentity(manifest.name, manifest.color);

  buildOrder();
  log_i("manifest %s: %d sounds, %d on flash", manifest.version.c_str(), (int)manifest.sounds.size(),
        (int)avail.size());

  // No welcome sound: the first sound starts now. Otherwise it starts once
  // the welcome sound has ended, maybe already during the sync.
  lastActivity = millis();
  if (!inWelcome) playCurrent();
  ui::show(view(), ui::Anim::PlayPause);
}

void loop() {
  M5.update();
  uint32_t now = millis();

  if (mode == Mode::Meter) {
    if (M5.BtnB.wasDoubleClicked()) {
      closeMeter();
    } else if (since(lastActivity) >= idleOffMs()) {
      powerOffQuietly();
    } else if (!holdDone && M5.BtnA.pressedFor(kGoodbyeHoldMs)) {
      holdDone = true;
      goodbye();
    } else {
      if (M5.BtnA.wasReleased()) holdDone = false;
      if (noise::heard() && manifest.noise >= 0) {
        ++meterHits;
        hitUntil = now + 1200;
      }
      static uint32_t lastDraw = 0;
      if (now - lastDraw > 60) {
        lastDraw = now;
        drawMeter();
      }
    }
    ui::tick();
    delay(2);
    return;
  }

  // Light the screen as soon as a button goes down: the click itself is only
  // decided after the double-click window.
  if (M5.BtnA.wasPressed() || M5.BtnB.wasPressed()) {
    ui::wake(view());
    lastActivity = now;
    if (mode == Mode::Paused) armOff();  // a press pushes the turning off back
  }

  if (M5.BtnA.wasReleased()) holdDone = false;
  if (!holdDone && M5.BtnA.pressedFor(kGoodbyeHoldMs)) {
    holdDone = true;
    goodbye();
  } else if (M5.BtnA.wasSingleClicked()) {
    if (mode != Mode::Playing || fadingToSleep || inWelcome) resume(kPauseFadeMs);
    else pauseByHand();
    ui::show(view(), ui::Anim::PlayPause);
  } else if (M5.BtnA.wasDoubleClicked()) {
    skip();
    resume(kSkipFadeMs);
    ui::show(view(), ui::Anim::Next);
  }

  if (M5.BtnB.wasDoubleClicked()) {
    openMeter();
    drawMeter();
    return;
  }
  if (M5.BtnB.wasSingleClicked()) {
    state.volume = (state.volume + 1) % kVolumeSteps;
    stateDirty = true;
    setVolume();
    // A short beep to hear the new level, unless the mic holds the codec.
    if (mode != Mode::Playing && !micOn) {
      speakerUp();
      pausedAt = millis();  // the amplifier stays on for the beep
      M5.Speaker.tone(880, 60);
    }
    ui::show(view(), ui::Anim::Volume);
  }

  if (mode == Mode::Playing) {
    if (avail.empty() && !inWelcome && since(lastActivity) >= idleOffMs()) {
      powerOffQuietly("Pas de sons a jouer : je m'eteins.");
    } else if (fadingToSleep) {
      if (!player::isBusy()) enterStandby();
    } else if (player::takeFinished()) {
      // The welcome sound, or a sound too short to crossfade, has ended.
      if (inWelcome) {
        playCurrent();
      } else if (currentPlaysOnce()) {
        // A nursery rhyme played once: it was chosen on purpose, the plush
        // does not go on to the sleep loop. A click plays it again.
        log_i("played once: pause");
        resumeSound = -1;
        mode = Mode::Paused;
        pausedAt = millis();
        armOff();
        stateDirty = true;
        ui::show(view(), ui::Anim::PlayPause);
      } else {
        next();
      }
    } else if (!inWelcome && player::isPlaying() && !currentPlaysOnce() && longEnoughToCrossfade() &&
               player::remainingMs() <= kCrossfadeMs) {
      next(kCrossfadeMs);
    } else if (manifest.pauseAfter > 0 && !currentIsNoNap() &&
               since(lastActivity) >= manifest.pauseAfter * 60000UL) {
      log_i("automatic pause");
      fadingToSleep = true;
      markResume();
      player::stop(kSleepFadeMs);
      ui::show(view(), ui::Anim::PlayPause);
      ui::stayOn(kSleepFadeMs + 2000);
    }
  } else {
    // A quiet moment: where the music is can be written down.
    if (stateDirty && !player::isBusy()) saveSpot();
    if (napOpen && mode == Mode::Standby && since(aliveAt) >= 60000) {
      journal::alive();
      aliveAt = now;
    }
    if (micOn && noise::heard()) {
      endNap('R');
      resume(kWakeFadeMs);
      note = "Je t'ai entendu !";
      noteUntil = now + 5000;
      ui::show(view(), ui::Anim::PlayPause);
      ui::stayOn(5000);
    } else if (mode == Mode::Standby && micOn && since(standbyAt) >= kListenAllMs &&
               since(micSince) >= noise::settleMs() + kListenMs) {
      // All quiet: the mic rests until the next burst.
      noise::pause();
      micOn = false;
      micResting = true;
      burstAt = now + kListenCycleMs - noise::settleMs() - kListenMs;
      log_i("listening: rest");
    } else if (mode == Mode::Standby && micResting && (int32_t)(now - burstAt) >= 0) {
      noise::resume();
      micOn = true;
      micResting = false;
      micSince = now;
      log_i("listening: burst");
    } else if (!micOn && speakerOn && !player::isBusy() && since(pausedAt) > kAmpOffMs) {
      // A quiet pause: the amplifier rests.
      M5.Speaker.end();
      speakerOn = false;
    } else if (!micOn && !speakerOn && !ui::isLit() && since(lastActivity) > kIdleSleepMs &&
               !M5.BtnA.isPressed() && !M5.BtnB.isPressed() && (int32_t)(offAt - now) > 0 &&
               !onUsb()) {
      // Between two bursts, wake up in time for the next one.
      uint32_t ms = offAt - now;
      if (micResting) ms = min(ms, (int32_t)(burstAt - now) > 0 ? burstAt - now : 0);
      if (ms > 0) lightSleep(ms);
    } else if ((int32_t)(now - offAt) >= 0) {
      powerOffQuietly();
    }
  }

  // Keep the progress ring on the lit screen moving.
  static uint32_t lastRefresh = 0;
  if (ui::isLit() && now - lastRefresh >= 500) {
    lastRefresh = now;
    ui::refresh(view());
  }

  ui::tick();
  delay(micOn ? 2 : 5);
}
#endif  // RONRON_MICTEST
