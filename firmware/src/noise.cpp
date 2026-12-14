#include "noise.h"

#include <M5Unified.h>
#include <math.h>

namespace noise {
namespace {

constexpr uint32_t kRate = 16000;
constexpr size_t kBlock = 800;  // 50 ms
int16_t buf[2][kBlock];
int idx = 0;
bool recording = false;
float floorDb = 0;   // background level, follows the quiet moments
float marginDb = 0;  // how far above the background counts as a noise
int over = 0;        // consecutive loud blocks
uint32_t ignoreUntil = 0;
uint32_t lastLog = 0;
float lastDb = -120;
float settleSum = 0;
int settleCount = 0;
bool keepFloor = false;  // resumed: the background is already known
uint32_t resumedAt = 0;
// Measured on the plush: the first blocks after the mic starts peak near
// -3 dBFS, and the level is back to the room's within ~450 ms.
constexpr uint32_t kResumeSettleMs = 800;
unsigned count = 0;

// RMS level of a block in dBFS, DC removed.
float rmsDb(const int16_t* s, size_t n) {
  double mean = 0;
  for (size_t i = 0; i < n; ++i) mean += s[i];
  mean /= n;
  double sum = 0;
  for (size_t i = 0; i < n; ++i) {
    double v = s[i] - mean;
    sum += v * v;
  }
  double rms = sqrt(sum / n) / 32768.0;
  return 20 * log10(rms + 1e-9);
}

}  // namespace

void begin(float margin) {
  M5.Speaker.end();
  M5.Mic.begin();
  marginDb = margin;
  floorDb = 0;
  settleSum = 0;
  settleCount = 0;
  over = 0;
  idx = 0;
  recording = false;
  keepFloor = false;
  ignoreUntil = millis() + 1500;  // the mic settles after it starts
}

void pause() {
  while (M5.Mic.isRecording()) delay(1);
  M5.Mic.end();
  recording = false;
}

void resume() {
  M5.Mic.begin();
  over = 0;
  idx = 0;
  recording = false;
  keepFloor = true;
  resumedAt = millis();
  ignoreUntil = resumedAt + kResumeSettleMs;
}

unsigned settleMs() { return kResumeSettleMs; }

bool heard() {
  if (recording && M5.Mic.isRecording()) return false;
  // The previous block is complete: start the next one, then look at it.
  const int16_t* done = buf[idx];
  bool have = recording;
  idx ^= 1;
  recording = M5.Mic.record(buf[idx], kBlock, kRate);
  if (!have) return false;

  float db = rmsDb(done, kBlock);
  lastDb = db;
  ++count;
  uint32_t now = millis();
  // While the mic settles, measure the room: the background starts as the
  // average of these blocks. Digital silence (the mic not started yet) is
  // left out, or the background would be absurdly low.
  if (keepFloor && now < ignoreUntil) return false;
  if (!keepFloor && (now < ignoreUntil || settleCount < 4)) {
    if (db > -100) {
      settleSum += db;
      ++settleCount;
    }
    if (settleCount > 0) floorDb = settleSum / settleCount;
    return false;
  }
  // The background drops at once to a quieter level, and rises slowly, so
  // that a steady sound (rain, a fan) does not keep counting as a noise.
  if (db < floorDb) floorDb = db;
  else floorDb += 0.01f;

  if (now - lastLog > 2000) {
    lastLog = now;
    log_i("mic %.1f dBFS, background %.1f, trigger above %.1f", db, floorDb, max(floorDb + marginDb, -55.0f));
  }

  bool loud = db > floorDb + marginDb && db > -55;
  over = loud ? over + 1 : 0;
  if (over >= 2) {  // 100 ms: a knock or a cry, not a click
    log_i("noise %.1f dBFS over background %.1f", db, floorDb);
    over = 0;
    return true;
  }
  return false;
}

void end() {
  while (M5.Mic.isRecording()) delay(1);
  M5.Mic.end();
  recording = false;
  M5.Speaker.begin();
}

}  // namespace noise

namespace noise {
float level() { return lastDb; }
float background() { return floorDb; }
unsigned blocks() { return count; }
}  // namespace noise
