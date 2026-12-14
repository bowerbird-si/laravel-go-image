package image

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"math"
	"testing"
)

func expectReadError(t testing.TB, m *Manager, data []byte, want error) {
	t.Helper()
	if img, err := m.Read(data); img != nil || !errors.Is(err, want) {
		t.Fatalf("Read got %v, %v; want %v", img, err, want)
	}
}

func TestRejectSVG(t *testing.T) {
	for _, tc := range []struct{ name, input string }{
		{"plain", "<svg/>"},
		{"BOM", "\xef\xbb\xbf \n<svg>"},
		{"prolog", "<?xml version='1.0'?>\t<svg xmlns='http://www.w3.org/2000/svg'/>"},
		{"comments", "<!-- one --><!-- two -->\r\n<svg />"},
		{"doctype", "<?xml version='1.0'?>\n<!-- sample -->\n<!DOCTYPE svg SYSTEM 'example'>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !IsSVG([]byte(tc.input)) {
				t.Fatal("IsSVG returned false")
			}
			expectReadError(t, DefaultManager(), []byte(tc.input), ErrSVG)
		})
	}
	if IsSVG([]byte("<svgarbage>")) {
		t.Error("incorrect SVG detection")
	}
	for _, uri := range []string{"data:image/svg+xml;base64,invalid base64", "data:image/svg+xml;charset=utf-8,<svg/>"} {
		if _, err := ReadDataURI(uri); !errors.Is(err, ErrSVG) {
			t.Errorf("ReadDataURI got %v, want ErrSVG", err)
		}
	}
}

func TestRecognizedUnsupported(t *testing.T) {
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"AVIF", []byte("\x00\x00\x00\x10ftypavif\x00\x00\x00\x00")},
		{"AVIS compatible", []byte("\x00\x00\x00\x14ftypisom\x00\x00\x00\x00avis")},
		{"HEIC extended", []byte("\x00\x00\x00\x01ftyp\x00\x00\x00\x00\x00\x00\x00\x18heic\x00\x00\x00\x00")},
		{"HEIF", []byte("\x00\x00\x00\x10ftypmif1\x00\x00\x00\x00")},
		{"JP2", []byte("\x00\x00\x00\x0cjP  ")},
		{"J2K", []byte("\xff\x4f\xff\x51")},
	} {
		t.Run(tc.name, func(t *testing.T) { expectReadError(t, DefaultManager(), tc.data, ErrUnsupported) })
	}
	expectReadError(t, DefaultManager(), []byte("\x00\x00\x00\x24ftypavif\x00\x00\x00\x00"), ErrUnsupportedInput)
}

func largeRasterHeaders() map[Format][]byte {
	pngData := make([]byte, 33)
	copy(pngData, pngSignature)
	binary.BigEndian.PutUint32(pngData[8:], 13)
	copy(pngData[12:], "IHDR")
	binary.BigEndian.PutUint32(pngData[16:], 50000)
	binary.BigEndian.PutUint32(pngData[20:], 50000)

	jpegData := []byte{0xff, 0xd8, 0xff, 0xc0, 0, 8, 8, 0xc3, 0x50, 0xc3, 0x50, 3}
	gifData := []byte{'G', 'I', 'F', '8', '9', 'a', 0x50, 0xc3, 0x50, 0xc3, 0, 0, 0}
	bmpData := make([]byte, 54)
	copy(bmpData, "BM")
	binary.LittleEndian.PutUint32(bmpData[14:], 40)
	binary.LittleEndian.PutUint32(bmpData[18:], 50000)
	binary.LittleEndian.PutUint32(bmpData[22:], 50000)
	tiffData := []byte("II\x2a\x00\x08\x00\x00\x00\x02\x00")
	tiffData = append(tiffData, 0, 1, 4, 0, 1, 0, 0, 0, 0x50, 0xc3, 0, 0)
	tiffData = append(tiffData, 1, 1, 4, 0, 1, 0, 0, 0, 0x50, 0xc3, 0, 0)
	return map[Format][]byte{
		FormatPNG: pngData, FormatJPEG: jpegData, FormatGIF: gifData, FormatBMP: bmpData, FormatTIFF: tiffData,
	}
}

