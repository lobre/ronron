// Microphone test build (pio run -e mictest): shows the live level, the
// room background and both thresholds, and logs every noise "event" over
// the serial port, to choose thresholds that only react on purpose.
#ifdef RONRON_MICTEST
#include <M5Unified.h>

#include "noise.h"

namespace {

M5Canvas canvas(&M5.Display);
constexpr float kMin = -75, kMax = 0;  // dBFS shown on the bar
constexpr float kSmall = 14, kBig = 26;  // margins over the background

// A noise event: consecutive blocks at least 8 dB over the background.
bool inEvent = false;
float eventPeak = -120, eventFloor = 0;
unsigned eventBlocks = 0;
String lastEvent = "-";
int smallCount = 0, bigCount = 0;
uint32_t flashUntil = 0;
uint16_t flashColor = 0;

int x(float db) { return 10 + (int)(220 * (constrain(db, kMin, kMax) - kMin) / (kMax - kMin)); }

void draw() {
  float db = noise::level(), bg = noise::background();
  uint16_t bgc = millis() < flashUntil ? flashColor : TFT_WHITE;
  canvas.fillScreen(bgc);
  canvas.setTextColor(TFT_BLACK);
  canvas.setFont(&fonts::FreeSansBold9pt7b);
  canvas.setTextDatum(top_left);
  canvas.drawString("Test du micro", 8, 4);
  canvas.setFont(&fonts::FreeSans9pt7b);
  canvas.drawString(String(db, 0) + " dB  fond " + String(bg, 0), 8, 26);

  // Level bar with the background and both thresholds.
  canvas.fillRoundRect(10, 50, 220, 20, 4, lgfx::color565(230, 230, 230));
  canvas.fillRoundRect(10, 50, max(4, x(db) - 10), 20, 4, lgfx::color565(236, 112, 150));
  canvas.fillRect(x(bg) - 1, 46, 3, 28, TFT_DARKGREY);
  canvas.fillRect(x(bg + kSmall) - 1, 46, 3, 28, TFT_ORANGE);
  canvas.fillRect(x(bg + kBig) - 1, 46, 3, 28, TFT_RED);

  canvas.drawString("petits: " + String(smallCount) + "   gros: " + String(bigCount), 8, 80);
  canvas.drawString("dernier: " + lastEvent, 8, 104);
  canvas.pushSprite(0, 0);
}

}  // namespace

void setup() {
  auto cfg = M5.config();
  M5.begin(cfg);
  M5.Display.setRotation(1);
  M5.Display.setBrightness(80);
  canvas.setColorDepth(16);
  canvas.setPsram(true);
  canvas.createSprite(M5.Display.width(), M5.Display.height());
  M5.Speaker.begin();
  noise::begin(14);
  Serial.println("mictest: event = peak dB over background, duration");
}

void loop() {
  M5.update();
  if (M5.BtnA.wasClicked()) { smallCount = bigCount = 0; lastEvent = "-"; }

  static unsigned seen = 0;
  bool heard = noise::heard();
  if (heard) {
    ++smallCount;
    flashColor = TFT_ORANGE;
    flashUntil = millis() + 600;
  }
  if (noise::blocks() != seen) {
    seen = noise::blocks();
    float db = noise::level(), bg = noise::background();
    bool over = db > bg + 8;
    if (over) {
      if (!inEvent) { inEvent = true; eventPeak = db; eventBlocks = 0; eventFloor = bg; }
      eventPeak = max(eventPeak, db);
      ++eventBlocks;
    } else if (inEvent) {
      inEvent = false;
      float rise = eventPeak - eventFloor;
      int ms = eventBlocks * 50;
      lastEvent = "+" + String(rise, 0) + " dB, " + String(ms / 1000.0f, 2) + " s";
      bool big = rise >= kBig && eventBlocks >= 2;
      if (big) {
        ++bigCount;
        flashColor = TFT_RED;
        flashUntil = millis() + 800;
      }
      Serial.printf("event peak %.1f dBFS, background %.1f, +%.1f dB, %d ms%s%s\n", eventPeak, eventFloor, rise, ms,
                    rise >= kSmall && eventBlocks >= 2 ? "  [petits]" : "", big ? "  [gros]" : "");
    }
    static uint32_t lastDraw = 0;
    if (millis() - lastDraw > 80) { lastDraw = millis(); draw(); }
  }
  delay(2);
}
#endif
