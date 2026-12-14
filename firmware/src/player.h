// MP3 playback from LittleFS, decoded in its own task. Two voices on two
// speaker channels make crossfades possible.
#pragma once
#include <Arduino.h>

namespace player {

void begin();

// Starts a file. What was playing fades out over fadeMs while the new file
// fades in (a crossfade); 0 cuts at once. False if the file cannot be opened.
// offset: where to start in the file, in bytes (to resume after a pause).
bool play(const String& path, uint32_t fadeMs = 0, uint32_t offset = 0);

// Fades out over fadeMs, then stops. 0 stops at once.
void stop(uint32_t fadeMs = 0);

// True while the current file plays (not while it only fades out to stop).
bool isPlaying();

// True while any sound still comes out, fading ones included.
bool isBusy();

// Estimated time left in the current file (files are 64 kbit/s).
uint32_t remainingMs();

// Where the current file is, in bytes, and how far through it (0-1, or -1
// when nothing plays).
uint32_t position();
float progress();

// True once after the current file has played to its end.
bool takeFinished();

}  // namespace player
