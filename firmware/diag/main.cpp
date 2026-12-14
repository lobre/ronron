// Ronron — diagnostic firmware.
// Checks what the real firmware will rely on: flash and PSRAM size, MAC
// address, battery, which physical button is BtnA/BtnB, whether the power
// button is visible to the firmware, and the speaker.
#include <M5Unified.h>
#include <WiFi.h>

static void line(int y, const char *label, const String &value) {
  M5.Display.setCursor(4, y);
  M5.Display.printf("%-6s %s", label, value.c_str());
}

static void drawInfo() {
  M5.Display.fillScreen(TFT_BLACK);
  M5.Display.setTextColor(TFT_PINK, TFT_BLACK);
  M5.Display.setCursor(4, 4);
  M5.Display.print("Ronron diag");
  M5.Display.setTextColor(TFT_WHITE, TFT_BLACK);
  line(24, "Flash", String(ESP.getFlashChipSize() / 1024 / 1024) + " Mo");
  line(40, "PSRAM", String(ESP.getPsramSize() / 1024 / 1024) + " Mo");
  line(56, "MAC", WiFi.macAddress());
  line(72, "Batt", String(M5.Power.getBatteryLevel()) + "% " + String(M5.Power.getBatteryVoltage()) + "mV");
  line(88, "Charge", M5.Power.isCharging() ? "oui" : "non");
}

void setup() {
  auto cfg = M5.config();
  M5.begin(cfg);
  WiFi.mode(WIFI_STA);  // needed for the MAC address
  M5.Display.setRotation(1);
  M5.Display.setTextSize(1);
  M5.Speaker.setVolume(120);

  Serial.println();
  Serial.println("=== Ronron diag ===");
  Serial.printf("board id     : %d\n", (int)M5.getBoard());
  Serial.printf("flash        : %u bytes\n", ESP.getFlashChipSize());
  Serial.printf("psram        : %u bytes\n", ESP.getPsramSize());
  Serial.printf("mac          : %s\n", WiFi.macAddress().c_str());
  Serial.printf("battery      : %d %% / %d mV, charging=%d\n", M5.Power.getBatteryLevel(),
                M5.Power.getBatteryVoltage(), M5.Power.isCharging());
  Serial.println("Appuie sur chaque bouton, puis double-clique sur le bouton d'allumage.");
  drawInfo();
  M5.Speaker.tone(880, 120);
}

void report(const char *name, m5::Button_Class &b, int freq) {
  if (b.wasSingleClicked()) { Serial.printf("%s : clic simple\n", name); M5.Speaker.tone(freq, 80); }
  if (b.wasDoubleClicked()) { Serial.printf("%s : double clic\n", name); M5.Speaker.tone(freq, 60); delay(90); M5.Speaker.tone(freq, 60); }
  if (b.wasHold())          { Serial.printf("%s : appui long\n", name); }
}

void loop() {
  M5.update();
  report("BtnA", M5.BtnA, 660);
  report("BtnB", M5.BtnB, 990);
  report("BtnPWR", M5.BtnPWR, 440);

  // Raw GPIO levels, to map BtnA/BtnB to G11/G12 (active low expected).
  static int last11 = -1, last12 = -1;
  int g11 = digitalRead(11), g12 = digitalRead(12);
  if (g11 != last11 || g12 != last12) {
    Serial.printf("GPIO11=%d GPIO12=%d  (BtnA=%d BtnB=%d)\n", g11, g12, M5.BtnA.isPressed(), M5.BtnB.isPressed());
    M5.Display.fillRect(0, 108, 240, 27, TFT_BLACK);
    M5.Display.setCursor(4, 112);
    M5.Display.printf("A:%d B:%d  G11:%d G12:%d", M5.BtnA.isPressed(), M5.BtnB.isPressed(), g11, g12);
    last11 = g11;
    last12 = g12;
  }

  static uint32_t lastBatt = 0;
  if (millis() - lastBatt > 10000) {
    lastBatt = millis();
    drawInfo();
  }
  delay(10);
}
