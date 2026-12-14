package audio

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"testing"

	"github.com/hajimehoshi/go-mp3"
)

// makeWAV builds a 16-bit PCM WAV with a quiet sine tone.
func makeWAV(rate, channels int, seconds, amp float64) []byte {
	n := int(float64(rate) * seconds)
	var data bytes.Buffer
	for i := range n {
		v := int16(amp * 32767 * math.Sin(2*math.Pi*440*float64(i)/float64(rate)))
		for range channels {
			binary.Write(&data, binary.LittleEndian, v)
		}
	}
	var b bytes.Buffer
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(36+data.Len()))
	b.WriteString("WAVEfmt ")
	binary.Write(&b, binary.LittleEndian, uint32(16))
	binary.Write(&b, binary.LittleEndian, uint16(1))
	binary.Write(&b, binary.LittleEndian, uint16(channels))
	binary.Write(&b, binary.LittleEndian, uint32(rate))
	binary.Write(&b, binary.LittleEndian, uint32(rate*channels*2))
	binary.Write(&b, binary.LittleEndian, uint16(channels*2))
	binary.Write(&b, binary.LittleEndian, uint16(16))
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, uint32(data.Len()))
	b.Write(data.Bytes())
	return b.Bytes()
}

func TestConvertWAV(t *testing.T) {
	res, err := Convert(bytes.NewReader(makeWAV(48000, 2, 10, 0.05)))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(res.Duration-10) > 0.2 {
		t.Errorf("duration = %.2f, want ~10", res.Duration)
	}
	// 64 kbit/s → 8000 bytes per second
	if want := 80000.0; math.Abs(float64(len(res.MP3))-want)/want > 0.05 {
		t.Errorf("size = %d, want ~%.0f", len(res.MP3), want)
	}
	h := res.MP3[:4]
	if h[0] != 0xFF || h[1] != 0xFB || h[2]>>4 != bitrateIndex || h[3]>>6 != 3 {
		t.Errorf("unexpected MP3 header % x (want MPEG-1 L3, 64k, mono)", h)
	}

	// The result must decode, and be louder than the quiet input.
	d, err := mp3.NewDecoder(bytes.NewReader(res.MP3))
	if err != nil {
		t.Fatal(err)
	}
	if d.SampleRate() != SampleRate {
		t.Errorf("rate = %d", d.SampleRate())
	}
	pcm, err := io.ReadAll(d)
	if err != nil {
		t.Fatal(err)
	}
	var sum float64
	n := len(pcm) / 4
	for i := 0; i < len(pcm); i += 4 {
		v := float64(int16(binary.LittleEndian.Uint16(pcm[i:]))) / 32768
		sum += v * v
	}
	rms := math.Sqrt(sum / float64(n))
	if rms < 0.1 || rms > 0.2 {
		t.Errorf("rms after normalization = %.3f, want ~%.2f", rms, targetRMS)
	}
}

func TestConvertRoundTripMP3(t *testing.T) {
	first, err := Convert(bytes.NewReader(makeWAV(22050, 1, 3, 0.5)))
	if err != nil {
		t.Fatal(err)
	}
	second, err := Convert(bytes.NewReader(first.MP3))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(second.Duration-first.Duration) > 0.2 {
		t.Errorf("durations differ: %.2f vs %.2f", first.Duration, second.Duration)
	}
}

func TestConvertRejects(t *testing.T) {
	if _, err := Convert(bytes.NewReader([]byte("hello world, not audio"))); err != ErrUnsupported {
		t.Errorf("err = %v, want ErrUnsupported", err)
	}
	if _, err := Convert(bytes.NewReader(makeWAV(44100, 1, 2, 0))); err != ErrEmpty {
		t.Errorf("err = %v, want ErrEmpty", err)
	}
}

// Every frame must end exactly where the next header starts. A wrong side
// info size in mono (shine-mp3 v0.2.0) made frames overflow.
func TestConvertFramesLineUp(t *testing.T) {
	res, err := Convert(bytes.NewReader(makeWAV(44100, 1, 20, 0.5)))
	if err != nil {
		t.Fatal(err)
	}
	b, frames := res.MP3, 0
	for i := 0; i+4 <= len(b); frames++ {
		if b[i] != 0xFF || b[i+1]&0xE0 != 0xE0 {
			t.Fatalf("frame %d at byte %d: no sync (% x)", frames, i, b[i:i+4])
		}
		pad := int(b[i+2]>>1) & 1
		i += 144*Bitrate*1000/SampleRate + pad
	}
	if frames < 700 {
		t.Errorf("only %d frames", frames)
	}
}
