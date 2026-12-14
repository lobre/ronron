#include "ui.h"

#include <M5Unified.h>

#include "config.h"

namespace ui {
namespace {

M5Canvas canvas(&M5.Display);
bool lit = false;
bool panelAwake = true;
uint32_t litUntil = 0;
uint32_t sleepAt = 0;

String bandName = "Ronron";
uint16_t bandColor = lgfx::color565(0xeb, 0xb8, 0x86);

const uint16_t kBg = lgfx::color565(255, 247, 240);
const uint16_t kInk = lgfx::color565(74, 56, 84);
const uint16_t kPink = lgfx::color565(236, 112, 150);
const uint16_t kSoft = lgfx::color565(250, 214, 226);
const uint16_t kGrey = lgfx::color565(214, 204, 210);
const uint16_t kGreen = lgfx::color565(96, 196, 140);
const uint16_t kOrange = lgfx::color565(250, 170, 60);
const uint16_t kRed = lgfx::color565(240, 80, 80);
const uint16_t kCocon = lgfx::color565(140, 120, 220);      // a looping sound
const uint16_t kCoconSoft = lgfx::color565(224, 216, 250);
const uint16_t kSun = lgfx::color565(250, 180, 60);  // a sound with no nap
const uint16_t kMuted = lgfx::color565(160, 144, 168);

float easeOutBack(float t) {
  const float c1 = 1.70158f, c3 = c1 + 1;
  float u = t - 1;
  return 1 + c3 * u * u * u + c1 * u * u;
}
float easeOut(float t) { return 1 - (1 - t) * (1 - t) * (1 - t); }

// The display font has no accents: "Berceuse étoilée" -> "Berceuse etoilee".
String plain(const String& s) {
  static const char* from[] = {"à", "â", "ä", "ç", "é", "è", "ê", "ë", "î", "ï", "ô", "ö", "ù", "û", "ü", "ÿ", "œ",
                               "À", "Â", "Ç", "É", "È", "Ê", "Î", "Ô", "Ù", "Û", "Œ", "’", "«", "»"};
  static const char* to[] = {"a", "a", "a", "c", "e", "e", "e", "e", "i", "i", "o", "o", "u", "u", "u", "y", "oe",
                             "A", "A", "C", "E", "E", "E", "I", "O", "U", "U", "OE", "'", "\"", "\""};
  String out = s;
  for (size_t i = 0; i < sizeof(from) / sizeof(from[0]); ++i) out.replace(from[i], to[i]);
  String ascii;
  for (char c : out)
    if ((uint8_t)c < 0x80) ascii += c;
  ascii.trim();
  return ascii;
}

// Splits the title into at most two lines that fit in width w.
void wrap(const String& text, int w, String& l1, String& l2) {
  l1 = text;
  l2 = "";
  if (canvas.textWidth(l1) <= w) return;
  int cut = -1;
  for (int i = 0; i < (int)text.length(); ++i)
    if (text[i] == ' ' && canvas.textWidth(text.substring(0, i)) <= w) cut = i;
  if (cut < 0) cut = text.length();
  l1 = text.substring(0, cut);
  l2 = text.substring(cut);
  l2.trim();
  while (canvas.textWidth(l1) > w && l1.length() > 1) l1.remove(l1.length() - 1);
  if (canvas.textWidth(l2) > w) {
    while (canvas.textWidth(l2 + "...") > w && l2.length() > 1) l2.remove(l2.length() - 1);
    l2 += "...";
  }
}

// The band at the top: the plush's color and name, and the battery.
void header(int battery, bool charging) {
  canvas.fillRect(0, 0, canvas.width(), 26, bandColor);
  canvas.setFont(&fonts::FreeSansBold9pt7b);
  canvas.setTextColor(kInk);
  canvas.setTextDatum(middle_left);
  String name = plain(bandName);
  while (canvas.textWidth(name) > 150 && name.length() > 1) name.remove(name.length() - 1);
  canvas.drawString(name, 8, 13);

  if (battery < 0) return;
  int b = constrain(battery, 0, 100);
  uint16_t bc = charging ? kGreen : (b > 40 ? kGreen : (b > 15 ? kOrange : kRed));
  canvas.setTextDatum(middle_right);
  canvas.drawString(String(b) + "%", 234, 13);
  int bx = 234 - canvas.textWidth(String(b) + "%") - 32;
  canvas.fillRoundRect(bx, 6, 26, 14, 3, TFT_WHITE);
  canvas.drawRoundRect(bx, 6, 26, 14, 3, kInk);
  canvas.fillRect(bx + 26, 10, 2, 6, kInk);
  canvas.fillRoundRect(bx + 2, 8, max(3, 22 * b / 100), 10, 2, bc);
}

String minutes(int seconds) {
  if (seconds < 60) return String(seconds) + " s";
  return String((seconds + 59) / 60) + " min";
}

// The two sleep settings, small and grey, bottom left of the title: pause
// after, then off after.
void timers(const View& v) {
  canvas.setFont(&fonts::FreeSans9pt7b);
  canvas.setTextDatum(middle_left);
  canvas.setTextColor(kMuted);
  const int x = 92, y = 122;
  canvas.fillRoundRect(x, y - 6, 3, 12, 1, kMuted);
  canvas.fillRoundRect(x + 6, y - 6, 3, 12, 1, kMuted);
  String pause = v.pauseMin > 0 ? String(v.pauseMin) + "'" : "-";
  canvas.drawString(pause, x + 14, y);
  int mx = x + 14 + canvas.textWidth(pause) + 12;
  canvas.fillCircle(mx + 5, y, 6, kMuted);
  canvas.fillCircle(mx + 8, y - 3, 5, kBg);
  canvas.drawString(String(v.offMin) + "'", mx + 15, y);
}

// One frame. play: scale of the round button (0-1+). slide: title offset in
// pixels. vol: height factor of the last volume bar (0-1).
void render(const View& v, float play, int slide, float vol) {
  canvas.fillScreen(kBg);
  header(v.battery, v.charging);

  if (v.count == 0) {
    canvas.setTextDatum(middle_center);
    canvas.drawString("Pas encore de sons", 120, 62);
    canvas.setFont(&fonts::FreeSans9pt7b);
    canvas.drawString("Ajoute-les depuis l'ordi", 120, 88);
    return;
  }

  // Position, under the round button (in the cocon color for a looping sound).
  canvas.setFont(&fonts::FreeSansBold9pt7b);
  canvas.setTextDatum(middle_center);
  canvas.setTextColor(v.cocon ? kCocon : kPink);
  canvas.drawString(String(v.pos + 1) + " / " + String(v.count), 46, 122);
  // A little sun after it: no automatic pause on this sound.
  if (v.noNap) {
    const int sx = 79, sy = 121;
    for (int i = 0; i < 8; ++i) {
      float a = i * (PI / 4);
      canvas.drawLine(sx + cos(a) * 6, sy + sin(a) * 6, sx + cos(a) * 8, sy + sin(a) * 8, kSun);
    }
    canvas.fillCircle(sx, sy, 4, kSun);
  }

  // Round play/pause button, with a ring that fills like a clock as the
  // sound goes by. A looping (cocon) sound is purple, with an arrow head at
  // the tip of its ring.
  const int cx = 46, cy = 72;
  int r = max(1, (int)(27 * play));
  uint16_t fg = v.cocon ? kCocon : kPink, soft = v.cocon ? kCoconSoft : kSoft;
  canvas.fillArc(cx, cy, r + 10, r + 5, 0, 360, soft);
  if (v.progress >= 0) {
    float end = 270 + 360 * constrain(v.progress, 0.0f, 1.0f);
    if (end > 271) canvas.fillArc(cx, cy, r + 10, r + 5, 270, end, fg);
    if (v.cocon) {
      float a = end * DEG_TO_RAD, rr = r + 7.5f;
      int ax = cx + cos(a) * rr, ay = cy + sin(a) * rr;
      float t = a + HALF_PI;  // direction of travel, clockwise
      canvas.fillTriangle(ax + cos(t) * 7, ay + sin(t) * 7, ax + cos(a) * 6, ay + sin(a) * 6,
                          ax - cos(a) * 6, ay - sin(a) * 6, fg);
    }
  }
  canvas.fillCircle(cx, cy, r, fg);
  float k = r / 30.0f;
  if (v.paused) {
    canvas.fillTriangle(cx - 9 * k, cy - 13 * k, cx - 9 * k, cy + 13 * k, cx + 14 * k, cy, TFT_WHITE);
  } else {
    canvas.fillRoundRect(cx - 11 * k, cy - 12 * k, 8 * k, 24 * k, 2, TFT_WHITE);
    canvas.fillRoundRect(cx + 3 * k, cy - 12 * k, 8 * k, 24 * k, 2, TFT_WHITE);
  }

  // Title, two lines, slides in on "next".
  String title = plain(v.status.isEmpty() ? v.title : v.status);
  if (title.isEmpty()) title = "Son " + String(v.pos + 1);
  canvas.setFont(&fonts::FreeSansBold12pt7b);
  canvas.setTextColor(kInk);
  String l1, l2;
  wrap(title, 150, l1, l2);
  if (!l2.isEmpty() && canvas.textWidth(l2) > 150) {
    canvas.setFont(&fonts::FreeSansBold9pt7b);
    wrap(title, 150, l1, l2);
  }
  canvas.setTextDatum(middle_left);
  int tx = 88 + slide;
  if (l2.isEmpty()) canvas.drawString(l1, tx, 70);
  else {
    canvas.drawString(l1, tx, 58);
    canvas.drawString(l2, tx, 84);
  }

  timers(v);

  // Volume steps, small, bottom right; the current step grows in.
  for (int i = 0; i < kVolumeSteps; ++i) {
    int h = 5 + i * 3, x = 210 + i * 7, base = 129;
    if (i < v.volume) canvas.fillRoundRect(x, base - h, 5, h, 1, kPink);
    else if (i == v.volume) {
      canvas.drawRoundRect(x, base - h, 5, h, 1, kGrey);
      int hh = max(2, (int)(h * vol));
      canvas.fillRoundRect(x, base - hh, 5, hh, 1, kPink);
    } else canvas.drawRoundRect(x, base - h, 5, h, 1, kGrey);
  }
}

void push() { canvas.pushSprite(0, 0); }

}  // namespace

void stayOn(uint32_t ms);

namespace {

void light() {
  if (!panelAwake) {
    M5.Display.wakeup();
    panelAwake = true;
  }
  if (!lit) {
    M5.Display.setBrightness(90);
    lit = true;
  }
  // A start-up message holds the screen for a long time: the first normal
  // view ends that hold.
  if ((int32_t)(litUntil - millis()) > 120000) litUntil = millis();
  stayOn(kScreenOnMs);
  sleepAt = millis() + kPanelSleepMs;
}

}  // namespace

void setIdentity(const String& name, const String& color) {
  struct Fur { const char* name; uint8_t r, g, b; };
  static const Fur furs[] = {{"miel", 0xeb, 0xb8, 0x86},  {"rose", 0xf7, 0xb6, 0xc7}, {"menthe", 0xa3, 0xde, 0xc3},
                             {"lilas", 0xcb, 0xba, 0xf2}, {"ciel", 0xaa, 0xd5, 0xf6}, {"nuage", 0xe9, 0xe4, 0xec}};
  bandName = name.isEmpty() ? "Ronron" : name;
  bandColor = lgfx::color565(furs[0].r, furs[0].g, furs[0].b);
  for (const Fur& f : furs)
    if (color == f.name) bandColor = lgfx::color565(f.r, f.g, f.b);
}

void begin() {
  M5.Display.setRotation(1);
  canvas.setColorDepth(16);
  canvas.setPsram(true);
  canvas.createSprite(M5.Display.width(), M5.Display.height());
  off();
}

void wake(const View& v) {
  if (lit) {
    litUntil = millis() + kScreenOnMs;
    return;
  }
  render(v, 1, 0, 1);
  push();
  light();
}

void show(const View& v, Anim anim) {
  light();
  const int frames = 9;
  for (int f = 1; anim != Anim::None && f <= frames; ++f) {
    float t = (float)f / frames;
    switch (anim) {
      case Anim::PlayPause: render(v, 0.55f + 0.45f * easeOutBack(t), 0, 1); break;
      case Anim::Next: render(v, 1, (int)(150 * (1 - easeOut(t))), 1); break;
      case Anim::Volume: render(v, 1, 0, easeOutBack(t)); break;
      default: break;
    }
    push();
    delay(16);
  }
  render(v, 1, 0, 1);
  push();
}

void tick() {
  uint32_t now = millis();
  if (lit && (int32_t)(now - litUntil) > 0) {
    M5.Display.setBrightness(0);
    lit = false;
  }
  if (!lit && panelAwake && (int32_t)(now - sleepAt) > 0) {
    M5.Display.sleep();
    panelAwake = false;
  }
}

void message(const String& title, const String& line, float progress, const String& big) {
  canvas.fillScreen(kBg);
  header(-1, false);
  canvas.setTextColor(kInk);
  canvas.setTextDatum(middle_center);
  canvas.setFont(&fonts::FreeSans9pt7b);
  String l1, l2;
  // A "\n" in the line chooses where it breaks; otherwise it wraps by itself.
  int nl = line.indexOf('\n');
  if (nl >= 0) {
    l1 = plain(line.substring(0, nl));
    l2 = plain(line.substring(nl + 1));
  } else if (!line.isEmpty()) {
    wrap(plain(line), 224, l1, l2);
  }
  // Lay the parts out in the room under the band (26-135).
  int y;
  if (!big.isEmpty()) y = 42;
  else if (progress >= 0) y = 50;
  else if (line.isEmpty()) y = 80;
  else y = l2.isEmpty() ? 64 : 56;
  // A title too wide for the screen gets a smaller font rather than cut off.
  canvas.setFont(&fonts::FreeSansBold12pt7b);
  if (canvas.textWidth(plain(title)) > 224) canvas.setFont(&fonts::FreeSansBold9pt7b);
  canvas.drawString(plain(title), 120, y);
  canvas.setFont(&fonts::FreeSans9pt7b);
  if (!l1.isEmpty()) canvas.drawString(l1, 120, y + 26);
  if (!l2.isEmpty()) canvas.drawString(l2, 120, y + 45);
  if (!big.isEmpty()) {
    canvas.setFont(&fonts::FreeSansBold18pt7b);
    canvas.setTextColor(kPink);
    canvas.drawString(big, 120, 114);
  }
  if (progress >= 0) {
    canvas.fillRoundRect(30, 108, 180, 12, 6, kSoft);
    canvas.fillRoundRect(30, 108, max(12, (int)(180 * min(progress, 1.0f))), 12, 6, kPink);
  }
  push();
  light();
  litUntil = millis() + 600000;  // stays lit until the next view
}

void meter(const Meter& m) {
  static const char* names[3] = {"Gros", "Pleurs", "Petits"};
  canvas.fillScreen(m.hit ? kSoft : kBg);
  header(-1, false);

  canvas.setTextColor(kInk);
  canvas.setTextDatum(middle_center);
  canvas.setFont(&fonts::FreeSansBold12pt7b);
  canvas.drawString(m.hit ? "Ca me reveillerait !" : "J'ecoute...", 120, 42);

  // The scale follows the room: from just under the background to well over
  // the loudest threshold, so the three marks sit apart.
  const float lo = m.background - 6, hi = m.background + kNoiseMargins[0] + 10;
  auto x = [&](float db) { return 10 + (int)(220 * (constrain(db, lo, hi) - lo) / (hi - lo)); };
  const int top = 62, h = 28;
  canvas.fillRoundRect(10, top, 220, h, 12, kSoft);
  bool over = m.choice >= 0 && m.level > m.background + kNoiseMargins[m.choice];
  canvas.fillRoundRect(10, top, max(24, x(m.level) - 10), h, 12, over ? kPink : kGrey);

  // The three thresholds: the chosen one is thick, with its name in bold.
  for (int i = 0; i < 3; ++i) {
    int tx = x(m.background + kNoiseMargins[i]);
    bool chosen = i == m.choice;
    if (chosen) canvas.fillRoundRect(tx - 2, top - 6, 5, h + 12, 2, kInk);
    else canvas.fillRect(tx, top - 3, 2, h + 6, kInk);
    canvas.setFont(chosen ? &fonts::FreeSansBold9pt7b : &fonts::FreeSans9pt7b);
    canvas.drawString(names[i], tx, i == 1 ? 124 : 106);  // middle one lower, so names never overlap
  }
  // How many times the chosen threshold was crossed, in the band.
  if (m.choice >= 0) {
    canvas.setFont(&fonts::FreeSansBold9pt7b);
    canvas.setTextDatum(middle_right);
    canvas.drawString(String(m.hits) + (m.hits > 1 ? " reveils" : " reveil"), 234, 13);
  }
  push();
  light();
}

void refresh(const View& v) {
  if (!lit) return;
  render(v, 1, 0, 1);
  push();
}

void stayOn(uint32_t ms) {
  uint32_t until = millis() + ms;
  if ((int32_t)(until - litUntil) > 0) litUntil = until;
}

bool isLit() { return lit; }

void off() {
  M5.Display.setBrightness(0);
  M5.Display.sleep();
  lit = false;
  panelAwake = false;
}

}  // namespace ui
