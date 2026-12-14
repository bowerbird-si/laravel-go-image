package image

import (
	"bytes"
	"encoding/base64"
	"errors"
	"math"
	"testing"
)

func tightOptions() Options {
	opts := DefaultOptions()
	opts.MaxDimension, opts.MaxPixels, opts.MaxFrames, opts.MaxInputBytes = 128, 16384, 8, 64*1024
	return opts
}

func assertBounded(t *testing.T, img *Image, opts Options) {
	t.Helper()
	w, h := img.Dimensions()
	if err := opts.check(w, h, img.FrameCount()); err != nil {
		t.Fatalf("out-of-budget image %v: %v", img, err)
	}
	for n, f := range img.frames {
		if f.buf.Rect.Dx() != w || f.buf.Rect.Dy() != h || f.buf.Stride != 4*w || len(f.buf.Pix) != 4*w*h {
			t.Fatalf("inconsistent frame %d", n)
		}
	}
	if len(img.profile) > metadataCap {
		t.Fatal("out-of-budget ICC profile")
	}
}

func addRasterSeeds(f *testing.F) {
	for _, pair := range [][2]string{
		{"checker", "png"}, {"flat", "jpeg"}, {"checker", "gif"}, {"checker", "animated"},
		{"checker", "webp"}, {"gradient", "exif"}, {"alpha", "png"},
	} {
		f.Add(fixtureSource(f, pair[0], pair[1]))
	}
	img := makeImage(f, 4, 3).Fill(ColorRGBA(30, 60, 90, 160))
	for _, format := range []Format{FormatBMP, FormatTIFF, FormatWebP} {
		encoded, err := img.Encode(format, 75)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(encoded.Bytes())
	}
	for _, data := range largeRasterHeaders() {
		f.Add(data)
	}
}

func FuzzRead(f *testing.F) {
	addRasterSeeds(f)
	for _, data := range [][]byte{
		nil, []byte("\xef\xbb\xbf <?xml?> <!--comment--> <!DOCTYPE svg>"),
		[]byte("data:image/svg+xml;base64,c2lnbmF0dXJl"),
		[]byte("II\x2a\x00\xff\xff\xff\xff"), []byte("\xff\xd8\xff"), []byte("GIF89a\x01\x00"),
	} {
		f.Add(data)
	}
	data := fixtureSource(f, "checker", "png")
	f.Add([]byte(base64.StdEncoding.EncodeToString(data)))
	f.Add([]byte("data:image/png;base64," + base64.StdEncoding.EncodeToString(data)))
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, raw := range []bool{false, true} {
			opts := tightOptions()
			opts.AutoOrientation, opts.DecodeAnimation, opts.Strip = !raw, !raw, raw
			m := NewManager(opts)
			img, err := m.Read(data)
			if err == nil {
				if IsSVG(data) || int64(len(data)) > opts.MaxInputBytes {
					t.Fatal("read accepted an SVG or an out-of-budget input")
				}
				assertBounded(t, img, opts)
				if raw && (img.FrameCount() != 1 || len(img.Profile()) != 0) {
					t.Fatal("raw mode kept multiple frames or ICC")
				}
				img.Orient()
				assertBounded(t, img, opts)
			}
			for _, read := range []func(string) (*Image, error){m.ReadBase64, m.ReadDataURI} {
				if result, err := read(string(data)); err == nil {
					assertBounded(t, result, opts)
				}
			}
		}
	})
}

func FuzzWebPContainer(f *testing.F) {
	f.Add(fixtureSource(f, "checker", "webp"))
	f.Add([]byte("EXIF\xff\xff\xff\xff"))
	first := appendWebPChunk(webpFrameHeader(4, 4), "VP8L", testVP8L)
	chunks := appendWebPChunk(extendedWebP(2, 4, 4), "ANMF", first)
	f.Add(chunks)
	f.Add(webpRiff(chunks))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > int(tightOptions().MaxInputBytes)-13 {
			return
		}
		padded := data
		if len(data)%2 != 0 {
			padded = append(bytes.Clone(data), 0)
		}
		for _, candidate := range [][]byte{data, webpRiff(padded)} {
			opts := tightOptions()
			info, err := preflightWebP(candidate, opts)
			if err != nil {
				continue
			}
			if err := opts.check(info.w, info.h, 1); err != nil {
				t.Fatal(err)
			}
			if img, err := NewManager(opts).Read(candidate); err == nil {
				assertBounded(t, img, opts)
				if img.SourceFormat() != FormatWebP || img.FrameCount() != 1 {
					t.Fatal("incorrect WebP decode")
				}
			}
		}
	})
}

