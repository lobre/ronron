// Listens through the microphone during the standby that follows the
// automatic pause, to resume playback on a clear noise (a child waking up).
// The speaker must be off: the StickS3 cannot use both at once.
#pragma once

namespace noise {

// margin: how many dB above the room's background a noise must reach.
void begin(float margin);

// Call often. True when a noise clearly above the room's background is heard.
bool heard();

void end();

// Stops listening for a while, keeping the room's background, and leaves the
// speaker off: the standby listens in short bursts to save the battery.
void pause();
// Listens again after pause(). The background is not measured again: the
// child might be crying right then, and that would become the background.
void resume();
// How long resume() takes before it can tell a noise (the mic settling).
unsigned settleMs();

// Last block level and the background level, in dBFS (for the mic test).
float level();
float background();
// Number of blocks measured so far: tells when level() is new.
unsigned blocks();

}  // namespace noise
