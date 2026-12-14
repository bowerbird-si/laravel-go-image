package image

import (
	"bytes"
	"encoding/binary"
	stdimage "image"
	"image/color"
	"image/draw"

	"golang.org/x/image/webp"
)

type webpHeader struct {
	rasterHeader
	x, y, frameW, frameH int
	kind                 string
	stream, alpha        []byte
}

func takeWebPChunk(chunks *[]byte) (string, []byte, error) {
	data := *chunks
	if len(data) < 8 {
		return "", nil, malformed("truncated WebP chunk header")
	}
	n := uint64(binary.LittleEndian.Uint32(data[4:8]))
	padded := n + n%2
	if padded > uint64(len(data)-8) {
		return "", nil, malformed("invalid WebP RIFF chunk bounds")
	}
	if n%2 != 0 && data[8+n] != 0 {
		return "", nil, malformed("nonzero WebP padding")
	}
	*chunks = data[8+int(padded):]
	return string(data[:4]), data[8 : 8+int(n)], nil
}

func le24(d []byte) int { return int(d[0]) | int(d[1])<<8 | int(d[2])<<16 }

func webpDimensions(kind string, data []byte, opts Options) (int, int, error) {
	var w, h int
	switch {
	case kind == "VP8 " && len(data) >= 10 && data[0]&1 == 0 && string(data[3:6]) == "\x9d\x01\x2a":
		w = int(binary.LittleEndian.Uint16(data[6:8]) & 0x3fff)
		h = int(binary.LittleEndian.Uint16(data[8:10]) & 0x3fff)
	case kind == "VP8L" && len(data) >= 5 && data[0] == 0x2f && data[4]>>5 == 0:
		bits := binary.LittleEndian.Uint32(data[1:5])
		w = int(bits&0x3fff) + 1
		h = int((bits>>14)&0x3fff) + 1
	default:
		return 0, 0, malformed("invalid WebP bitstream header")
	}
	return w, h, opts.check(w, h, 1)
}

func verifyWebPStream(kind string, stream []byte, w, h int, opts Options) error {
	sw, sh, err := webpDimensions(kind, stream, opts)
	if err != nil {
		return err
	}
	if sw != w || sh != h {
		return malformed("WebP bitstream dimensions do not match the canvas or frame")
	}
	return nil
}

func preflightWebP(data []byte, opts Options) (webpHeader, error) {
	var info webpHeader
	if len(data) < 12 || len(data)%2 != 0 || string(data[:4]) != "RIFF" ||
		string(data[8:12]) != "WEBP" || uint64(binary.LittleEndian.Uint32(data[4:8]))+8 != uint64(len(data)) {
		return info, malformed("invalid WebP RIFF header or length")
	}

	chunks := data[12:]
	kind, payload, err := takeWebPChunk(&chunks)
	if err != nil {
		return info, err
	}
	if (kind == "VP8 " || kind == "VP8L") && len(chunks) == 0 {
		w, h, err := webpDimensions(kind, payload, opts)
		info.w, info.h, info.frameW, info.frameH = w, h, w, h
		info.kind, info.stream = kind, payload
		return info, err
	}
	if kind != "VP8X" || len(payload) != 10 {
		return info, malformed("invalid WebP first chunk")
	}

	info.w, info.h = le24(payload[4:7])+1, le24(payload[7:10])+1
	if err := opts.check(info.w, info.h, 1); err != nil {
		return info, err
	}
	animated := payload[0]&2 != 0
	hasAnim := false
	frames, budget := 0, min(metadataCap, len(data))
	for len(chunks) != 0 {
		kind, payload, err := takeWebPChunk(&chunks)
		if err != nil {
			return info, err
		}
		switch kind {
		case "EXIF", "ICCP", "XMP ":
			budget -= len(payload)
			if budget < 0 {
				return info, ErrLimitExceeded
			}
			if kind == "ICCP" && !opts.Strip {
				info.profile = payload
			}
			if kind == "EXIF" {
				info.orientation = exifOrientation(payload)
			}
		case "ANIM":
			if !animated || hasAnim || len(payload) != 6 {
				return info, malformed("misplaced or invalid WebP ANIM")
			}
			hasAnim = true
		case "ANMF":
			if !hasAnim {
				return info, malformed("WebP ANMF precedes ANIM")
			}
			frames++
			if err := opts.check(info.w, info.h, frames); err != nil {
				return info, err
			}
			frameInfo, err := preflightWebPFrame(payload, info.w, info.h, opts)
			if err != nil {
				return info, err
			}
			if frames == 1 {
				info.x, info.y, info.frameW, info.frameH = frameInfo.x, frameInfo.y, frameInfo.frameW, frameInfo.frameH
				info.kind, info.stream, info.alpha = frameInfo.kind, frameInfo.stream, frameInfo.alpha
			}
		case "ALPH":
			if animated || info.alpha != nil || info.stream != nil || len(payload) == 0 {
				return info, malformed("misplaced or invalid WebP ALPH")
			}
			info.alpha = payload
		case "VP8 ", "VP8L":
			if animated || info.stream != nil || (info.alpha != nil && kind != "VP8 ") {
				return info, malformed("misplaced WebP bitstream")
			}
			if err := verifyWebPStream(kind, payload, info.w, info.h, opts); err != nil {
				return info, err
			}
			info.frameW, info.frameH = info.w, info.h
			info.kind, info.stream = kind, payload
		case "VP8X", "RIFF", "WEBP":
			return info, malformed("unexpected nested WebP chunk")
		}
	}
	if info.stream == nil {
		return info, malformed("missing WebP bitstream")
	}
	return info, nil
}

