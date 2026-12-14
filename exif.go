package image

import (
	"bytes"
	"encoding/binary"
)

func tiffDirectory(data []byte) (binary.ByteOrder, []byte, error) {
	if len(data) < 8 {
		return nil, nil, malformed("truncated TIFF header")
	}
	var order binary.ByteOrder
	switch string(data[:4]) {
	case "II\x2a\x00":
		order = binary.LittleEndian
	case "MM\x00\x2a":
		order = binary.BigEndian
	default:
		return nil, nil, malformed("invalid TIFF byte order or magic")
	}
	offset := uint64(order.Uint32(data[4:8]))
	if offset < 8 || offset+2 > uint64(len(data)) {
		return nil, nil, malformed("invalid TIFF directory offset")
	}
	count := uint64(order.Uint16(data[offset:]))
	if count > 256 {
		return nil, nil, ErrLimitExceeded
	}
	start, end := offset+2, offset+2+count*12
	if end > uint64(len(data)) {
		return nil, nil, malformed("truncated TIFF directory")
	}
	return order, data[start:end], nil
}

func tiffScalar(order binary.ByteOrder, entry []byte) uint32 {
	if order.Uint32(entry[4:8]) == 1 {
		switch order.Uint16(entry[2:4]) {
		case 3:
			return uint32(order.Uint16(entry[8:10]))
		case 4:
			return order.Uint32(entry[8:12])
		}
	}
	return 0
}

func orientationValue(value uint32) Orientation {
	if value >= 1 && value <= 8 {
		return Orientation(value)
	}
	return OrientationNormal
}

func exifOrientation(data []byte) Orientation {
	data = bytes.TrimPrefix(data, []byte("Exif\x00\x00"))
	order, entries, err := tiffDirectory(data)
	if err != nil {
		return OrientationNormal
	}
	for len(entries) != 0 {
		entry := entries[:12]
		if order.Uint16(entry) == 274 {
			return orientationValue(tiffScalar(order, entry))
		}
		entries = entries[12:]
	}
	return OrientationNormal
}
