#include "portal.h"

#include <DNSServer.h>
#include <M5Unified.h>
#include <WebServer.h>
#include <WiFi.h>

#include "net.h"
#include "ui.h"

namespace portal {
namespace {

WebServer server(80);
DNSServer dns;
String apName;
String scanned;  // <option> list, built at start
bool saved = false;

const char kHead[] PROGMEM = R"HTML(<!doctype html><html lang="fr"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>Ronron</title><style>
body{margin:0;font-family:system-ui,sans-serif;background:linear-gradient(#fde8ef,#e8f0fd);color:#4a3854;min-height:100vh}
main{max-width:420px;margin:0 auto;padding:28px 20px}
h1{font-size:30px;margin:0 0 6px;text-align:center}.bear{font-size:64px;text-align:center}
p{line-height:1.5;text-align:center}
form{background:#fff;border-radius:28px;padding:22px;box-shadow:0 8px 24px #d8b8c844}
label{display:block;font-weight:700;margin:14px 0 6px}
select,input{width:100%;box-sizing:border-box;font-size:18px;padding:14px 16px;border:2px solid #f3d3df;border-radius:18px;background:#fffafc;color:inherit}
button{margin-top:20px;width:100%;font-size:20px;font-weight:700;padding:16px;border:0;border-radius:99px;background:#ec7096;color:#fff}
a{color:#ec7096}.err{background:#fff0f0;border-radius:18px;padding:12px}
</style></head><body><main><div class="bear">🧸</div>)HTML";

String esc(const String& s) {
  String o;
  for (char c : s) {
    if (c == '<') o += "&lt;";
    else if (c == '>') o += "&gt;";
    else if (c == '&') o += "&amp;";
    else if (c == '"') o += "&quot;";
    else o += c;
  }
  return o;
}

void scan() {
  int n = WiFi.scanNetworks();
  std::vector<String> seen;
  scanned = "";
  for (int i = 0; i < n; ++i) {
    String ssid = WiFi.SSID(i);
    if (ssid.isEmpty() || std::find(seen.begin(), seen.end(), ssid) != seen.end()) continue;
    seen.push_back(ssid);
    scanned += "<option>" + esc(ssid) + "</option>";
  }
  WiFi.scanDelete();
}

void page(const String& body) {
  server.send(200, "text/html; charset=utf-8", String(kHead) + body + "</main></body></html>");
}

void form(const String& error = "") {
  String b = "<h1>Bonjour !</h1><p>Choisis le Wi-Fi de la maison pour que je puisse recevoir mes sons.</p>";
  if (!error.isEmpty()) b += "<p class=err>" + error + "</p>";
  b += "<form method=post action=/save><label for=s>Le Wi-Fi</label><select id=s name=s>" + scanned +
       "</select><label for=p>Son mot de passe</label><input id=p name=p type=password autocomplete=off>"
       "<button>C'est parti !</button></form><p><a href=/rescan>Je ne vois pas mon Wi-Fi</a></p>";
  page(b);
}

void handleSave() {
  String ssid = server.arg("s"), pass = server.arg("p");
  ui::message("J'essaie...", ssid);
  WiFi.begin(ssid.c_str(), pass.c_str());
  uint32_t until = millis() + 15000;
  while (WiFi.status() != WL_CONNECTED && millis() < until) {
    dns.processNextRequest();
    delay(100);
  }
  if (WiFi.status() != WL_CONNECTED) {
    WiFi.disconnect(false);
    ui::message("Oups !", "Mot de passe incorrect ? Reessaie depuis le telephone.", -1, apName);
    form("Je n'arrive pas à me connecter à « " + esc(ssid) + " ». Vérifie le mot de passe.");
    return;
  }
  net::addNetwork(ssid, pass);
  saved = true;
  page("<h1>Merci !</h1><p>Je suis connecté à « " + esc(ssid) +
       " ». Je redémarre pour aller chercher mes sons.</p><p>Tu peux fermer cette page.</p>");
}

}  // namespace

void run() {
  String id = net::id();
  id.toUpperCase();
  apName = "Ronron-" + id.substring(8);
  WiFi.mode(WIFI_AP_STA);
  scan();
  WiFi.softAP(apName.c_str());
  delay(100);
  dns.start(53, "*", WiFi.softAPIP());

  server.on("/", HTTP_GET, [] { form(); });
  server.on("/save", HTTP_POST, handleSave);
  server.on("/rescan", HTTP_GET, [] {
    scan();
    server.sendHeader("Location", "/");
    server.send(302);
  });
  // Phones probe various addresses to detect a captive portal: send them all here.
  server.onNotFound([] {
    server.sendHeader("Location", "http://" + WiFi.softAPIP().toString() + "/");
    server.send(302);
  });
  server.begin();

  ui::message("Wi-Fi a regler", "Sur un telephone, connecte-toi au Wi-Fi :", -1, apName);
  M5.Speaker.tone(880, 80);

  uint32_t until = millis() + 5 * 60 * 1000;
  uint32_t savedAt = 0;
  while (millis() < until) {
    dns.processNextRequest();
    server.handleClient();
    if (saved && !savedAt) {
      savedAt = millis();
      ui::message("Merci !", "Je redemarre pour chercher mes sons.");
    }
    if (savedAt && millis() - savedAt > 2500) ESP.restart();
    delay(2);
  }
  server.stop();
  dns.stop();
  net::off();
}

}  // namespace portal
