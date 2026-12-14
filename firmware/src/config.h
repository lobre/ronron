// Ronron firmware constants.
#pragma once
#include <stdint.h>

#define RONRON_FIRMWARE "0.1.0"

// Speaker master volume (0-255) for each of the 4 steps. M5Unified squares
// it (gain = (v/255)^2), so 6 dB apart: -18, -12, -6 and 0 dB. 255 was
// checked by ear on the device: no distortion and no reboot.
static constexpr uint8_t kVolumeTable[4] = {90, 128, 181, 255};
static constexpr int kVolumeSteps = 4;

// The screen stays lit this long after a button press, and the panel itself
// sleeps after a longer idle time (waking it takes ~120 ms).
static constexpr uint32_t kScreenOnMs = 6000;
static constexpr uint32_t kPanelSleepMs = 60000;

// Time to wait for a second click before deciding it was a single click.
static constexpr uint32_t kDoubleClickMs = 300;

// Holding A this long says goodbye and powers off.
static constexpr uint32_t kGoodbyeHoldMs = 2000;
// Both buttons held this long while starting: erase everything, Wi-Fi included.
constexpr uint32_t kFullResetMs = 3000;

// Fades, in milliseconds.
static constexpr uint32_t kCrossfadeMs = 3000;   // between two sounds of the loop
static constexpr uint32_t kSkipFadeMs = 600;     // double click: next sound
static constexpr uint32_t kPauseFadeMs = 400;    // click: pause / play
static constexpr uint32_t kSleepFadeMs = 8000;   // automatic pause
static constexpr uint32_t kWakeFadeMs = 2500;    // resumed by a noise
// The standby listens all the time at first (the child is falling asleep),
// then in bursts: the mic starts every kListenCycleMs and listens kListenMs
// once settled, and the plush sleeps in between. A cry lasts longer than that.
static constexpr uint32_t kListenAllMs = 2 * 60000;
static constexpr uint32_t kListenCycleMs = 20000;
static constexpr uint32_t kListenMs = 3000;

// Noise wake thresholds, in dB above the room's background, for the three
// levels the server offers: "gros" (very loud noises only), "moyen" (a cry,
// a call) and "petit" (smaller noises too). A noise must also last 0.1 s.
static constexpr float kNoiseMargins[3] = {28, 22, 16};

// Battery: once the Wi-Fi is off, the processor runs slower (MP3 decoding
// needs little), and the speaker amplifier is switched off during pauses.
static constexpr uint32_t kCpuMhz = 80;
static constexpr uint32_t kAmpOffMs = 1500;  // after the pause fade
static constexpr uint32_t kIdleSleepMs = 2500;  // no button for that long: light sleep