type preflightFunc func([]byte, Options) (rasterHeader, error)

func fuzzPreflight(f *testing.F, check preflightFunc, seeds [][]byte, signatures ...string) {
	f.Helper()
	for _, seed := range seeds {
		f.Add(seed)
		for _, sig := range signatures {
			if bytes.HasPrefix(seed, []byte(sig)) {
				f.Add(seed[len(sig):])
			}
		}
	}
	f.Add([]byte{})
	f.Add([]byte{0xff, 0xff, 0xff, 0xff})
	f.Fuzz(func(t *testing.T, data []byte) {
		opts := tightOptions()
		if len(data) > int(opts.MaxInputBytes)-8 {
			return
		}
		inputs := [][]byte{data}
		for _, sig := range signatures {
			inputs = append(inputs, append([]byte(sig), data...))
		}
		for _, candidate := range inputs {
			for _, strip := range []bool{false, true} {
				opts.Strip = strip
				header, err := check(candidate, opts)
				if err != nil {
					continue
				}
				if err := opts.check(header.w, header.h, 1); err != nil {
					t.Fatal(err)
				}
				if img, err := NewManager(opts).Read(candidate); err == nil {
					assertBounded(t, img, opts)
				}
			}
		}
	})
}

func FuzzPNGPreflight(f *testing.F) {
	fuzzPreflight(f, preflightPNG, [][]byte{fixtureSource(f, "alpha", "png"), largeRasterHeaders()[FormatPNG]}, pngSignature)
}

func FuzzJPEGPreflight(f *testing.F) {
	seeds := [][]byte{fixtureSource(f, "flat", "jpeg"), fixtureSource(f, "gradient", "exif"), largeRasterHeaders()[FormatJPEG]}
	fuzzPreflight(f, preflightJPEG, seeds, "\xff\xd8")
}

func FuzzGIFPreflight(f *testing.F) {
	seeds := [][]byte{fixtureSource(f, "checker", "animated"), fixtureSource(f, "checker", "gif"), largeRasterHeaders()[FormatGIF]}
	fuzzPreflight(f, func(data []byte, opts Options) (rasterHeader, error) {
		header, _, err := preflightGIF(data, opts)
		if err == nil {
			opts.DecodeAnimation = false
			_, _, firstErr := preflightGIF(data, opts)
			if firstErr != nil {
				return header, firstErr
			}
		}
		return header, err
	}, seeds, "GIF89a")
}

func FuzzBMPPreflight(f *testing.F) {
	img := makeImage(f, 3, 5).Fill(ColorWhite)
	bmp, err := img.ToBMP()
	if err != nil {
		f.Fatal(err)
	}
	fuzzPreflight(f, preflightBMP, [][]byte{bmp.Bytes(), largeRasterHeaders()[FormatBMP]}, "BM")
}

func FuzzTIFFPreflight(f *testing.F) {
	img := makeImage(f, 3, 5).Fill(ColorRGBA(30, 60, 90, 160))
	tiff, err := img.ToTIFF()
	if err != nil {
		f.Fatal(err)
	}
	fuzzPreflight(f, preflightTIFF, [][]byte{tiff.Bytes(), largeRasterHeaders()[FormatTIFF]}, "II\x2a\x00", "MM\x00\x2a")
}

func FuzzEXIFOrientation(f *testing.F) {
	f.Add([]byte("Exif\x00\x00II\x2a\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00"))
	f.Add([]byte("MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x08\x00\x00"))
	f.Add([]byte("II\x2a\x00\xff\xff\xff\xff"))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, input := range [][]byte{data, append([]byte("Exif\x00\x00"), data...)} {
			o := exifOrientation(input)
			if o < OrientationNormal || o > OrientationRotate270 {
				t.Fatalf("invalid orientation %d", o)
			}
		}
	})
}

