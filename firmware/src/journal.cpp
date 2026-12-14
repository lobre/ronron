#include "journal.h"

#include <LittleFS.h>
#include <Preferences.h>
#include <sys/time.h>

namespace journal {

namespace {
constexpr const char* kPath = "/j.txt";
// About 13 bytes an event: past that many, the oldest half goes. Several
// naps a day still leave months before anything is lost.
constexpr size_t kMaxEvents = 2000;
constexpr size_t kMaxBytes = kMaxEvents * 13;
// Before this, the clock is not set (it starts at 1970).
constexpr uint32_t kSane = 1735689600;  // 2025-01-01

bool known = false;

void setSystem(uint32_t unix) {
  timeval tv = {(time_t)unix, 0};
  settimeofday(&tv, nullptr);
}

// Keeps the newest half of the journal.
void trim() {
  File f = LittleFS.open(kPath, "r");
  if (!f) return;
  size_t size = f.size();
  f.seek(size / 2);
  f.readStringUntil('\n');  // the rest of a cut line
  String keep = f.readString();
  f.close();
  File w = LittleFS.open(kPath, "w");
  if (w) {
    w.print(keep);
    w.close();
  }
  log_w("journal full: oldest events dropped");
}
}  // namespace

bool ntpStarted = false;

void startNtp() {
  // A chip reset (not a power off) keeps the time: start from nothing, so
  // that only a real answer counts.
  timeval zero = {0, 0};
  settimeofday(&zero, nullptr);
  // UTC: the server shows the hours in its own time zone.
  configTime(0, 0, "pool.ntp.org", "time.cloudflare.com");
  ntpStarted = true;
}

void waitNtp(uint32_t ms) {
  if (!ntpStarted) return;
  ntpStarted = false;
  uint32_t start = millis();
  while (time(nullptr) < kSane && millis() - start < ms) delay(50);
  if (time(nullptr) < kSane) {
    log_w("clock: no answer from the time servers");
    return;
  }
  known = true;
  log_i("clock from the Internet: %ld (%lu ms)", (long)time(nullptr), millis() - start);
}

void setClock(uint32_t unix) {
  if (unix < kSane) return;
  setSystem(unix);
  known = true;
  log_i("clock set by the server: %lu", (unsigned long)unix);
}

uint32_t now() { return known ? (uint32_t)time(nullptr) : 0; }

void note(char kind) {
  uint32_t t = now();
  if (!t) {
    log_i("journal: %c not noted, the time is not known", kind);
    return;
  }
  File f = LittleFS.open(kPath, "a");
  if (!f) return;
  f.printf("%lu %c\n", (unsigned long)t, kind);
  size_t size = f.size();
  f.close();
  log_i("journal: %c at %lu", kind, (unsigned long)t);
  if (size > kMaxBytes) trim();
}

String pending() {
  File f = LittleFS.open(kPath, "r");
  if (!f) return "";
  String s = f.readString();
  f.close();
  return s;
}

bool wasSent = false;

void sent() { wasSent = true; }

void flush() {
  if (!wasSent) return;
  wasSent = false;
  clear();
}

void clear() { LittleFS.remove(kPath); }

void alive() {
  uint32_t t = now();
  if (!t) return;
  Preferences p;
  p.begin("ronron", false);
  p.putUInt("vivant", t);
  p.end();
}

void closeCut() {
  Preferences p;
  p.begin("ronron", false);
  uint32_t seen = p.getUInt("vivant", 0);
  if (seen) p.remove("vivant");
  p.end();
  if (!seen) return;
  // The last line: "<unix> <kind>".
  String all = pending();
  all.trim();
  int nl = all.lastIndexOf('\n');
  String last = all.substring(nl + 1);
  int sp = last.indexOf(' ');
  if (sp < 0 || last.substring(sp + 1) != "S") return;  // the nap was closed
  uint32_t start = last.substring(0, sp).toInt();
  if (seen < start) return;  // seen alive in an older nap
  File f = LittleFS.open(kPath, "a");
  if (!f) return;
  f.printf("%lu X\n", (unsigned long)seen);
  f.close();
  log_i("journal: nap cut, closed at %lu", (unsigned long)seen);
}

}  // namespace journal
