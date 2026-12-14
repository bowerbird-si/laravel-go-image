package image

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"math"
)

const metadataCap = 4 * 1024 * 1024
const pngSignature = "\x89PNG\r\n\x1a\n"

type rasterHeader struct {
	w, h        int
	orientation Orientation
	profile     []byte
}

func malformed(message string) error { return fmt.Errorf("%w: %s", ErrCodec, message) }

func (o Options) checkUnsigned(w, h uint64) error {
	if w > uint64(math.MaxInt) || h > uint64(math.MaxInt) {
		return ErrLimitExceeded
	}
	return o.check(int(w), int(h), 1)
}

func preflightJPEG(data []byte, opts Options) (rasterHeader, error) {
	var info rasterHeader
	if !bytes.HasPrefix(data, []byte("\xff\xd8")) {
		return info, malformed("missing JPEG SOI")
	}

	var icc jpegICC
	budget := metadataCap
	d := data[2:]
	inScan := false
	for len(d) != 0 {
		if inScan {
			at := bytes.IndexByte(d, 0xff)
			if at < 0 {
				break
			}
			d = d[at:]
		}
		if d[0] != 0xff {
			return info, malformed("invalid JPEG marker prefix")
		}
		for len(d) != 0 && d[0] == 0xff {
			d = d[1:]
		}
		if len(d) == 0 {
			break
		}
		marker := d[0]
		d = d[1:]
		if inScan && (marker == 0 || marker >= 0xd0 && marker <= 0xd7) {
			continue
		}
		inScan = false
		switch {
		case marker == 0xd9:
			if info.w == 0 {
				return info, malformed("missing JPEG frame")
			}
			if err := icc.complete(); err != nil {
				return info, err
			}
			if !opts.Strip {
				info.profile = icc.assemble()
			}
			return info, nil
		case marker == 0x01 || marker >= 0xd0 && marker <= 0xd7:
			continue
		case marker == 0 || marker == 0xd8:
			return info, malformed("unexpected JPEG marker")
		}
		if len(d) < 2 {
			break
		}
		length := int(binary.BigEndian.Uint16(d))
		if length < 2 || length > len(d) {
			return info, malformed("invalid JPEG marker length")
		}
		payload := d[2:length]
		d = d[length:]
		if marker >= 0xe0 && marker <= 0xef || marker == 0xfe {
			budget -= len(payload)
			if budget < 0 {
				return info, ErrLimitExceeded
			}
		}
		switch {
		case marker >= 0xc0 && marker <= 0xcf && marker != 0xc4 && marker != 0xc8 && marker != 0xcc:
			if len(payload) < 6 || info.w != 0 {
				return info, malformed("invalid or duplicate JPEG frame")
			}
			w := int(binary.BigEndian.Uint16(payload[3:5]))
			h := int(binary.BigEndian.Uint16(payload[1:3]))
			if err := opts.check(w, h, 1); err != nil {
				return info, err
			}
			info.w, info.h = w, h
		case marker == 0xda:
			if info.w == 0 {
				return info, malformed("JPEG scan precedes frame")
			}
			inScan = true
		case marker == 0xe1 && bytes.HasPrefix(payload, []byte("Exif\x00\x00")):
			if info.orientation == 0 || info.orientation == OrientationNormal {
				info.orientation = exifOrientation(payload)
			}
		case marker == 0xe2 && bytes.HasPrefix(payload, []byte(iccJPEGSignature)):
			if err := icc.add(payload[len(iccJPEGSignature):]); err != nil {
				return info, err
			}
		}
	}
	return info, malformed("truncated JPEG")
}

