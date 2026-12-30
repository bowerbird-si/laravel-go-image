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

func TestPNGChunkCount(t *testing.T) {
	normal := fixtureSource(t, "checker", "png")
	count := 1 // IHDR
	for chunks := normal[33:]; len(chunks) != 0; count++ {
		chunks = chunks[12+int(binary.BigEndian.Uint32(chunks)):]
	}
	data := bytes.Clone(normal[:33])
	for range maxPNGChunks - count {
		data = appendPNGChunk(data, "npAD", nil)
	}
	if _, err := Read(append(bytes.Clone(data), normal[33:]...)); err != nil {
		t.Fatalf("at chunk limit: %v", err)
	}
	data = appendPNGChunk(data, "npAD", nil)
	expectReadError(t, DefaultManager(), append(data, normal[33:]...), ErrLimitExceeded)
}

func TestJPEGScanLimits(t *testing.T) {
	// A grayscale progressive frame with a zero DC coefficient and EOB AC symbol.
	jpeg := func(w, h uint16, scans int) []byte {
		data := []byte{0xff, 0xd8}
		marker := func(id byte, payload []byte) {
			data = append(data, 0xff, id)
			data = binary.BigEndian.AppendUint16(data, uint16(len(payload)+2))
			data = append(data, payload...)
		}
		frame := []byte{8}
		frame = binary.BigEndian.AppendUint16(frame, h)
		frame = binary.BigEndian.AppendUint16(frame, w)
		marker(0xc2, append(frame, 1, 1, 0x11, 0))
		for _, table := range []byte{0, 0x10} {
			var huffman [18]byte
			huffman[0], huffman[1] = table, 1
			marker(0xc4, huffman[:])
		}
		for n := range scans {
			first, last := byte(0), byte(0)
			if n != 0 {
				first, last = 1, 63
			}
			marker(0xda, []byte{1, 1, 0, first, last, 0})
			data = append(data, 0x7f)
		}
		return append(data, 0xff, 0xd9)
	}
	img, err := Read(jpeg(1, 1, 2))
	checkPixel(t, mustImage(t, img, err), 0, 0, ColorRGB(128, 128, 128))

	opts := DefaultOptions()
	opts.MaxPixels = 64 * 64
	for _, tc := range []struct {
		name  string
		dim   uint16
		scans int
		want  error
	}{
		{"scan count at limit", 1, maxJPEGScans, nil},
		{"scan count over limit", 1, maxJPEGScans + 1, ErrLimitExceeded},
		{"scan work at limit", 64, 16, nil},
		{"scan work over limit", 64, 17, ErrLimitExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := preflightJPEG(jpeg(tc.dim, tc.dim, tc.scans), opts); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestTIFFBlockLimits(t *testing.T) {
	// Little-endian grayscale TIFF with configurable strip or tile references.
	layout := func(tiled bool, blockH, count, blocks uint32, outside bool) []byte {
		type field struct {
			tag, typ uint16
			value    uint32
		}
		fields := []field{{256, 3, 8}, {257, 3, 8}, {258, 3, 8}, {259, 3, 1}, {262, 3, 1}}
		var offsetTag, countTag uint16
		if tiled {
			offsetTag, countTag = 324, 325
			fields = append(fields, field{277, 3, 1}, field{322, 4, blockH}, field{323, 4, blockH},
				field{offsetTag, 4, 8}, field{countTag, 3, count})
		} else {
			offsetTag, countTag = 273, 279
			fields = append(fields, field{offsetTag, 4, 8}, field{277, 3, 1}, field{278, 4, blockH}, field{countTag, 3, count})
		}
		order := binary.LittleEndian
		data := []byte("II\x2a\x00\x00\x00\x00\x00")
		data = append(data, bytes.Repeat([]byte{80}, int(count))...)
		if outside {
			for n, f := range fields {
				if f.tag == offsetTag {
					fields[n].value = math.MaxUint32
				}
			}
		}
		var directory []byte
		directory = order.AppendUint16(directory, uint16(len(fields)))
		for _, f := range fields {
			n := uint32(1)
			v := f.value
			if f.tag == offsetTag || f.tag == countTag {
				n = blocks
				if n > 2 {
					v = uint32(len(data))
					for range n {
						if f.typ == 3 {
							data = order.AppendUint16(data, uint16(f.value))
						} else {
							data = order.AppendUint32(data, f.value)
						}
					}
				}
			}
			directory = order.AppendUint16(directory, f.tag)
			directory = order.AppendUint16(directory, f.typ)
			directory = order.AppendUint32(directory, n)
			directory = order.AppendUint32(directory, v)
		}
		order.PutUint32(data[4:8], uint32(len(data)))
		return append(data, append(directory, 0, 0, 0, 0)...)
	}
	for _, tag := range []uint16{278, 322, 323} {
		data := layout(false, 0, 64, 1, false)
		if tag != 278 {
			// Append a zero tile dimension after the valid strip tags.
			ifd := binary.LittleEndian.Uint32(data[4:8])
			n := binary.LittleEndian.Uint16(data[ifd:])
			binary.LittleEndian.PutUint16(data[ifd:], n+1)
			data = binary.LittleEndian.AppendUint16(data[:len(data)-4], tag)
			data = append(data, 4, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)
		}
		img, err := Read(data)
		checkPixel(t, mustImage(t, img, err), 7, 7, ColorRGB(80, 80, 80))
	}
	for _, tiled := range []bool{false, true} {
		img, err := Read(layout(tiled, 8, 64, 1, false))
		checkPixel(t, mustImage(t, img, err), 7, 7, ColorRGB(80, 80, 80))
	}
	m := DefaultManager()
	expectReadError(t, m, layout(false, 1, 1024, 8, false), ErrLimitExceeded)
	expectReadError(t, m, layout(false, 8, 64, 1, true), ErrCodec)
	opts := DefaultOptions()
	opts.MaxPixels = 64
	expectReadError(t, NewManager(opts), layout(true, 512, 64, 1, false), ErrLimitExceeded)

	opts = DefaultOptions()
	opts.MaxDimension = 70000
	img, err := NewManager(opts).Create(65536, 1)
	if _, err := mustImage(t, img, err).ToTIFF(); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("oversized TIFF encode: %v", err)
	}
}
