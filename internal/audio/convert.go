package audio

import (
	"bytes"
	"errors"
	"io"
	"math"

	shine "github.com/braheezy/shine-mp3/pkg/mp3"
)

// Output format sent to the plush. 44.1 kHz is MPEG-1, for which 64 kbit/s
// is bitrate index 5 in the MPEG-1 Layer III table.
const (
	SampleRate     = 44100
	Bitrate        = 64 // kbit/s
	bitrateIndex   = 5
	BytesPerSecond = Bitrate * 1000 / 8
)

// Loudness normalization targets.
const (
	targetRMS   = 0.14  // about -17 dBFS on the loud parts
	gateLevel   = 0.006 // windows quieter than this (about -44 dBFS) are ignored
	maxGain     = 20.0
	limiterKnee = 0.7
	silenceTrim = 0.01 // leading/trailing silence threshold
	fadeSeconds = 0.015
)

// ErrEmpty is returned when the file contains no audible sound.
var ErrEmpty = errors.New("le son est vide ou silencieux")

// Result is a converted sound ready for the plush.
type Result struct {
	MP3      []byte
	Duration float64 // seconds
}

// Convert decodes any supported file and returns the plush MP3.
func Convert(r io.Reader) (*Result, error) {
	p, err := decode(r)
	if err != nil {
		return nil, err
	}
	s := trimSilence(p.samples, p.rate)
	if len(s) < p.rate/10 {
		return nil, ErrEmpty
	}
	s = resample(s, p.rate, SampleRate)
	normalize(s)
	fade(s, SampleRate)
	data, err := encode(s)
	if err != nil {
		return nil, err
	}
	return &Result{MP3: data, Duration: float64(len(s)) / SampleRate}, nil
}

// EstimateSize predicts the converted size of a sound of the given length.
func EstimateSize(seconds float64) int64 {
	return int64(seconds * BytesPerSecond)
}

func trimSilence(s []float32, rate int) []float32 {
	start, end := 0, len(s)
	for start < end && abs32(s[start]) < silenceTrim {
		start++
	}
	for end > start && abs32(s[end-1]) < silenceTrim {
		end--
	}
	margin := rate / 20 // keep 50 ms of breathing room
	start = max(0, start-margin)
	end = min(len(s), end+margin)
	return s[start:end]
}

// resample uses linear interpolation, preceded by a simple low-pass when
// downsampling. Plenty for a 1 W speaker.
func resample(s []float32, from, to int) []float32 {
	if from == to {
		return s
	}
	if from > to {
		// one-pole low-pass near the new Nyquist frequency
		rc := 1.0 / (2 * math.Pi * float64(to) * 0.45)
		dt := 1.0 / float64(from)
		a := float32(dt / (rc + dt))
		var y float32
		for i, x := range s {
			y += a * (x - y)
			s[i] = y
		}
	}
	n := int(int64(len(s)) * int64(to) / int64(from))
	out := make([]float32, n)
	ratio := float64(from) / float64(to)
	for i := range out {
		pos := float64(i) * ratio
		j := int(pos)
		frac := float32(pos - float64(j))
		a := s[min(j, len(s)-1)]
		b := s[min(j+1, len(s)-1)]
		out[i] = a + (b-a)*frac
	}
	return out
}

// normalize brings the loud parts of the sound to targetRMS and softly
// limits peaks so nothing clips.
func normalize(s []float32) {
	win := SampleRate / 20
	var sum float64
	var count int
	for i := 0; i+win <= len(s); i += win {
		var e float64
		for _, v := range s[i : i+win] {
			e += float64(v) * float64(v)
		}
		e /= float64(win)
		if math.Sqrt(e) > gateLevel {
			sum += e
			count++
		}
	}
	if count == 0 {
		return
	}
	rms := math.Sqrt(sum / float64(count))
	gain := float32(math.Min(targetRMS/rms, maxGain))
	for i, v := range s {
		s[i] = limit(v * gain)
	}
}

func limit(x float32) float32 {
	a := abs32(x)
	if a <= limiterKnee {
		return x
	}
	var room float32 = 1 - limiterKnee
	y := limiterKnee + room*float32(math.Tanh(float64((a-limiterKnee)/room)))
	if x < 0 {
		return -y
	}
	return y
}

func fade(s []float32, rate int) {
	n := min(int(fadeSeconds*float64(rate)), len(s)/2)
	for i := range n {
		g := float32(i) / float32(n)
		s[i] *= g
		s[len(s)-1-i] *= g
	}
}

func encode(s []float32) ([]byte, error) {
	const frame = shine.GRANULE_SIZE * 2 // MPEG-1 mono: 1152 samples per frame
	padded := (len(s) + frame - 1) / frame * frame
	pcm := make([]int16, padded)
	for i, v := range s {
		pcm[i] = int16(max(-32767, min(32767, v*32767)))
	}
	enc := shine.NewEncoder(SampleRate, 1)
	setBitrate(enc)
	var buf bytes.Buffer
	buf.Grow(int(float64(len(s))/SampleRate*BytesPerSecond) + 4096)
	if err := enc.Write(&buf, pcm); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// setBitrate overrides the encoder's hardcoded 128 kbit/s, recomputing the
// fields NewEncoder derives from it.
func setBitrate(enc *shine.Encoder) {
	enc.Mpeg.Bitrate = Bitrate
	enc.Mpeg.BitrateIndex = bitrateIndex
	slots := float64(enc.Mpeg.GranulesPerFrame) * shine.GRANULE_SIZE / float64(enc.Wave.SampleRate) *
		(float64(enc.Mpeg.Bitrate) * 1000 / float64(enc.Mpeg.BitsPerSlot))
	enc.Mpeg.WholeSlotsPerFrame = int64(slots)
	enc.Mpeg.FracSlotsPerFrame = slots - float64(enc.Mpeg.WholeSlotsPerFrame)
	enc.Mpeg.SlotLag = -enc.Mpeg.FracSlotsPerFrame
	if enc.Mpeg.FracSlotsPerFrame == 0 {
		enc.Mpeg.Padding = 0
	}
}

func abs32(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}
