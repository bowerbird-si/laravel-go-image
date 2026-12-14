package image

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"io"
)

const maxPNGICCChunkBytes = metadataCap + 8192

const iccJPEGSignature = "ICC_PROFILE\x00"
const jpegICCChunkSize = 65533 - len(iccJPEGSignature) - 2

type jpegICC struct {
	parts [][]byte
	size  int
}

func (icc *jpegICC) add(payload []byte) error {
	if len(payload) <= 2 {
		return malformed("truncated JPEG ICC fragment")
	}
	index, count := int(payload[0]), int(payload[1])
	if index == 0 || index > count {
		return malformed("invalid JPEG ICC fragment number")
	}
	if icc.parts == nil {
		icc.parts = make([][]byte, count)
	}
	if len(icc.parts) != count || icc.parts[index-1] != nil {
		return malformed("inconsistent JPEG ICC fragments")
	}
	icc.size += len(payload) - 2
	if icc.size > metadataCap {
		return ErrLimitExceeded
	}
	icc.parts[index-1] = payload[2:]
	return nil
}

func (icc *jpegICC) complete() error {
	for _, part := range icc.parts {
		if part == nil {
			return malformed("missing JPEG ICC fragment")
		}
	}
	return nil
}

func (icc *jpegICC) assemble() []byte {
	if len(icc.parts) == 0 {
		return nil
	}
	profile := make([]byte, 0, icc.size)
	for _, part := range icc.parts {
		profile = append(profile, part...)
	}
	return profile
}

func injectJPEGICC(data, profile []byte) ([]byte, error) {
	if len(profile) > metadataCap {
		return nil, ErrLimitExceeded
	}
	count := (len(profile) + jpegICCChunkSize - 1) / jpegICCChunkSize
	overhead := count * (len(iccJPEGSignature) + 2 + 4)
	out := make([]byte, 0, len(data)+len(profile)+overhead)
	out = append(out, data[:2]...)
	for n := 1; len(profile) > 0; n++ {
		size := min(len(profile), jpegICCChunkSize)
		out = append(out, 0xff, 0xe2)
		out = binary.BigEndian.AppendUint16(out, uint16(size+len(iccJPEGSignature)+4))
		out = append(out, iccJPEGSignature...)
		out = append(out, byte(n), byte(count))
		out = append(out, profile[:size]...)
		profile = profile[size:]
	}
	return append(out, data[2:]...), nil
}

func inflateICC(payload []byte) ([]byte, error) {
	i := bytes.IndexByte(payload, 0)
	if i < 1 || i > 79 || i+2 >= len(payload) || payload[i+1] != 0 {
		return nil, malformed("invalid PNG ICC header")
	}
	zr, err := zlib.NewReader(bytes.NewReader(payload[i+2:]))
	if err != nil {
		return nil, malformed("invalid PNG ICC zlib stream")
	}
	defer zr.Close()
	profile, err := io.ReadAll(io.LimitReader(zr, metadataCap+1))
	if len(profile) > metadataCap {
		return nil, ErrLimitExceeded
	}
	if err != nil {
		return nil, malformed("invalid PNG ICC profile data")
	}
	return profile, nil
}

func injectPNGICC(data, profile []byte) ([]byte, error) {
	if len(profile) > metadataCap {
		return nil, ErrLimitExceeded
	}
	var payload bytes.Buffer
	payload.WriteString("ICC Profile\x00\x00")
	z := zlib.NewWriter(&payload)
	_, _ = z.Write(profile)
	_ = z.Close()
	if payload.Len() > maxPNGICCChunkBytes {
		return nil, ErrLimitExceeded
	}
	out := make([]byte, 0, len(data)+payload.Len()+12)
	out = append(out, data[:33]...)
	out = binary.BigEndian.AppendUint32(out, uint32(payload.Len()))
	start := len(out)
	out = append(out, "iCCP"...)
	out = append(out, payload.Bytes()...)
	out = binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(out[start:]))
	return append(out, data[33:]...), nil
}