func preflightPNG(data []byte, opts Options) (rasterHeader, error) {
	var info rasterHeader
	if len(data) < 33 || string(data[:8]) != pngSignature ||
		string(data[12:16]) != "IHDR" || binary.BigEndian.Uint32(data[8:12]) != 13 {
		return info, malformed("missing or invalid PNG IHDR")
	}
	w, h := uint64(binary.BigEndian.Uint32(data[16:20])), uint64(binary.BigEndian.Uint32(data[20:24]))
	if err := opts.checkUnsigned(w, h); err != nil {
		return info, err
	}
	info.w, info.h = int(w), int(h)
	budget := metadataCap
	hasICC := false
	for chunks := data[33:]; len(chunks) != 0; {
		if len(chunks) < 12 {
			break
		}
		n := uint64(binary.BigEndian.Uint32(chunks))
		if n > uint64(len(chunks)-12) {
			return info, malformed("invalid PNG chunk length")
		}
		kind, payload := string(chunks[4:8]), chunks[8:8+int(n)]
		crcData, checksum := chunks[4:8+int(n)], binary.BigEndian.Uint32(chunks[8+int(n):])
		chunks = chunks[12+int(n):]
		switch kind {
		case "IHDR":
			return info, malformed("duplicate PNG IHDR")
		case "IEND":
			if n != 0 {
				return info, malformed("invalid PNG IEND")
			}
			if len(chunks) != 0 {
				return info, malformed("trailing data after PNG IEND")
			}
			return info, nil
		case "eXIf", "iCCP", "tEXt", "zTXt", "iTXt":
			budget -= int(n)
			if budget < 0 {
				return info, ErrLimitExceeded
			}
			if crc32.ChecksumIEEE(crcData) != checksum {
				return info, malformed("invalid PNG metadata checksum")
			}
		}
		switch kind {
		case "eXIf":
			info.orientation = exifOrientation(payload)
		case "iCCP":
			if hasICC {
				return info, malformed("duplicate PNG iCCP")
			}
			hasICC = true
			profile, err := inflateICC(payload)
			if err != nil {
				return info, err
			}
			if !opts.Strip {
				info.profile = profile
			}
		}
	}
	return info, malformed("truncated PNG or missing IEND")
}

func preflightGIF(data []byte, opts Options) (rasterHeader, int, error) {
	var info rasterHeader
	if len(data) < 13 || (string(data[:6]) != "GIF87a" && string(data[:6]) != "GIF89a") {
		return info, 0, malformed("invalid GIF header")
	}
	info.w = int(binary.LittleEndian.Uint16(data[6:8]))
	info.h = int(binary.LittleEndian.Uint16(data[8:10]))
	if err := opts.check(info.w, info.h, 1); err != nil {
		return info, 0, err
	}
	d, err := gifSkipTable(data[13:], data[10])
	if err != nil {
		return info, 0, err
	}
	frames, budget := 0, metadataCap
	for len(d) != 0 {
		block := d[0]
		d = d[1:]
		switch block {
		case 0x3b:
			if frames == 0 {
				return info, 0, malformed("GIF has no frames")
			}
			return info, len(data) - len(d), nil
		case 0x21:
			before := len(d)
			d, err = gifSkipExtension(d)
			if err != nil {
				return info, 0, err
			}
			budget -= before - len(d)
			if budget < 0 {
				return info, 0, ErrLimitExceeded
			}
		case 0x2c:
			if len(d) < 9 {
				return info, 0, malformed("truncated GIF image descriptor")
			}
			x, y := int(binary.LittleEndian.Uint16(d)), int(binary.LittleEndian.Uint16(d[2:]))
			w, h := int(binary.LittleEndian.Uint16(d[4:])), int(binary.LittleEndian.Uint16(d[6:]))
			if err := opts.check(w, h, 1); err != nil {
				return info, 0, err
			}
			if x+w > info.w || y+h > info.h {
				return info, 0, malformed("GIF frame exceeds canvas")
			}
			frames++
			if err := opts.check(info.w, info.h, frames); err != nil {
				return info, 0, err
			}
			d, err = gifSkipTable(d[9:], d[8])
			if err != nil || len(d) == 0 {
				return info, 0, malformed("truncated GIF frame")
			}
			d, err = gifSkipSubBlocks(d[1:])
			if err != nil {
				return info, 0, err
			}
			if !opts.DecodeAnimation {
				return info, len(data) - len(d), nil
			}
		default:
			return info, 0, malformed("invalid GIF block")
		}
	}
	return info, 0, malformed("missing GIF trailer")
}

func gifSkipExtension(d []byte) ([]byte, error) {
	if len(d) < 2 {
		return nil, malformed("truncated GIF extension")
	}
	switch d[0] {
	case 0xf9: // Graphics Control
		if len(d) < 7 || d[1] != 4 || d[6] != 0 {
			return nil, malformed("invalid GIF graphics control extension")
		}
		return d[7:], nil
	case 0x01: // Plain Text
		if d[1] != 12 {
			return nil, malformed("invalid GIF plain text extension")
		}
	case 0xff: // Application
		if d[1] != 11 && d[1] != 10 {
			return nil, malformed("invalid GIF application extension")
		}
	case 0xfe: // Comment
	default:
		return nil, malformed("unknown GIF extension")
	}
	return gifSkipSubBlocks(d[1:])
}

