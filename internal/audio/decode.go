// Package audio converts any supported sound file into the MP3 format
// played by the plush: mono, fixed sample rate and bitrate, normalized
// loudness. Everything is pure Go so the server stays a single binary.
package audio

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"

	"github.com/hajimehoshi/go-mp3"
	"github.com/jfreymuth/oggvorbis"
	"github.com/mewkiz/flac"
)

// MaxInputSeconds bounds decoding so a huge file cannot exhaust memory.
// The quota is far below this anyway.
const MaxInputSeconds = 30 * 60

// ErrUnsupported is returned when the file format is not recognized.
var ErrUnsupported = errors.New("format audio non reconnu (MP3, WAV, OGG ou FLAC attendu)")

// ErrTooLong is returned when the input exceeds MaxInputSeconds.
var ErrTooLong = errors.New("le son est beaucoup trop long")

// pcm is decoded mono audio in [-1, 1].
type pcm struct {
	samples []float32
	rate    int
}

// decode sniffs the format and decodes to mono float samples.
func decode(r io.Reader) (*pcm, error) {
	br := bufio.NewReaderSize(r, 64*1024)
	head, _ := br.Peek(12)
	switch {
	case len(head) >= 12 && string(head[0:4]) == "RIFF" && string(head[8:12]) == "WAVE":
		return decodeWAV(br)
	case len(head) >= 4 && string(head[0:4]) == "OggS":
		return decodeOGG(br)
	case len(head) >= 4 && string(head[0:4]) == "fLaC":
		return decodeFLAC(br)
	case len(head) >= 3 && string(head[0:3]) == "ID3",
		len(head) >= 2 && head[0] == 0xFF && head[1]&0xE0 == 0xE0:
		return decodeMP3(br)
	}
	return nil, ErrUnsupported
}

// mixer accumulates interleaved frames into mono.
type mixer struct {
	out      []float32
	channels int
	limit    int
}

func newMixer(rate, channels int) *mixer {
	return &mixer{channels: channels, limit: rate * MaxInputSeconds}
}

func (m *mixer) frame(vals []float32) error {
	var s float32
	for _, v := range vals {
		s += v
	}
	m.out = append(m.out, s/float32(len(vals)))
	if len(m.out) > m.limit {
		return ErrTooLong
	}
	return nil
}

func decodeMP3(r io.Reader) (*pcm, error) {
	d, err := mp3.NewDecoder(r)
	if err != nil {
		return nil, fmt.Errorf("MP3 illisible : %w", err)
	}
	m := newMixer(d.SampleRate(), 2)
	buf := make([]byte, 4096*4)
	frame := make([]float32, 2)
	for {
		n, err := io.ReadFull(d, buf)
		n -= n % 4
		for i := 0; i < n; i += 4 {
			frame[0] = float32(int16(binary.LittleEndian.Uint16(buf[i:]))) / 32768
			frame[1] = float32(int16(binary.LittleEndian.Uint16(buf[i+2:]))) / 32768
			if e := m.frame(frame); e != nil {
				return nil, e
			}
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("MP3 illisible : %w", err)
		}
	}
	return &pcm{samples: m.out, rate: d.SampleRate()}, nil
}

func decodeOGG(r io.Reader) (*pcm, error) {
	or, err := oggvorbis.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("OGG illisible : %w", err)
	}
	ch := or.Channels()
	m := newMixer(or.SampleRate(), ch)
	buf := make([]float32, 4096*ch)
	for {
		n, err := or.Read(buf)
		n -= n % ch
		for i := 0; i < n; i += ch {
			if e := m.frame(buf[i : i+ch]); e != nil {
				return nil, e
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("OGG illisible : %w", err)
		}
	}
	return &pcm{samples: m.out, rate: or.SampleRate()}, nil
}

