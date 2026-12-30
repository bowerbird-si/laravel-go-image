package image

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"math"
)

const metadataCap = 4 * 1024 * 1024
const maxJPEGScans = 64
const maxPNGChunks = 4096
const maxTIFFBlocks = 65536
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
	var components [256]uint64
	var maxH, maxV, mcuBlocks, scanPixels uint64
	var scans int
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
		isICC := marker == 0xe2 && bytes.HasPrefix(payload, []byte(iccJPEGSignature))
		if marker >= 0xe0 && marker <= 0xef || marker == 0xfe {
			// ICC fragment numbering bounds framing independently of the raw profile.
			charge := len(payload)
			if isICC {
				charge = max(0, charge-len(iccJPEGSignature)-2)
			}
			budget -= charge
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
			n := int(payload[5])
			if n < 1 || n > 4 || len(payload) != 6+3*n {
				return info, malformed("invalid JPEG frame component count")
			}
			for c := 0; c < n; c++ {
				id, sampling := payload[6+3*c], payload[7+3*c]
				hi, vi := uint64(sampling>>4), uint64(sampling&15)
				if hi == 0 || hi > 4 || vi == 0 || vi > 4 || components[id] != 0 {
					return info, malformed("invalid JPEG frame component")
				}
				components[id] = hi * vi
				maxH, maxV = max(maxH, hi), max(maxV, vi)
			}
			mcuW := (uint64(w) + 8*maxH - 1) / (8 * maxH)
			mcuH := (uint64(h) + 8*maxV - 1) / (8 * maxV)
			mcuBlocks = saturatingMul64(mcuW, mcuH)
			info.w, info.h = w, h
		case marker == 0xda:
			if info.w == 0 {
				return info, malformed("JPEG scan precedes frame")
			}
			if len(payload) < 6 {
				return info, malformed("truncated JPEG scan header")
			}
			n := int(payload[0])
			// The segment length includes the two length bytes.
			if n < 1 || n > 4 || length != 6+2*n {
				return info, malformed("invalid JPEG scan component count")
			}
			var seen [256]bool
			var blocksPerMCU uint64
			for c := 0; c < n; c++ {
				id := payload[1+2*c]
				if components[id] == 0 || seen[id] {
					return info, malformed("invalid JPEG scan component")
				}
				seen[id] = true
				blocksPerMCU = saturatingAdd64(blocksPerMCU, components[id])
			}
			scans++
			// Counting padded MCUs also bounds noninterleaved scans.
			blocks := saturatingMul64(mcuBlocks, blocksPerMCU)
			scanPixels = saturatingAdd64(scanPixels, saturatingMul64(blocks, 64))
			if scans > maxJPEGScans || scanPixels > max(65536, saturatingMul64(opts.MaxPixels, 16)) {
				return info, ErrLimitExceeded
			}
			inScan = true
		case marker == 0xe1 && bytes.HasPrefix(payload, []byte("Exif\x00\x00")):
			if info.orientation == 0 || info.orientation == OrientationNormal {
				info.orientation = exifOrientation(payload)
			}
		case isICC:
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
	for count, chunks := 2, data[33:]; len(chunks) != 0; count++ {
		if count > maxPNGChunks {
			return info, ErrLimitExceeded
		}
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
			if kind == "iCCP" {
				if n > maxPNGICCChunkBytes {
					return info, ErrLimitExceeded
				}
			} else {
				budget -= int(n)
				if budget < 0 {
					return info, ErrLimitExceeded
				}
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
	var tileW, tileH, rows uint32
	var stripOffsets, stripCounts, tileOffsets, tileCounts tiffUintField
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
		count := uint64(order.Uint32(entry[4:8]))
		length := fieldSizes[typ] * count
		if tag == 34675 {
			if length > metadataCap {
				return info, ErrLimitExceeded
			}
		} else {
			if length > budget {
				return info, ErrLimitExceeded
			}
			budget -= length
		}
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
		// A malformed scalar must not be mistaken for a zero layout value.
		if (tag == 278 || tag == 322 || tag == 323) && (count != 1 || (typ != 3 && typ != 4)) {
			return info, malformed("invalid TIFF block dimension field")
		}
		switch tag {
		case 256:
			w = tiffScalar(order, entry)
		case 257:
			h = tiffScalar(order, entry)
		case 258: // BitsPerSample
			if count == 0 || count > 16 || (typ != 1 && typ != 3 && typ != 4) {
				return info, malformed("invalid TIFF bits per sample")
			}
		case 259, 277: // Compression, SamplesPerPixel
			if count != 1 || (typ != 1 && typ != 3 && typ != 4) {
				return info, malformed("invalid TIFF compression or sample count field")
			}
		case 273:
			stripOffsets = tiffUintField{typ, field}
		case 274:
			info.orientation = orientationValue(tiffScalar(order, entry))
		case 278:
			rows = tiffScalar(order, entry)
		case 279:
			stripCounts = tiffUintField{typ, field}
		case 322:
			tileW = tiffScalar(order, entry)
		case 323:
			tileH = tiffScalar(order, entry)
		case 324:
			tileOffsets = tiffUintField{typ, field}
		case 325:
			tileCounts = tiffUintField{typ, field}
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
	blockW, blockH := uint64(w), uint64(h)
	offsets, counts := stripOffsets, stripCounts
	// Match x/image/tiff layout selection. Zero rows means one full-height strip.
	if tileW != 0 {
		blockW, blockH = uint64(tileW), uint64(tileH)
		offsets, counts = tileOffsets, tileCounts
	} else if rows != 0 {
		blockH = min(blockH, uint64(rows))
	}
	if blockW == 0 || blockH == 0 {
		return info, malformed("invalid TIFF block dimensions")
	}
	across := saturatingAdd64(uint64(w), blockW-1) / blockW
	down := saturatingAdd64(uint64(h), blockH-1) / blockH
	blocks := saturatingMul64(across, down)
	padded := saturatingMul64(saturatingMul64(across, blockW), saturatingMul64(down, blockH))
	blockBytes := saturatingMul64(saturatingMul64(blockW, blockH), 8)
	if blocks > maxTIFFBlocks || padded > max(65536, saturatingMul64(opts.MaxPixels, 4)) ||
		blockBytes > saturatingMul64(opts.MaxPixels, 16) {
		return info, ErrLimitExceeded
	}
	if offsets.count() < blocks || counts.count() < blocks {
		return info, malformed("missing or incomplete TIFF block layout")
	}
	inputLen := uint64(len(data))
	compressedLimit := min(uint64(opts.MaxInputBytes), saturatingAdd64(saturatingMul64(inputLen, 2), 4096))
	var compressedBytes uint64
	for n := range int(blocks) {
		offset, count := offsets.at(order, n), counts.at(order, n)
		if saturatingAdd64(offset, count) > inputLen {
			return info, malformed("TIFF block exceeds input")
		}
		compressedBytes = saturatingAdd64(compressedBytes, count)
		if compressedBytes > compressedLimit {
			return info, ErrLimitExceeded
		}
	}

	info.w, info.h = int(w), int(h)
	return info, nil
}

type tiffUintField struct {
	typ  int
	data []byte
}

func (f tiffUintField) count() uint64 {
	switch f.typ {
	case 3:
		return uint64(len(f.data) / 2)
	case 4:
		return uint64(len(f.data) / 4)
	default:
		return 0
	}
}

func (f tiffUintField) at(order binary.ByteOrder, n int) uint64 {
	if f.typ == 3 {
		return uint64(order.Uint16(f.data[n*2:]))
	}
	return uint64(order.Uint32(f.data[n*4:]))
}