func preflightWebPFrame(payload []byte, canvasW, canvasH int, opts Options) (webpHeader, error) {
	var info webpHeader
	if len(payload) < 16 {
		return info, malformed("truncated WebP ANMF")
	}
	info.x, info.y = 2*le24(payload), 2*le24(payload[3:])
	info.frameW, info.frameH = le24(payload[6:])+1, le24(payload[9:])+1
	if err := opts.check(info.frameW, info.frameH, 1); err != nil {
		return info, err
	}
	if info.x+info.frameW > canvasW || info.y+info.frameH > canvasH {
		return info, malformed("WebP frame exceeds canvas")
	}
	chunks := payload[16:]
	kind, stream, err := takeWebPChunk(&chunks)
	if err != nil {
		return info, err
	}
	if kind == "ALPH" {
		if len(stream) == 0 {
			return info, malformed("empty WebP ALPH")
		}
		info.alpha = stream
		kind, stream, err = takeWebPChunk(&chunks)
		if err != nil {
			return info, err
		}
		if kind != "VP8 " {
			return info, malformed("WebP ALPH requires a VP8 bitstream")
		}
	}
	if len(chunks) != 0 {
		return info, malformed("unexpected WebP frame subchunk")
	}
	info.kind, info.stream = kind, stream
	return info, verifyWebPStream(kind, stream, info.frameW, info.frameH, opts)
}

func appendWebPChunk(data []byte, kind string, payload []byte) []byte {
	data = append(data, kind...)
	data = binary.LittleEndian.AppendUint32(data, uint32(len(payload)))
	data = append(data, payload...)
	if len(payload)%2 != 0 {
		data = append(data, 0)
	}
	return data
}

func webpRiff(chunks []byte) []byte {
	data := make([]byte, 0, 12+len(chunks))
	data = append(data, "RIFF"...)
	data = binary.LittleEndian.AppendUint32(data, uint32(len(chunks)+4))
	data = append(data, "WEBP"...)
	return append(data, chunks...)
}

func webpExtended(flags byte, w, h int) [10]byte {
	w--
	h--
	return [10]byte{flags, 0, 0, 0, byte(w), byte(w >> 8), byte(w >> 16), byte(h), byte(h >> 8), byte(h >> 16)}
}

func decodeWebP(info webpHeader) (*stdimage.NRGBA, error) {
	// Hand the codec a still container containing only the validated image payload.
	var chunks []byte
	if info.alpha != nil {
		ext := webpExtended(16, info.frameW, info.frameH)
		chunks = appendWebPChunk(chunks, "VP8X", ext[:])
		chunks = appendWebPChunk(chunks, "ALPH", info.alpha)
	}
	chunks = appendWebPChunk(chunks, info.kind, info.stream)
	decoded, err := webp.Decode(bytes.NewReader(webpRiff(chunks)))
	if err != nil {
		return nil, err
	}
	bounds := decoded.Bounds()
	if bounds.Dx() != info.frameW || bounds.Dy() != info.frameH {
		return nil, malformed("WebP decoded dimensions differ from preflight")
	}
	var frame *stdimage.NRGBA
	switch decoded := decoded.(type) {
	case *stdimage.NYCbCrA:
		// Read straight RGB and alpha separately to retain color at low alpha.
		frame = raster(info.frameW, info.frameH, func(x, y int) Color {
			x, y = x+bounds.Min.X, y+bounds.Min.Y
			px := decoded.NYCbCrAAt(x, y)
			r, g, b := color.YCbCrToRGB(px.Y, px.Cb, px.Cr)
			return Color{r, g, b, px.A}
		})
	default:
		frame = asNRGBA(decoded)
	}
	if info.x == 0 && info.y == 0 && info.w == info.frameW && info.h == info.frameH {
		return frame, nil
	}
	canvas := stdimage.NewNRGBA(stdimage.Rect(0, 0, info.w, info.h))
	rect := frame.Bounds().Add(stdimage.Pt(info.x, info.y))
	draw.Draw(canvas, rect, frame, frame.Bounds().Min, draw.Src)
	return canvas, nil
}

func injectWebPICC(data, profile []byte, w, h int) ([]byte, error) {
	if len(profile) > metadataCap {
		return nil, ErrLimitExceeded
	}
	if len(data) < 12 {
		return nil, malformed("truncated encoded WebP")
	}
	chunks := data[12:]
	kind, payload, err := takeWebPChunk(&chunks)
	if err != nil {
		return nil, err
	}
	var out []byte
	switch {
	case kind == "VP8X" && len(payload) == 10:
		ext := [10]byte(payload)
		ext[0] |= 32
		out = appendWebPChunk(out, "VP8X", ext[:])
	case kind == "VP8 " || kind == "VP8L":
		flags := byte(32)
		if kind == "VP8L" && len(payload) >= 5 && payload[4]&16 != 0 {
			flags |= 16
		}
		ext := webpExtended(flags, w, h)
		out = appendWebPChunk(out, "VP8X", ext[:])
		chunks = data[12:]
	default:
		return nil, malformed("unexpected encoded WebP layout")
	}
	out = appendWebPChunk(out, "ICCP", profile)
	return webpRiff(append(out, chunks...)), nil
}
