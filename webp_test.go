package image

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"strings"
	"testing"
)

var (
	testVP8  = []byte{0, 0, 0, 0x9d, 1, 0x2a, 4, 0, 4, 0}
	testVP8L = []byte{0x2f, 3, 0xc0, 0, 0}
)

func extendedWebP(flags byte, w, h int) []byte {
	ext := webpExtended(flags, w, h)
	data := appendWebPChunk(nil, "VP8X", ext[:])
	if flags&2 != 0 {
		data = appendWebPChunk(data, "ANIM", make([]byte, 6))
	}
	return data
}

func webpFrameHeader(w, h int) []byte {
	d := make([]byte, 16)
	ext := webpExtended(0, w, h)
	copy(d[6:12], ext[4:10])
	return d
}

func TestWebPMetadataBounds(t *testing.T) {
	for _, kind := range []string{"EXIF", "ICCP", "XMP "} {
		t.Run(kind, func(t *testing.T) {
			d := appendWebPChunk(extendedWebP(0, 4, 4), "VP8L", testVP8L)
			d = append(d, kind...)
			d = binary.LittleEndian.AppendUint32(d, math.MaxUint32)
			expectReadError(t, DefaultManager(), webpRiff(d), ErrCodec)
		})
	}
	data := extendedWebP(40, 4, 4)
	data = appendWebPChunk(data, "ICCP", make([]byte, metadataCap-2))
	data = appendWebPChunk(data, "VP8L", testVP8L)
	data = appendWebPChunk(data, "EXIF", []byte{1, 2, 3})
	for _, strip := range []bool{false, true} {
		opts := DefaultOptions()
		opts.Strip = strip
		expectReadError(t, NewManager(opts), webpRiff(data), ErrLimitExceeded)
	}
}

func TestWebPPadding(t *testing.T) {
	chunks := appendWebPChunk(extendedWebP(0, 4, 4), "VP8L", testVP8L)
	chunks = appendWebPChunk(chunks, "JUNK", []byte{1})
	valid := webpRiff(chunks)
	if _, err := preflightWebP(valid, DefaultOptions()); err != nil {
		t.Fatalf("valid padded chunk: %v", err)
	}
	for name, data := range map[string][]byte{
		"trailing junk":      append(bytes.Clone(valid), 'x', 'x'),
		"truncated padding":  webpRiff(chunks[:len(chunks)-1]),
		"missing chunk data": webpRiff(chunks[:len(chunks)-2]),
		"nonzero padding":    append(bytes.Clone(valid[:len(valid)-1]), 1),
	} {
		t.Run(name, func(t *testing.T) { expectReadError(t, DefaultManager(), data, ErrCodec) })
	}
}

func TestWebPDimensionMismatch(t *testing.T) {
	opts := DefaultOptions()
	opts.MaxDimension = 4
	for _, tc := range []struct {
		kind string
		bits []byte
	}{
		{"VP8 ", []byte{0, 0, 0, 0x9d, 1, 0x2a, 5, 0, 4, 0}},
		{"VP8L", []byte{0x2f, 4, 0xc0, 0, 0}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			still := appendWebPChunk(extendedWebP(0, 4, 4), tc.kind, tc.bits)
			frame := appendWebPChunk(webpFrameHeader(4, 4), tc.kind, tc.bits)
			animated := appendWebPChunk(extendedWebP(2, 4, 4), "ANMF", frame)
			for _, data := range [][]byte{webpRiff(still), webpRiff(animated)} {
				expectReadError(t, DefaultManager(), data, ErrCodec)
				expectReadError(t, NewManager(opts), data, ErrLimitExceeded)
			}
		})
	}
	frame := appendWebPChunk(webpFrameHeader(4, 4), "VP8L", testVP8L)
	frame[0] = 1 // Frame x = 2 makes it exceed the 4x4 canvas.
	expectReadError(t, DefaultManager(), webpRiff(appendWebPChunk(extendedWebP(2, 4, 4), "ANMF", frame)), ErrCodec)
}

