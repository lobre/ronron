#include "player.h"

#include <AudioFileSourceLittleFS.h>
#include <AudioGeneratorMP3.h>
#include <LittleFS.h>
#include <M5Unified.h>

#include <atomic>

#include "audio_out.h"

namespace player {
namespace {

constexpr uint32_t kBytesPerSecond = 8000;  // 64 kbit/s, as the server encodes

// Linear volume ramp from one level (0-1) to another.
struct Ramp {
  float from = 1, to = 1;
  uint32_t start = 0, ms = 0;
  float at(uint32_t now) const {
    if (ms == 0 || now - start >= ms) return to;
    return from + (to - from) * (float)(now - start) / ms;
  }
  bool done(uint32_t now) const { return ms == 0 || now - start >= ms; }
};

struct Voice {
  AudioOutputM5Speaker out;
  AudioFileSourceLittleFS* file = nullptr;
  AudioGeneratorMP3* mp3 = nullptr;
  Ramp ramp;
  bool stopWhenSilent = false;  // fading out to stop

  explicit Voice(uint8_t ch) : out(ch) {}
  bool active() const { return mp3 != nullptr; }

  void close(bool cut) {
    if (mp3) {
      if (cut) out.abort();
      mp3->stop();
      delete mp3;
      mp3 = nullptr;
    }
    if (file) {
      file->close();
      delete file;
      file = nullptr;
    }
    stopWhenSilent = false;
  }
};

Voice voice0(0), voice1(1);
Voice* voices[2] = {&voice0, &voice1};
int current = 0;  // the voice that plays the current file
SemaphoreHandle_t lock;
std::atomic<bool> finished{false};

void fade(Voice& v, float to, uint32_t ms) {
  uint32_t now = millis();
  v.ramp = {v.ramp.at(now), to, now, ms};
}

void decodeTask(void*) {
  for (;;) {
    xSemaphoreTake(lock, portMAX_DELAY);
    bool busy = false;
    uint32_t now = millis();
    for (int i = 0; i < 2; ++i) {
      Voice& v = *voices[i];
      if (!v.active()) continue;
      M5.Speaker.setChannelVolume(v.out.channel(), (uint8_t)(255 * v.ramp.at(now)));
      if (v.stopWhenSilent && v.ramp.done(now)) {
        v.close(true);
        continue;
      }
      if (v.mp3->isRunning() && !v.mp3->loop()) {
        bool stopping = v.stopWhenSilent;
        // Letting its last buffers play out waits with the lock held, and
        // the other voice would run dry meanwhile (a crackle at the end of a
        // crossfade). It is nearly silent by then: cut it.
        bool otherPlays = voices[1 - i]->active();
        v.close(otherPlays);
        if (i == current && !stopping) finished = true;
        continue;
      }
      busy = true;
    }
    xSemaphoreGive(lock);
    vTaskDelay(busy ? 1 : 10);
  }
}

}  // namespace

void begin() {
  lock = xSemaphoreCreateMutex();
  AudioOutputM5Speaker::setup();
  for (Voice* v : voices) v->out.attach();
  xTaskCreatePinnedToCore(decodeTask, "decode", 8192, nullptr, 2, nullptr, 1);
}

bool play(const String& path, uint32_t fadeMs, uint32_t offset) {
  // The other voice: still fading from an earlier crossfade, cut it.
  xSemaphoreTake(lock, portMAX_DELAY);
  Voice& v = *voices[1 - current];
  v.close(true);
  xSemaphoreGive(lock);

  // Opening the file and starting the decoder take a while: done without
  // the lock, so that the playing sound is fed meanwhile. The decode task
  // leaves v alone until it gets its decoder.
  AudioFileSourceLittleFS* file = nullptr;
  AudioGeneratorMP3* mp3 = nullptr;
  bool ok = LittleFS.exists(path);
  if (ok) {
    file = new AudioFileSourceLittleFS(path.c_str());
    mp3 = new AudioGeneratorMP3();
    M5.Speaker.setChannelVolume(v.out.channel(), fadeMs ? 0 : 255);
    // The MP3 decoder finds the next frame by itself after a seek.
    if (offset > 0 && offset + 1024 < file->getSize()) file->seek(offset, SEEK_SET);
    ok = mp3->begin(file, &v.out);
    if (!ok) {
      mp3->stop();
      delete mp3;
      file->close();
      delete file;
    }
  }

  xSemaphoreTake(lock, portMAX_DELAY);
  Voice& old = *voices[current];
  if (old.active()) {
    if (fadeMs == 0) old.close(true);
    else {
      fade(old, 0, fadeMs);
      old.stopWhenSilent = true;
    }
  }
  finished = false;
  current = 1 - current;
  if (ok) {
    v.file = file;
    v.mp3 = mp3;
    v.ramp = {fadeMs ? 0.0f : 1.0f, 1, millis(), fadeMs};
  }
  xSemaphoreGive(lock);
  if (!ok) log_w("cannot play %s", path.c_str());
  return ok;
}

void stop(uint32_t fadeMs) {
  xSemaphoreTake(lock, portMAX_DELAY);
  for (Voice* p : voices) {
    Voice& v = *p;
    if (!v.active()) continue;
    if (fadeMs == 0) v.close(true);
    else if (!v.stopWhenSilent) {
      fade(v, 0, fadeMs);
      v.stopWhenSilent = true;
    }
  }
  finished = false;
  xSemaphoreGive(lock);
}

bool isPlaying() {
  xSemaphoreTake(lock, portMAX_DELAY);
  const Voice& v = *voices[current];
  bool on = v.active() && !v.stopWhenSilent;
  xSemaphoreGive(lock);
  return on;
}

bool isBusy() {
  xSemaphoreTake(lock, portMAX_DELAY);
  bool on = voices[0]->active() || voices[1]->active();
  xSemaphoreGive(lock);
  return on;
}

uint32_t remainingMs() {
  xSemaphoreTake(lock, portMAX_DELAY);
  const Voice& v = *voices[current];
  uint32_t ms = 0;
  if (v.active() && v.file) ms = (uint64_t)(v.file->getSize() - v.file->getPos()) * 1000 / kBytesPerSecond;
  xSemaphoreGive(lock);
  return ms;
}

uint32_t position() {
  xSemaphoreTake(lock, portMAX_DELAY);
  const Voice& v = *voices[current];
  uint32_t pos = (v.active() && v.file) ? v.file->getPos() : 0;
  xSemaphoreGive(lock);
  return pos;
}

float progress() {
  xSemaphoreTake(lock, portMAX_DELAY);
  const Voice& v = *voices[current];
  float p = -1;
  if (v.active() && v.file && v.file->getSize() > 0) p = (float)v.file->getPos() / v.file->getSize();
  xSemaphoreGive(lock);
  return p;
}

bool takeFinished() { return finished.exchange(false); }

}  // namespace player