func decodeFLAC(r io.Reader) (*pcm, error) {
	s, err := flac.New(r)
	if err != nil {
		return nil, fmt.Errorf("FLAC illisible : %w", err)
	}
	ch := int(s.Info.NChannels)
	scale := float32(math.Pow(2, float64(s.Info.BitsPerSample-1)))
	m := newMixer(int(s.Info.SampleRate), ch)
	frame := make([]float32, ch)
	for {
		f, err := s.ParseNext()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("FLAC illisible : %w", err)
		}
		n := len(f.Subframes[0].Samples)
		for i := 0; i < n; i++ {
			for c := 0; c < ch; c++ {
				frame[c] = float32(f.Subframes[c].Samples[i]) / scale
			}
			if e := m.frame(frame); e != nil {
				return nil, e
			}
		}
	}
	return &pcm{samples: m.out, rate: int(s.Info.SampleRate)}, nil
}

// decodeWAV handles PCM 8/16/24/32-bit integers and 32/64-bit floats,
// including WAVE_FORMAT_EXTENSIBLE.
func decodeWAV(r io.Reader) (*pcm, error) {
	var hdr [12]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, fmt.Errorf("WAV illisible : %w", err)
	}
	var (
		format, channels, bits uint16
		rate                   uint32
		haveFmt                bool
	)
	for {
		var ch [8]byte
		if _, err := io.ReadFull(r, ch[:]); err != nil {
			return nil, errors.New("WAV illisible : pas de données audio")
		}
		id := string(ch[0:4])
		size := binary.LittleEndian.Uint32(ch[4:8])
		switch id {
		case "fmt ":
			b := make([]byte, size)
			if _, err := io.ReadFull(r, b); err != nil || size < 16 {
				return nil, errors.New("WAV illisible : en-tête invalide")
			}
			format = binary.LittleEndian.Uint16(b[0:])
			channels = binary.LittleEndian.Uint16(b[2:])
			rate = binary.LittleEndian.Uint32(b[4:])
			bits = binary.LittleEndian.Uint16(b[14:])
			if format == 0xFFFE && size >= 26 { // extensible: real format in subformat GUID
				format = binary.LittleEndian.Uint16(b[24:])
			}
			haveFmt = true
			if size%2 == 1 {
				io.CopyN(io.Discard, r, 1)
			}
		case "data":
			if !haveFmt || channels == 0 || rate == 0 {
				return nil, errors.New("WAV illisible : en-tête manquant")
			}
			return readWAVData(io.LimitReader(r, int64(size)), format, int(channels), int(bits), int(rate))
		default:
			if _, err := io.CopyN(io.Discard, r, int64(size)+int64(size%2)); err != nil {
				return nil, errors.New("WAV illisible")
			}
		}
	}
}

func readWAVData(r io.Reader, format uint16, ch, bits, rate int) (*pcm, error) {
	bps := bits / 8
	var conv func([]byte) float32
	switch {
	case format == 1 && bits == 8:
		conv = func(b []byte) float32 { return (float32(b[0]) - 128) / 128 }
	case format == 1 && bits == 16:
		conv = func(b []byte) float32 { return float32(int16(binary.LittleEndian.Uint16(b))) / 32768 }
	case format == 1 && bits == 24:
		conv = func(b []byte) float32 {
			v := int32(uint32(b[0])<<8|uint32(b[1])<<16|uint32(b[2])<<24) >> 8
			return float32(v) / 8388608
		}
	case format == 1 && bits == 32:
		conv = func(b []byte) float32 { return float32(int32(binary.LittleEndian.Uint32(b))) / 2147483648 }
	case format == 3 && bits == 32:
		conv = func(b []byte) float32 { return math.Float32frombits(binary.LittleEndian.Uint32(b)) }
	case format == 3 && bits == 64:
		conv = func(b []byte) float32 { return float32(math.Float64frombits(binary.LittleEndian.Uint64(b))) }
	default:
		return nil, fmt.Errorf("WAV non pris en charge (format %d, %d bits)", format, bits)
	}
	m := newMixer(rate, ch)
	frameBytes := bps * ch
	buf := make([]byte, frameBytes*4096)
	frame := make([]float32, ch)
	for {
		n, err := io.ReadFull(r, buf)
		n -= n % frameBytes
		for i := 0; i < n; i += frameBytes {
			for c := 0; c < ch; c++ {
				frame[c] = conv(buf[i+c*bps:])
			}
			if e := m.frame(frame); e != nil {
				return nil, e
			}
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	return &pcm{samples: m.out, rate: rate}, nil
}
