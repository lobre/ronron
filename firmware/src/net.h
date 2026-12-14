// Wi-Fi, finding the Ronron server on the network, and syncing the sounds.
#pragma once
#include <Arduino.h>

#include <functional>
#include <vector>

#include "storage.h"

namespace net {

struct Network {
  String ssid;
  String pass;
};

// Networks remembered by the setup portal, most recent first.
std::vector<Network> networks();
void addNetwork(const String& ssid, const String& pass);

// Joins the strongest remembered network in range. False after ~15 s.
bool connect();

// Finds the plush's own server: the remembered address first, then a UDP
// broadcast. The first server found is adopted, and its identity kept:
// other Ronron servers on the network are ignored afterwards.
enum class Found { Mine, OtherOnly, None };
// Fills base with "http://ip:port" when it returns Mine.
// A server that released the plush is never adopted again (see refuse).
Found findServer(String& base);

// Forgets the adopted server: the next one found is adopted instead. It
// also lifts a refusal: the plush may go back to the server that freed it.
void forgetServer();

// Remembers for good a server that released the plush: it is never adopted
// again, until forgetServer() or a full reset.
void refuse(const String& serverId);

// Released and not adopted by another server yet.
bool isFree();

// Called during sync, often while sounds come in: file is the sound being
// received (1-based) out of files; filePart how far it has got, and allPart
// how far all the missing sounds have, from 0 to 1 (receiving and writing
// both count).
using Progress = std::function<void(int file, int files, float filePart, float allPart)>;

// Called once before sync first writes to flash, and only when something
// changed: writing stalls both cores, so it would crackle a playing sound.
using BeforeWrite = std::function<void()>;

// Fetches the manifest and the missing files. On success m holds the new
// manifest, saved to flash; on failure m is left as it was. Released: the
// server let the plush go (it was released from its page), nothing changed.
enum class Sync { Ok, Failed, Released };
Sync sync(const String& base, Manifest& m, const Progress& progress, const BeforeWrite& beforeWrite);

// ID of the adopted server, "" if none.
String serverId();

// Turns the radio off.
void off();

// "14c19fd4f788"
String id();

}  // namespace net