func FuzzTransforms(f *testing.F) {
	addRasterSeeds(f)
	f.Add([]byte{12, 8, 60, 100, 8, 0, 40, 120, 0, 7, 42, 255, 7, 30, 4, 14})
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		opts := tightOptions()
		opts.MaxDimension, opts.MaxPixels, opts.MaxFrames = 64, 4096, 4
		m := NewManager(opts)
		byteAt := func(n int) byte {
			if n >= len(data) {
				return 0
			}
			return data[n]
		}
		img, err := m.Read(data)
		if err != nil {
			img, err = m.Create(int(byteAt(0)%24)+1, int(byteAt(1)%24)+1)
			img = mustImage(t, img, err)
		}
		bg := Color{byteAt(2), byteAt(3), byteAt(4), byteAt(5)}
		a := Alignment(byteAt(6) % 9)
		x, y := int(int8(byteAt(7))), int(int8(byteAt(8)))
		w, h := int(byteAt(9)%81)-1, int(byteAt(10)%81)-1
		angle := float64(int8(byteAt(11))) * 3
		if byteAt(12) == 255 {
			angle = math.NaN()
		}
		img.Fill(bg).FillRegion(ColorWhite, x, y)
		operations := []func() error{
			func() error { return img.Resize(w, h) }, func() error { return img.ResizeDown(h, w) },
			func() error { return img.Scale(w, h) }, func() error { return img.ScaleDown(h, w) },
			func() error { return img.Cover(w, h, a) }, func() error { return img.CoverDown(h, w, a) },
			func() error { return img.Pad(w, h, bg, a) }, func() error { return img.Contain(h, w, bg, a) },
			func() error { return img.Crop(w, h, x, y, bg, a) },
			func() error { return img.ResizeCanvasRelative(w, h, bg, a) },
			func() error { return img.Rotate(angle, bg) },
			func() error { return img.Gamma(angle) }, func() error { return img.Pixelate(x) },
			func() error { return img.ReduceColors(y) },
		}
		apply := func(operation func() error) {
			before := img.Clone()
			if err := operation(); err != nil {
				if !errors.Is(err, ErrInvalidGeometry) && !errors.Is(err, ErrLimitExceeded) {
					t.Fatal(err)
				}
				for n, frame := range img.frames {
					old := before.frames[n].buf
					if frame.buf.Rect != old.Rect || !bytes.Equal(frame.buf.Pix, old.Pix) {
						t.Fatalf("operation mutated frame %d on error", n)
					}
				}
			}
			assertBounded(t, img, opts)
		}
		for _, operation := range operations {
			apply(operation)
		}
		img.Flip().Flop().Greyscale().Invert().Brightness(x).Contrast(y).Colorize(x, y, w).Blur(int(byteAt(13) % 4)).Sharpen(h)
		points := []Point{{x, y}, {w, h}, {h, y}, {x, w}}
		for _, operation := range []func() error{
			func() error { return img.DrawRectangle(x, y, w, h, bg, ColorBlack, 2) },
			func() error { return img.DrawEllipse(x, y, h, w, ColorWhite, bg, 3) },
			func() error { return img.DrawLine(x, y, h, w, bg, int(byteAt(14)%8)) },
			func() error { return img.DrawCircle(x, y, w, bg, ColorWhite, 1) },
			func() error { return img.DrawPolygon(points, bg, ColorWhite, 1) },
			func() error { return img.DrawBezier(points, bg, 2) },
		} {
			apply(operation)
		}
		img.Place(img, a, x, y, h).Trim(w)
		assertBounded(t, img, opts)
		formats := []Format{FormatPNG, FormatJPEG, FormatGIF, FormatWebP, FormatBMP, FormatTIFF}
		format := formats[int(byteAt(15))%len(formats)]
		encoded, err := img.Encode(format, int(byteAt(16)))
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := m.Read(encoded.Bytes())
		decoded = mustImage(t, decoded, err)
		assertBounded(t, decoded, opts)
		if decoded.Width() != img.Width() || decoded.Height() != img.Height() || decoded.SourceFormat() != format {
			t.Fatal("encode round trip changed geometry or format")
		}
	})
}
