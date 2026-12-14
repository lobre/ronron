// The plush's clock, and the journal of its naps: when a standby starts,
// when a noise wakes it up, when it ends otherwise. The journal is sent to
// the server at the next sync with it, then forgotten.
//
// The StickS3 has no clock that runs while it is off: the time is fetched
// at each start, from an Internet time server (NTP) as soon as the Wi-Fi is
// up, the Ronron server not needed, or else from the Ronron server's reply.
// It is then known until the plush turns off.
#pragma once
#include <Arduino.h>

namespace journal {

// Asks an Internet time server for the time. Call it once the Wi-Fi is up:
// the answer comes in the background.
void startNtp();

// Waits at most ms for that answer, before the Wi-Fi goes off.
void waitNtp(uint32_t ms);

// Sets the clock from the Ronron server's time (seconds since 1970, UTC).
void setClock(uint32_t unix);

// Seconds since 1970, UTC, or 0 when the time is not known.
uint32_t now();

// Notes an event: 'S' a nap starts; it ends with 'R' a noise woke the plush
// up, 'E' someone pressed a button, 'O' it fell asleep for good (the nap
// time is over), or 'X' it was cut (power button, empty battery), dated
// from the last alive(). Dropped when the time is not known: better nothing
// than a wrong date. Writes to flash: never call it while a sound plays.
void note(char kind);

// Called every minute during a nap: if the plush is cut, the nap is closed
// at the next start, at the last minute it was seen alive.
void alive();

// At start-up, before anything plays: closes a nap left open by a cut.
void closeCut();

// What is waiting to be sent, one "<unix> <kind>" per line.
String pending();

// The server has stored what pending() gave. It is forgotten at the next
// flush(), not now: the welcome sound may be playing, and writing to flash
// would crackle it.
void sent();
void flush();

// Forgets everything at once (the plush was released).
void clear();

}  // namespace journal