func TestPreflightDimensionBombs(t *testing.T) {
	for format, data := range largeRasterHeaders() {
		t.Run(string(format), func(t *testing.T) {
			expectReadError(t, DefaultManager(), data, ErrLimitExceeded)
		})
	}
	topDown := largeRasterHeaders()[FormatBMP]
	binary.LittleEndian.PutUint32(topDown[18:], 1)
	binary.LittleEndian.PutUint32(topDown[22:], 1<<31)
	expectReadError(t, DefaultManager(), topDown, ErrLimitExceeded)
}

func appendPNGChunk(dst []byte, kind string, payload []byte) []byte {
	dst = binary.BigEndian.AppendUint32(dst, uint32(len(payload)))
	start := len(dst)
	dst = append(dst, kind...)
	dst = append(dst, payload...)
	return binary.BigEndian.AppendUint32(dst, crc32.ChecksumIEEE(dst[start:]))
}

func TestPNGMetadataLimits(t *testing.T) {
	normal := fixtureSource(t, "checker", "png")
	var bomb bytes.Buffer
	bomb.WriteString("test ICC\x00\x00")
	z := zlib.NewWriter(&bomb)
	if _, err := z.Write(make([]byte, metadataCap+1)); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}

	for _, strip := range []bool{false, true} {
		opts := DefaultOptions()
		opts.Strip = strip
		data := appendPNGChunk(bytes.Clone(normal[:33]), "iCCP", bomb.Bytes())
		data = append(data, normal[33:]...)
		expectReadError(t, NewManager(opts), data, ErrLimitExceeded)
	}

	data := appendPNGChunk(bytes.Clone(normal[:33]), "tEXt", make([]byte, metadataCap-40))
	data = appendPNGChunk(data, "iTXt", make([]byte, 41))
	expectReadError(t, DefaultManager(), data, ErrLimitExceeded)

	data = binary.BigEndian.AppendUint32(bytes.Clone(normal[:33]), math.MaxUint32)
	data = append(data, "eXIf\x00\x00\x00\x00"...)
	expectReadError(t, DefaultManager(), data, ErrCodec)
}

func TestGIFFirstFrameAndBudgets(t *testing.T) {
	data := fixtureSource(t, "checker", "animated")
	opts := DefaultOptions()
	opts.MaxFrames = 1
	expectReadError(t, NewManager(opts), data, ErrLimitExceeded)

	opts.MaxFrames = 5
	opts.MaxPixels = 24*16*2 - 1
	expectReadError(t, NewManager(opts), data, ErrLimitExceeded)

	opts.DecodeAnimation = false
	opts.MaxFrames = 1
	opts.MaxPixels = 24 * 16
	header, end, err := preflightGIF(data, opts)
	if err != nil || end >= len(data) || header.w != 24 || header.h != 16 {
		t.Fatalf("first frame preflight got %+v, %d, %v", header, end, err)
	}
	trailingBad := append(bytes.Clone(data[:end]), bytes.Repeat([]byte{0x2c}, 4096)...)
	img, err := NewManager(opts).Read(trailingBad)
	if got := mustImage(t, img, err).FrameCount(); got != 1 {
		t.Fatalf("got %d frames, want one", got)
	}
	opts.DecodeAnimation = true
	expectReadError(t, NewManager(opts), trailingBad, ErrLimitExceeded)
}