func gifSkipTable(d []byte, packed byte) ([]byte, error) {
	if packed&0x80 == 0 {
		return d, nil
	}
	size := 3 * (2 << (packed & 7))
	if size > len(d) {
		return nil, malformed("truncated GIF color table")
	}
	return d[size:], nil
}

func gifSkipSubBlocks(d []byte) ([]byte, error) {
	for len(d) > 0 {
		size := int(d[0])
		d = d[1:]
		if size == 0 {
			return d, nil
		}
		if size > len(d) {
			break
		}
		d = d[size:]
	}
	return nil, malformed("truncated GIF sub-blocks")
}

func preflightBMP(data []byte, opts Options) (rasterHeader, error) {
	var info rasterHeader
	if len(data) < 26 || string(data[:2]) != "BM" {
		return info, malformed("invalid BMP header")
	}
	dibSize := binary.LittleEndian.Uint32(data[14:18])
	var w, h int64
	switch dibSize {
	case 12:
		w = int64(binary.LittleEndian.Uint16(data[18:20]))
		h = int64(binary.LittleEndian.Uint16(data[20:22]))
	case 40, 52, 56, 108, 124:
		w = int64(int32(binary.LittleEndian.Uint32(data[18:22])))
		h = int64(int32(binary.LittleEndian.Uint32(data[22:26])))
		if h < 0 {
			h = -h
		}
	default:
		return info, malformed("unsupported BMP DIB header")
	}
	if w <= 0 || h <= 0 {
		return info, ErrInvalidGeometry
	}
	if err := opts.checkUnsigned(uint64(w), uint64(h)); err != nil {
		return info, err
	}
	if uint64(dibSize)+14 > uint64(len(data)) {
		return info, malformed("truncated BMP DIB header")
	}
	if dibSize == 124 {
		profileOffset := uint64(binary.LittleEndian.Uint32(data[126:130]))
		profileSize := uint64(binary.LittleEndian.Uint32(data[130:134]))
		if profileSize > metadataCap {
			return info, ErrLimitExceeded
		}
		if profileSize != 0 && (profileOffset < uint64(dibSize) || 14+profileOffset+profileSize > uint64(len(data))) {
			return info, malformed("BMP profile exceeds input")
		}
	}
	info.w, info.h = int(w), int(h)
	return info, nil
}

func preflightTIFF(data []byte, opts Options) (rasterHeader, error) {
	var info rasterHeader
	order, entries, err := tiffDirectory(data)
	if err != nil {
		return info, err
	}
	var w, h uint32
	prev := -1
	budget := uint64(metadataCap)
	fieldSizes := [...]uint64{0, 1, 1, 2, 4, 8, 1, 1, 2, 4, 8, 4, 8, 4}
	for len(entries) != 0 {
		entry := entries[:12]
		entries = entries[12:]
		tag, typ := int(order.Uint16(entry)), int(order.Uint16(entry[2:4]))
		if tag <= prev || typ <= 0 || typ >= len(fieldSizes) {
			return info, malformed("invalid TIFF tag or field type")
		}
		prev = tag
		length := fieldSizes[typ] * uint64(order.Uint32(entry[4:8]))
		if length > budget {
			return info, ErrLimitExceeded
		}
		budget -= length
		var field []byte
		if length <= 4 {
			field = entry[8 : 8+int(length)]
		} else {
			offset := uint64(order.Uint32(entry[8:12]))
			if offset+length > uint64(len(data)) {
				return info, malformed("TIFF field exceeds input")
			}
			field = data[offset : offset+length]
		}
		switch tag {
		case 256:
			w = tiffScalar(order, entry)
		case 257:
			h = tiffScalar(order, entry)
		case 274:
			info.orientation = orientationValue(tiffScalar(order, entry))
		case 34675:
			if !opts.Strip {
				info.profile = field
			}
		}
	}
	if w == 0 || h == 0 {
		return info, malformed("missing TIFF dimensions")
	}
	if err := opts.checkUnsigned(uint64(w), uint64(h)); err != nil {
		return info, err
	}
	info.w, info.h = int(w), int(h)
	return info, nil
}
