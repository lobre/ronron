// The little screen: off most of the time, lit for a few seconds when a
// button is pressed, with a short animation for what just changed.
#pragma once
#include <Arduino.h>

namespace ui {

struct View {
  bool paused = false;
  int pos = 0;  // 0-based
  int count = 0;
  String title;
  int volume = 0;  // 0-based step
  String status;   // shown instead of the title when set
  bool cocon = false;  // the sound loops: the plush stays on it
  bool noNap = false;  // no automatic pause on this sound

  float progress = -1;  // how far through the sound (0-1), -1 unknown

  // The settings, shown small: pause after (0 never), then off after, in minutes.
  int pauseMin = 0;
  int offMin = 0;

  int battery = 0;
  bool charging = false;
};

enum class Anim { None, PlayPause, Next, Volume };

// The full-screen microphone meter, to choose the noise threshold.
struct Meter {
  float level = -120;       // dBFS, last 50 ms
  float background = -120;  // the room's background, dBFS
  int choice = 1;           // chosen threshold (index into kNoiseMargins), -1 none
  bool hit = false;         // the chosen threshold was just crossed
  int hits = 0;
};

void begin();

// The plush's name and color (from the web interface), shown in a band at
// the top of every screen.
void setIdentity(const String& name, const String& color);

// Lights the screen at once with the current view (called on press, before
// the click is decided, so the screen is already on when the change comes).
void wake(const View& v);

// Draws the view, animating what changed.
void show(const View& v, Anim anim = Anim::None);

// Turns the backlight, then the panel, off when idle.
void tick();

// A full-screen message (start-up steps, Wi-Fi setup). progress in 0-1
// draws a bar; a negative value draws none.
void message(const String& title, const String& line = "", float progress = -1, const String& big = "");

void off();

// Draws the meter and keeps the screen lit.
void meter(const Meter& m);

// Draws the view again if the screen is lit, without keeping it lit longer.
void refresh(const View& v);

// Keeps the screen lit for at least ms from now.
void stayOn(uint32_t ms);

bool isLit();

}  // namespace ui