func TestGIFManyValidFrames(t *testing.T) {
	f := image.NewPaletted(image.Rect(0, 0, 2, 1), color.Palette{color.Black, color.White})
	anim := gif.GIF{Image: make([]*image.Paletted, 513), Delay: make([]int, 513)}
	for n := range anim.Image {
		anim.Image[n] = f
	}
	var out bytes.Buffer
	if err := gif.EncodeAll(&out, &anim); err != nil {
		t.Fatal(err)
	}
	expectReadError(t, DefaultManager(), out.Bytes(), ErrLimitExceeded)
	opts := DefaultOptions()
	opts.DecodeAnimation = false
	img, err := NewManager(opts).Read(out.Bytes())
	if got := mustImage(t, img, err).FrameCount(); got != 1 {
		t.Fatalf("got %d frames, want one", got)
	}
}

func TestJPEGICCFragments(t *testing.T) {
	valid := fixtureSource(t, "flat", "jpeg")
	appendICC := func(data []byte, n, total byte) []byte {
		data = append(data, 0xff, 0xe2)
		data = binary.BigEndian.AppendUint16(data, uint16(len(iccJPEGSignature)+5))
		data = append(data, iccJPEGSignature...)
		return append(data, n, total, n)
	}
	tests := []struct {
		name      string
		fragments [][2]byte
		want      []byte
	}{
		{"reordered", [][2]byte{{2, 2}, {1, 2}}, []byte{1, 2}},
		{"duplicate", [][2]byte{{1, 2}, {1, 2}}, nil},
		{"missing", [][2]byte{{1, 2}}, nil},
		{"inconsistent", [][2]byte{{1, 2}, {2, 3}}, nil},
		{"out of range", [][2]byte{{0, 1}}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			data := bytes.Clone(valid[:2])
			for _, f := range tc.fragments {
				data = appendICC(data, f[0], f[1])
			}
			data = append(data, valid[2:]...)
			if tc.want == nil {
				expectReadError(t, DefaultManager(), data, ErrCodec)
				return
			}
			img, err := Read(data)
			if !bytes.Equal(mustImage(t, img, err).Profile(), tc.want) {
				t.Fatalf("profile %v, want %v", img.Profile(), tc.want)
			}
		})
	}
}

func TestTIFFOrientationAndICC(t *testing.T) {
	img := makeImage(t, 3, 5).Fill(ColorWhite)
	encoded, err := img.ToTIFF()
	if err != nil {
		t.Fatal(err)
	}
	data := encoded.Bytes()
	order, entries, err := tiffDirectory(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(data)%2 != 0 {
		data = append(data, 0)
	}
	const profile = "synthetic TIFF ICC"
	iccOffset := uint32(len(data))
	data = append(data, profile...)
	if len(data)%2 != 0 {
		data = append(data, 0)
	}
	newIFD := uint32(len(data))
	order.PutUint32(data[4:8], newIFD)
	appendOrder := order.(binary.AppendByteOrder)
	data = appendOrder.AppendUint16(data, uint16(len(entries)/12+2))
	insertedOrientation := false
	for len(entries) > 0 {
		entry := entries[:12]
		entries = entries[12:]
		if !insertedOrientation && order.Uint16(entry) > 274 {
			data = appendOrder.AppendUint16(data, 274)
			data = appendOrder.AppendUint16(data, 3)
			data = appendOrder.AppendUint32(data, 1)
			data = appendOrder.AppendUint16(data, uint16(OrientationRotate90))
			data = append(data, 0, 0)
			insertedOrientation = true
		}
		data = append(data, entry...)
	}
	if !insertedOrientation {
		t.Fatal("expected TIFF writer to emit tags above Orientation")
	}
	data = appendOrder.AppendUint16(data, 34675)
	data = appendOrder.AppendUint16(data, 7)
	data = appendOrder.AppendUint32(data, uint32(len(profile)))
	data = appendOrder.AppendUint32(data, iccOffset)
	data = appendOrder.AppendUint32(data, 0)
	decoded, err := Read(data)
	decoded = mustImage(t, decoded, err)
	if w, h := decoded.Dimensions(); w != 5 || h != 3 || string(decoded.Profile()) != profile {
		t.Errorf("TIFF metadata round-trip: %v, %q", decoded, decoded.Profile())
	}
}
