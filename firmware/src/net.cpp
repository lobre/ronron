#include "net.h"

#include "journal.h"

#include <ArduinoJson.h>
#include <HTTPClient.h>
#include <LittleFS.h>
#include <M5Unified.h>
#include <Preferences.h>
#include <WiFi.h>
#include <WiFiUdp.h>

#include "config.h"

namespace net {

namespace {
constexpr int kMaxNetworks = 5;
constexpr uint16_t kDiscoveryPort = 41234;
constexpr uint16_t kDefaultPort = 8737;
}  // namespace

String id() {
  uint8_t mac[6];
  WiFi.macAddress(mac);
  char buf[13];
  snprintf(buf, sizeof(buf), "%02x%02x%02x%02x%02x%02x", mac[0], mac[1], mac[2], mac[3], mac[4], mac[5]);
  return buf;
}

// The networks live in NVS, with a copy on the flash file system: once, a
// plush lost its NVS list for no known reason and asked for its Wi-Fi again.
static const char* kNetworksBackup = "/w.json";

static std::vector<Network> readNvs() {
  std::vector<Network> list;
  Preferences p;
  if (!p.begin("wifi", true)) return list;
  int n = p.getInt("n", 0);
  for (int i = 0; i < n && i < kMaxNetworks; ++i) {
    String ssid = p.getString(("s" + String(i)).c_str(), "");
    if (!ssid.isEmpty()) list.push_back({ssid, p.getString(("p" + String(i)).c_str(), "")});
  }
  p.end();
  return list;
}

static void writeNvs(const std::vector<Network>& list) {
  Preferences p;
  p.begin("wifi", false);
  p.clear();
  p.putInt("n", list.size());
  for (size_t i = 0; i < list.size(); ++i) {
    p.putString(("s" + String(i)).c_str(), list[i].ssid);
    p.putString(("p" + String(i)).c_str(), list[i].pass);
  }
  p.end();
}

static std::vector<Network> readBackup() {
  std::vector<Network> list;
  File f = LittleFS.open(kNetworksBackup, "r");
  if (!f) return list;
  JsonDocument doc;
  if (!deserializeJson(doc, f))
    for (JsonObject n : doc.as<JsonArray>())
      if (list.size() < kMaxNetworks) list.push_back({n["s"] | "", n["p"] | ""});
  f.close();
  return list;
}

static void writeBackup(const std::vector<Network>& list) {
  JsonDocument doc;
  for (const Network& n : list) {
    JsonObject o = doc.add<JsonObject>();
    o["s"] = n.ssid;
    o["p"] = n.pass;
  }
  File f = LittleFS.open("/w.tmp", "w");
  if (!f) return;
  serializeJson(doc, f);
  f.close();
  LittleFS.rename("/w.tmp", kNetworksBackup);
}

std::vector<Network> networks() {
  std::vector<Network> list = readNvs();
  if (list.empty()) {
    list = readBackup();
    if (!list.empty()) {
      log_w("Wi-Fi list missing from NVS: %d networks restored from the backup", (int)list.size());
      writeNvs(list);
    }
  } else if (!LittleFS.exists(kNetworksBackup)) {
    writeBackup(list);  // plushes set up before the backup existed
  }
  return list;
}

void addNetwork(const String& ssid, const String& pass) {
  std::vector<Network> list = networks();
  list.erase(std::remove_if(list.begin(), list.end(), [&](const Network& n) { return n.ssid == ssid; }), list.end());
  list.insert(list.begin(), {ssid, pass});
  if (list.size() > kMaxNetworks) list.resize(kMaxNetworks);
  writeNvs(list);
  writeBackup(list);
}

static bool waitConnected(uint32_t ms) {
  uint32_t until = millis() + ms;
  while (WiFi.status() != WL_CONNECTED && millis() < until) delay(50);
  return WiFi.status() == WL_CONNECTED;
}

static String lastNetwork() {
  Preferences p;
  if (!p.begin("wifi", true)) return "";
  String last = p.getString("last", "");
  p.end();
  return last;
}

static void rememberLast(const String& ssid) {
  if (ssid == lastNetwork()) return;
  Preferences p;
  p.begin("wifi", false);
  p.putString("last", ssid);
  p.end();
}

bool connect() {
  std::vector<Network> known = networks();
  if (known.empty()) return false;
  WiFi.mode(WIFI_STA);
  // No modem sleep: it makes downloads crawl (a few kB/s). Wi-Fi is on only
  // during the start-up sync, so it costs little.
  WiFi.setSleep(false);
  WiFi.setAutoReconnect(false);

  // Fast path: the network that worked last time, without scanning first
  // (a scan alone takes seconds). Most starts happen at home.
  String last = lastNetwork();
  for (const Network& n : known) {
    if (n.ssid != last) continue;
    log_i("joining %s (last used)", n.ssid.c_str());
    WiFi.begin(n.ssid.c_str(), n.pass.c_str());
    if (waitConnected(4000)) {
      log_i("ip %s", WiFi.localIP().toString().c_str());
      return true;
    }
    WiFi.disconnect();
    break;
  }

  // Otherwise, a quick scan and the strongest remembered network in range.
  int found = WiFi.scanNetworks(false, false, false, 120);
  const Network* best = nullptr;
  int bestRssi = -1000;
  for (int i = 0; i < found; ++i)
    for (const Network& n : known)
      if (WiFi.SSID(i) == n.ssid && WiFi.RSSI(i) > bestRssi) {
        best = &n;
        bestRssi = WiFi.RSSI(i);
      }
  WiFi.scanDelete();
  if (!best) {
    log_i("no remembered network in range");
    return false;
  }
  log_i("joining %s (%d dBm)", best->ssid.c_str(), bestRssi);
  WiFi.begin(best->ssid.c_str(), best->pass.c_str());
  if (!waitConnected(10000)) return false;
  rememberLast(best->ssid);
  log_i("ip %s", WiFi.localIP().toString().c_str());
  return true;
}

// Asks a server who it is: its identity, or "" if it does not answer.
static String ping(const String& base) {
  HTTPClient http;
  http.setConnectTimeout(800);
  http.setTimeout(1500);
  if (!http.begin(base + "/api/ping")) return "";
  String who;
  if (http.GET() == 200) {
    String body = http.getString();
    body.trim();
    if (body.startsWith("ronron")) who = body.length() > 7 ? body.substring(7) : "?";
  }
  http.end();
  return who;
}

static void remember(const String& base, const String& who) {
  Preferences p;
  p.begin("ronron", false);
  p.putString("srv", base);
  p.putString("srvid", who);
  p.end();
}

String serverId() {
  Preferences p;
  if (!p.begin("ronron", true)) return "";
  String who = p.getString("srvid", "");
  p.end();
  return who;
}

void forgetServer() {
  Preferences p;
  p.begin("ronron", false);
  p.remove("srv");
  p.remove("srvid");
  p.remove("refus");
  p.end();
}

void refuse(const String& serverId) {
  if (serverId.isEmpty()) return;
  Preferences p;
  p.begin("ronron", false);
  p.putString("refus", serverId);
  p.end();
}

bool isFree() {
  Preferences p;
  if (!p.begin("ronron", true)) return false;
  bool free = p.isKey("refus") && !p.isKey("srvid");
  p.end();
  return free;
}

Found findServer(String& base) {
  Preferences p;
  p.begin("ronron", true);
  String remembered = p.getString("srv", "");
  String mine = p.getString("srvid", "");
  String refused = p.getString("refus", "");
  p.end();
  // Any server answering, when none is ours yet: the plush adopts it.
  auto ours = [&](const String& who) { return !who.isEmpty() && who != refused && (mine.isEmpty() || who == mine); };

  if (!remembered.isEmpty()) {
    String who = ping(remembered);
    if (ours(who)) {
      base = remembered;
      if (mine.isEmpty()) remember(base, who);
      return Found::Mine;
    }
  }

  // Ask the whole network; several Ronron servers may answer.
  bool other = false;
  WiFiUDP udp;
  udp.begin(kDiscoveryPort + 1);
  for (int attempt = 0; attempt < 3; ++attempt) {
    for (IPAddress to : {WiFi.broadcastIP(), IPAddress(255, 255, 255, 255)}) {
      udp.beginPacket(to, kDiscoveryPort);
      udp.print("RONRON?");
      udp.endPacket();
    }
    uint32_t until = millis() + 500;  // a server on the same network answers in a few ms
    while (millis() < until) {
      if (udp.parsePacket()) {
        char buf[48] = {0};
        udp.read(buf, sizeof(buf) - 1);
        if (strncmp(buf, "RONRON ", 7) != 0) continue;
        int port = atoi(buf + 7);
        if (port <= 0) port = kDefaultPort;
        String found = "http://" + udp.remoteIP().toString() + ":" + String(port);
        String who = ping(found);
        if (!ours(who)) {
          if (!who.isEmpty()) other = true;
          continue;
        }
        udp.stop();
        remember(found, who);
        base = found;
        log_i("server %s (%s)", base.c_str(), who.c_str());
        return Found::Mine;
      }
      delay(20);
    }
  }
  udp.stop();
  return other ? Found::OtherOnly : Found::None;
}

// Downloads one sound to a temporary file, renamed once complete.
// Receives a sound into data over a few connections at once, each asking
// for its own slice (HTTP Range). The board's TCP window is small (5.7 kB),
// so one connection waits on the network most of the time; several in
// parallel fill the link much better.
static size_t receive(const String& url, size_t size, uint8_t* data, const std::function<void(size_t)>& onBytes) {
  constexpr int kMaxParts = 4;
  constexpr size_t kMinPart = 64 * 1024;
  int parts = std::max(1, std::min(kMaxParts, (int)(size / kMinPart)));
  struct Part {
    HTTPClient http;
    WiFiClient* in = nullptr;
    size_t from = 0, len = 0, got = 0;
  } part[kMaxParts];
  size_t slice = (size + parts - 1) / parts;
  for (int k = 0; k < parts; ++k) {
    Part& p = part[k];
    p.from = k * slice;
    p.len = std::min(slice, size - p.from);
    p.http.setConnectTimeout(3000);
    p.http.setTimeout(10000);
    if (!p.http.begin(url)) return 0;
    if (parts > 1) p.http.addHeader("Range", "bytes=" + String(p.from) + "-" + String(p.from + p.len - 1));
    int code = p.http.GET();
    if (code != (parts > 1 ? 206 : 200)) {
      log_w("part %d: http %d", k, code);
      return 0;
    }
    p.in = p.http.getStreamPtr();
  }
  size_t total = 0;
  uint32_t lastData = millis();
  while (total < size) {
    bool moved = false;
    for (int k = 0; k < parts; ++k) {
      Part& p = part[k];
      if (p.got >= p.len) continue;
      size_t n = p.in->available();
      if (n == 0) continue;
      int r = p.in->read(data + p.from + p.got, std::min(n, p.len - p.got));
      if (r <= 0) continue;
      p.got += r;
      total += r;
      moved = true;
    }
    if (moved) {
      lastData = millis();
      onBytes(total);
    } else {
      if (millis() - lastData > 10000) break;
      delay(1);
    }
  }
  for (int k = 0; k < parts; ++k) part[k].http.end();
  return total;
}

// Downloads one sound to a temporary file, renamed once complete. onWork
// counts the work done, from 0 to twice the size: receiving each byte, then
// writing it (writing takes about as long as receiving). The sound is first received whole
// into PSRAM, then written: writing to flash stalls the Wi-Fi a little at
// every block, which slowed the download a lot when both were mixed.
static bool download(const String& base, const Sound& f, const std::function<void(size_t)>& onWork) {
  String path = storage::soundPath(f.hash);
  String tmp = path.substring(0, path.length() - 4) + ".tmp";
  uint8_t* data = (uint8_t*)ps_malloc(f.size);
  if (!data) {
    log_w("%s: no room in PSRAM for %u bytes", f.hash.c_str(), f.size);
    return false;
  }
  uint32_t start = millis();
  size_t got = receive(base + "/api/sons/" + f.hash + ".mp3", f.size, data, onWork);
  uint32_t received = millis() - start;
  bool ok = got == f.size;
  if (ok) {
    File out = LittleFS.open(tmp, "w");
    ok = (bool)out;
    for (size_t at = 0; ok && at < f.size; at += 16 * 1024) {
      size_t n = std::min((size_t)16 * 1024, f.size - at);
      ok = out.write(data + at, n) == n;
      onWork(f.size + at + n);
    }
    if (out) out.close();
  }
  free(data);
  log_i("%s: %u of %u bytes, received in %u ms, written in %u ms", f.hash.c_str(), got, f.size, received,
        millis() - start - received);
  if (ok) {
    LittleFS.remove(path);
    ok = LittleFS.rename(tmp, path);
  }
  if (!ok) LittleFS.remove(tmp);
  return ok;
}

// Percent-encodes a Wi-Fi name for an HTTP header: any byte is allowed in it.
static String pct(const String& in) {
  static const char hex[] = "0123456789ABCDEF";
  String out;
  for (size_t i = 0; i < in.length(); ++i) {
    uint8_t c = in[i];
    if (isalnum(c) || c == '-' || c == '_' || c == '.' || c == '~') {
      out += (char)c;
    } else {
      out += '%';
      out += hex[c >> 4];
      out += hex[c & 15];
    }
  }
  return out;
}

// What the plush tells its server about itself, for its page.
static void addDeviceHeaders(HTTPClient& http) {
  String wifis;
  for (const Network& n : networks()) {
    if (!wifis.isEmpty()) wifis += ',';
    wifis += pct(n.ssid);
  }
  http.addHeader("X-Ronron-Wifi", wifis);
  http.addHeader("X-Ronron-Reseau", pct(WiFi.SSID()));
  Preferences p;
  p.begin("ronron", true);
  http.addHeader("X-Ronron-Serveur", p.getString("srvid", ""));
  p.end();
}

Sync sync(const String& base, Manifest& m, const Progress& progress, const BeforeWrite& beforeWrite) {
  HTTPClient http;
  http.setConnectTimeout(3000);
  http.setTimeout(8000);
  if (!http.begin(base + "/api/peluches/" + id() + "/manifest")) return Sync::Failed;
  http.addHeader("X-Ronron-Batterie", String(M5.Power.getBatteryLevel()));
  http.addHeader("X-Ronron-Firmware", RONRON_FIRMWARE);
  http.addHeader("X-Ronron-Version", m.version);
  addDeviceHeaders(http);
  const char* keep[] = {"X-Ronron-Heure"};
  http.collectHeaders(keep, 1);
  int code = http.GET();
  String json = code == 200 ? http.getString() : "";
  uint32_t serverTime = http.header("X-Ronron-Heure").toInt();
  http.end();
  if (serverTime) journal::setClock(serverTime);
  if (code == 410) return Sync::Released;
  Manifest next;
  if (!storage::parse(json, next)) {
    log_w("manifest: http %d", code);
    return Sync::Failed;
  }

  std::vector<Sound> missing;
  size_t need = 0;
  for (const Sound& f : next.files())
    if (!storage::has(f.hash) && std::none_of(missing.begin(), missing.end(), [&](const Sound& s) { return s.hash == f.hash; })) {
      missing.push_back(f);
      need += f.size;
    }
  // Naps and wakes noted since the last sync. Forgotten only once stored:
  // otherwise they go again next time, and the server skips those it has.
  String notes = journal::pending();
  if (!notes.isEmpty()) {
    http.begin(base + "/api/peluches/" + id() + "/journal");
    int sent = http.POST(notes);
    http.end();
    log_i("journal: sent %d bytes, http %d", notes.length(), sent);
    if (sent == 204) journal::sent();
  }

  if (!missing.empty() || next.version != m.version) beforeWrite();
  // Not enough room for old and new files together: drop the old ones first.
  // Playback only ever uses files that are present, so this stays safe.
  if (storage::freeBytes() < need + 32 * 1024) storage::removeUnused(next);

  // Work counts each byte twice: received, then written.
  size_t before = 0;
  for (size_t i = 0; i < missing.size(); ++i) {
    int file = i + 1, files = missing.size();
    size_t size = missing[i].size;
    auto report = [&](size_t work) { progress(file, files, (float)work / (2 * size), (float)(before + work) / (2 * need)); };
    report(0);
    if (!download(base, missing[i], report)) return Sync::Failed;
    before += 2 * missing[i].size;
  }

  if (next.version != m.version) {
    if (!storage::save(json)) return Sync::Failed;
  }
  storage::removeUnused(next);
  m = next;

  // Tell the server we hold this version.
  http.begin(base + "/api/peluches/" + id() + "/synchro?version=" + m.version);
  http.POST("");
  http.end();
  return Sync::Ok;
}

void off() {
  WiFi.disconnect(true);
  WiFi.mode(WIFI_OFF);
}

}  // namespace net