func TestWebPAnimationLayoutAndBudget(t *testing.T) {
	first := appendWebPChunk(webpFrameHeader(4, 4), "VP8L", testVP8L)
	animated := appendWebPChunk(extendedWebP(2, 4, 4), "ANMF", first)
	for _, kind := range []string{"ANMF", "RIFF", "EXIF", "ICCP", "XMP ", "JUNK", "VP8L", "ALPH"} {
		t.Run(kind, func(t *testing.T) {
			frame := appendWebPChunk(bytes.Clone(first), kind, testVP8L)
			data := webpRiff(appendWebPChunk(bytes.Clone(animated), "ANMF", frame))
			expectReadError(t, DefaultManager(), data, ErrCodec)
		})
	}
	misplaced := appendWebPChunk(extendedWebP(0, 4, 4), "ANMF", first)
	expectReadError(t, DefaultManager(), webpRiff(misplaced), ErrCodec)

	second := appendWebPChunk(webpFrameHeader(4, 4), "ALPH", make([]byte, 17))
	second = appendWebPChunk(second, "VP8 ", testVP8)
	data := webpRiff(appendWebPChunk(animated, "ANMF", second))
	opts := DefaultOptions()
	opts.MaxPixels = 32
	if _, err := preflightWebP(data, opts); err != nil {
		t.Fatalf("matching budget: %v", err)
	}
	opts.MaxPixels--
	expectReadError(t, NewManager(opts), data, ErrLimitExceeded)
	opts.MaxPixels++
	opts.MaxFrames = 1
	expectReadError(t, NewManager(opts), data, ErrLimitExceeded)
	opts.DecodeAnimation = false
	expectReadError(t, NewManager(opts), data, ErrLimitExceeded)
}

func TestWebPAnimatedFirstFrame(t *testing.T) {
	for _, quality := range []int{100, 75} {
		name := "lossless"
		if quality == 75 {
			name = "lossy with ALPH"
		}
		t.Run(name, func(t *testing.T) {
			original := makeImage(t, 4, 4).Fill(Color{50, 75, 120, 164})
			still, err := original.ToWebP(quality)
			if err != nil {
				t.Fatal(err)
			}
			info, err := preflightWebP(still.Bytes(), DefaultOptions())
			if err != nil {
				t.Fatal(err)
			}
			if quality == 75 && len(info.alpha) == 0 {
				t.Fatal("expected ALPH in lossy source")
			}
			chunks := extendedWebP(18, 8, 8)
			frame := webpFrameHeader(4, 4)
			frame[0], frame[3] = 1, 2 // The frame origin is (2,4).
			if info.alpha != nil {
				frame = appendWebPChunk(frame, "ALPH", info.alpha)
			}
			frame = appendWebPChunk(frame, info.kind, info.stream)
			chunks = appendWebPChunk(chunks, "ANMF", frame)
			img, err := Read(webpRiff(chunks))
			img = mustImage(t, img, err)
			if img.Width() != 8 || img.Height() != 8 || img.FrameCount() != 1 {
				t.Fatalf("decoded first frame: %v", img)
			}
			checkPixel(t, img, 0, 0, ColorTransparent)
			d, err := Read(still.Bytes())
			decoded, _ := mustImage(t, d, err).PickColor(0, 0)
			checkPixel(t, img, 2, 4, decoded)
			checkPixel(t, img, 5, 7, decoded)
		})
	}
}

func TestWebPHuffmanGroupIndexLimit(t *testing.T) {
	const limit = 2600
	// A single meta-image pixel identifies the first disallowed group.
	// No top-level Huffman tables or raster payload follow.
	var meta uint64
	var shift uint
	put := func(value uint64, bits uint) {
		meta |= value << shift
		shift += bits
	}
	put(0, 1) // No transforms.
	put(0, 1) // No top-level color cache.
	put(1, 1) // Meta-image present.
	put(0, 3) // 4x4 tiles (one meta-image pixel).
	put(0, 1) // No meta-image color cache.
	for _, symbol := range []uint64{limit & 255, limit >> 8, 0, 0, 0} {
		put(1, 1) // Simple Huffman code.
		put(0, 1) // One symbol.
		if symbol < 2 {
			put(0, 1)
			put(symbol, 1)
		} else {
			put(1, 1)
			put(symbol, 8)
		}
	}
	body := binary.LittleEndian.AppendUint64(nil, meta)[:(shift+7)/8]
	vp8l := appendWebPChunk(nil, "VP8L", append(bytes.Clone(testVP8L), body...))
	alpha := appendWebPChunk(extendedWebP(16, 4, 4), "ALPH", append([]byte{1}, body...))
	alpha = appendWebPChunk(alpha, "VP8 ", testVP8)
	for name, chunks := range map[string][]byte{"VP8L": vp8l, "compressed ALPH": alpha} {
		t.Run(name, func(t *testing.T) {
			_, err := Read(webpRiff(chunks))
			if !errors.Is(err, ErrCodec) || !strings.Contains(err.Error(), "too many Huffman trees") {
				t.Fatalf("got %v, want Huffman group limit error", err)
			}
		})
	}
}
