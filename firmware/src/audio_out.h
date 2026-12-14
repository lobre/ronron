// ESP8266Audio output that feeds one M5.Speaker virtual channel, adapted
// from the M5Unified MP3_with_ESP8266Audio example (AudioOutputM5Speaker.h).
// Decoded PCM goes into buffers used in rotation; a buffer is refilled only
// after the speaker task has released it. Two outputs on two channels let
// two sounds play at once, for crossfades.
#pragma once

#include <AudioOutput.h>
#include <M5Unified.h>

#include <atomic>

class AudioOutputM5Speaker : public AudioOutput {
 public:
  explicit AudioOutputM5Speaker(uint8_t channel) : _ch(channel) {}

  // Call once after M5.begin(), before anything plays: M5.Speaker has a
  // single release callback, shared by every output.
  static void setup() { M5.Speaker.setBufferReleaseCallback(nullptr, released); }

  // Registers this output so the shared callback can find it.
  void attach() { outputs()[_ch] = this; }

  bool begin() override { return true; }

  // The sounds are mono (the server encodes them so): one sample a frame,
  // which makes each buffer last twice as long and halves the mixing.
  bool ConsumeSample(int16_t sample[2]) override {
    if (_pos < kBufSize) {
      _buf[_idx][_pos++] = sample[0];
      return true;
    }
    flush();
    return false;
  }

  void flush() override {
    if (!_pos) return;
    _busy[_idx] = true;
    if (!M5.Speaker.playRaw(_buf[_idx], _pos, hertz, false, 1, _ch)) _busy[_idx] = false;
    if (++_idx >= kBufCount) _idx = 0;
    _pos = 0;
    while (_busy[_idx]) vTaskDelay(1);
  }

  // Lets the queued buffers play out.
  bool stop() override {
    flush();
    for (size_t i = 0; i < kBufCount; ++i)
      while (_busy[i]) vTaskDelay(1);
    return true;
  }

  // Drops what is queued: used to cut a sound short.
  void abort() {
    _pos = 0;
    M5.Speaker.stop(_ch);
    for (size_t i = 0; i < kBufCount; ++i) _busy[i] = false;
  }

  uint8_t channel() const { return _ch; }

 private:
  // M5.Speaker holds only the playing buffer and one waiting, per channel:
  // that waiting buffer is all the margin while the other voice decodes, or
  // a file opens. Long buffers keep crossfades from running dry (crackles).
  static constexpr size_t kBufCount = 3;
  static constexpr size_t kBufSize = 4096;  // mono samples, ~93 ms
  int16_t _buf[kBufCount][kBufSize];
  std::atomic<bool> _busy[kBufCount] = {{false}, {false}, {false}};
  size_t _pos = 0;
  size_t _idx = 0;
  uint8_t _ch;

  static AudioOutputM5Speaker** outputs() {
    static AudioOutputM5Speaker* list[8] = {nullptr};
    return list;
  }

  static void released(void*, const void* data, uint8_t ch) {
    AudioOutputM5Speaker* me = ch < 8 ? outputs()[ch] : nullptr;
    if (!me) return;
    for (size_t i = 0; i < kBufCount; ++i)
      if (data == me->_buf[i]) me->_busy[i] = false;
  }
};
