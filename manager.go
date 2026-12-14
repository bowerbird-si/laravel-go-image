package image

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	stdimage "image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
)

// FrameInput is a PHP animation frame and delay, e.g. FrameInput{img, 100*time.Millisecond}.
type FrameInput struct {
	Image *Image
	Delay time.Duration
}

// Manager is PHP's ImageManager, e.g. DefaultManager().Create(24, 16).
type Manager struct{ options Options }

// DefaultManager returns the default PHP ImageManager equivalent, e.g. DefaultManager().Read(data).
func DefaultManager() *Manager { return NewManager(DefaultOptions()) }

// NewManager configures PHP's ImageManager equivalent, e.g. NewManager(DefaultOptions()).
func NewManager(opts Options) *Manager { return &Manager{options: opts} }

// Options returns a copy of PHP's driver config equivalent, e.g. manager.Options().Strip.
func (m *Manager) Options() Options { return m.options }

// Create makes a transparent canvas, like PHP ImageManager::create, e.g. m.Create(24, 16).
func (m *Manager) Create(width, height int) (*Image, error) {
	if err := m.options.check(width, height, 1); err != nil {
		return nil, err
	}
	return newImage([]frame{{buf: stdimage.NewNRGBA(stdimage.Rect(0, 0, width, height))}}, m.options, ""), nil
}

// Animate copies the first frame from each input, like PHP ImageManager::animate.
// For example, m.Animate(frames, 0) makes an animation that loops indefinitely.
func (m *Manager) Animate(frames []FrameInput, loops int) (*Image, error) {
	if len(frames) == 0 || frames[0].Image == nil {
		return nil, ErrInvalidGeometry
	}
	w, h := frames[0].Image.Dimensions()
	if err := m.options.check(w, h, len(frames)); err != nil {
		return nil, err
	}
	for _, frame := range frames {
		if frame.Image == nil || frame.Image.Width() != w || frame.Image.Height() != h || frame.Delay < 0 {
			return nil, ErrInvalidGeometry
		}
	}
	out := make([]frame, len(frames))
	for n, input := range frames {
		out[n] = frame{input.Image.ToNRGBA(), input.Delay}
	}
	img := newImage(out, m.options, FormatGIF)
	img.SetLoops(loops)
	return img, nil
}

// Read decodes raster bytes, like PHP ImageManager::read, e.g. m.Read(pngData).
func (m *Manager) Read(data []byte) (*Image, error) {
	if int64(len(data)) > m.options.MaxInputBytes {
		return nil, ErrLimitExceeded
	}
	if IsSVG(data) {
		return nil, ErrSVG
	}
	opts := m.options
	var header rasterHeader
	var decoded stdimage.Image
	var err error
	var format Format
	reader := bytes.NewReader(data)
	switch {
	case bytes.HasPrefix(data, []byte(pngSignature)):
		format = FormatPNG
		if header, err = preflightPNG(data, opts); err == nil {
			decoded, err = png.Decode(reader)
		}
	case bytes.HasPrefix(data, []byte("\xff\xd8")):
		format = FormatJPEG
		if header, err = preflightJPEG(data, opts); err == nil {
			decoded, err = jpeg.Decode(reader)
		}
	case bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a")):
		return m.readGIF(data)
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		format = FormatWebP
		var webpInfo webpHeader
		if webpInfo, err = preflightWebP(data, opts); err == nil {
			header = webpInfo.rasterHeader
			decoded, err = decodeWebP(webpInfo)
		}
	case bytes.HasPrefix(data, []byte("BM")):
		format = FormatBMP
		if header, err = preflightBMP(data, opts); err == nil {
			decoded, err = bmp.Decode(reader)
		}
	case bytes.HasPrefix(data, []byte("II\x2a\x00")) || bytes.HasPrefix(data, []byte("MM\x00\x2a")):
		format = FormatTIFF
		if header, err = preflightTIFF(data, opts); err == nil {
			decoded, err = tiff.Decode(reader)
		}
	default:
		if unsupportedSignature(data) {
			return nil, ErrUnsupported
		}
		return nil, ErrUnsupportedInput
	}
	if err != nil {
		return nil, readError(format, err)
	}
	if decoded.Bounds().Dx() != header.w || decoded.Bounds().Dy() != header.h {
		return nil, malformed("decoded dimensions differ from preflight")
	}
	img := newImage([]frame{{buf: decodedRaster(decoded, format)}}, opts, format)
	img.profile = slices.Clone(header.profile)
	if header.orientation != 0 {
		img.orientation = header.orientation
	}
	if opts.AutoOrientation {
		img.Orient()
	}
	return img, nil
}

func readError(format Format, err error) error {
	if errors.Is(err, ErrLimitExceeded) || errors.Is(err, ErrInvalidGeometry) || errors.Is(err, ErrCodec) {
		return fmt.Errorf("%s: %w", format, err)
	}
	return fmt.Errorf("%s: %w: %w", format, ErrCodec, err)
}

func (m *Manager) readGIF(data []byte) (*Image, error) {
	header, end, err := preflightGIF(data, m.options)
	if err != nil {
		return nil, err
	}
	reader := bytes.NewReader(data[:end])
	canvas := stdimage.NewNRGBA(stdimage.Rect(0, 0, header.w, header.h))
	if !m.options.DecodeAnimation {
		first, err := gif.Decode(reader)
		if err != nil {
			return nil, readError(FormatGIF, err)
		}
		var background color.NRGBA
		if paletted, ok := first.(*stdimage.Paletted); ok {
			background = gifBackground(data, paletted)
		}
		draw.Draw(canvas, canvas.Bounds(), stdimage.NewUniform(background), stdimage.Point{}, draw.Src)
		draw.Draw(canvas, first.Bounds(), first, first.Bounds().Min, draw.Over)
		return newImage([]frame{{buf: canvas}}, m.options, FormatGIF), nil
	}
	animation, err := gif.DecodeAll(reader)
	if err != nil {
		return nil, readError(FormatGIF, err)
	}
	if len(animation.Image) == 0 {
		return nil, readError(FormatGIF, malformed("GIF has no frames"))
	}
	background := gifBackground(data, animation.Image[0])
	draw.Draw(canvas, canvas.Bounds(), stdimage.NewUniform(background), stdimage.Point{}, draw.Src)
	frames := make([]frame, len(animation.Image))
	for n, src := range animation.Image {
		disposal := animation.Disposal[n]
		var restore *stdimage.NRGBA
		if disposal == gif.DisposalPrevious {
			restore = copyNRGBA(canvas)
		}
		draw.Draw(canvas, src.Bounds(), src, src.Bounds().Min, draw.Over)
		frames[n] = frame{copyNRGBA(canvas), time.Duration(animation.Delay[n]) * 10 * time.Millisecond}
		switch disposal {
		case gif.DisposalBackground:
			bg := gifBackground(data, src)
			draw.Draw(canvas, src.Bounds(), stdimage.NewUniform(bg), stdimage.Point{}, draw.Src)
		case gif.DisposalPrevious:
			canvas = restore
		}
	}
	img := newImage(frames, m.options, FormatGIF)
	img.loops = animation.LoopCount
	return img, nil
}

func gifBackground(data []byte, frame *stdimage.Paletted) color.NRGBA {
	index := int(data[11])
	if data[10]&0x80 == 0 || index >= 2<<(data[10]&7) {
		return color.NRGBA{}
	}
	if index < len(frame.Palette) {
		if _, _, _, a := frame.Palette[index].RGBA(); a == 0 {
			return color.NRGBA{}
		}
	}
	p := data[13+3*index:]
	return color.NRGBA{R: p[0], G: p[1], B: p[2], A: 255}
}

func decodedRaster(src stdimage.Image, format Format) *stdimage.NRGBA {
	// PHP's JPEG driver reconstructs subsampled chroma with a triangle filter.
	// Go exposes the original planes, so perform that reconstruction here.
	if format == FormatJPEG {
		if ycc, ok := src.(*stdimage.YCbCr); ok {
			return jpegRaster(ycc)
		}
	}
	return asNRGBA(src)
}

func jpegRaster(src *stdimage.YCbCr) *stdimage.NRGBA {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	horizontal := src.SubsampleRatio == stdimage.YCbCrSubsampleRatio422 || src.SubsampleRatio == stdimage.YCbCrSubsampleRatio420
	vertical := src.SubsampleRatio == stdimage.YCbCrSubsampleRatio440 || src.SubsampleRatio == stdimage.YCbCrSubsampleRatio420
	return raster(w, h, func(x, y int) Color {
		sx, sy := x, y
		if horizontal {
			sx = clamp(x+2*(x%2)-1, 0, w-1)
		}
		if vertical {
			sy = clamp(y+2*(y%2)-1, 0, h-1)
		}
		center := src.COffset(x, y)
		neighborX := src.COffset(sx, y)
		neighborY := src.COffset(x, sy)
		diagonal := src.COffset(sx, sy)
		reconstruct := func(plane []byte) uint8 {
			c := int(plane[center])
			switch {
			case horizontal && vertical:
				return uint8((9*c + 3*int(plane[neighborX]) + 3*int(plane[neighborY]) + int(plane[diagonal]) + 8 - x%2) / 16)
			case horizontal:
				return uint8((3*c + int(plane[neighborX]) + 1 + x%2) / 4)
			case vertical:
				return uint8((3*c + int(plane[neighborY]) + 1 + y%2) / 4)
			default:
				return uint8(c)
			}
		}
		r, g, b := color.YCbCrToRGB(src.Y[src.YOffset(x, y)], reconstruct(src.Cb), reconstruct(src.Cr))
		return ColorRGB(r, g, b)
	})
}

func asNRGBA(src stdimage.Image) *stdimage.NRGBA {
	if buf, ok := src.(*stdimage.NRGBA); ok && buf.Bounds().Min == (stdimage.Point{}) {
		return buf
	}
	b := src.Bounds()
	return raster(b.Dx(), b.Dy(), func(x, y int) Color {
		switch c := src.At(x+b.Min.X, y+b.Min.Y).(type) {
		case color.NRGBA:
			return Color(c)
		case color.NRGBA64:
			return Color{uint8(c.R >> 8), uint8(c.G >> 8), uint8(c.B >> 8), uint8(c.A >> 8)}
		default:
			return Color(color.NRGBAModel.Convert(c).(color.NRGBA))
		}
	})
}

// ReadStream reads a bounded stream, like PHP read($resource), e.g. m.ReadStream(file).
func (m *Manager) ReadStream(r io.Reader) (*Image, error) {
	if r == nil {
		return nil, ErrUnsupportedInput
	}
	limit := min(m.options.MaxInputBytes, math.MaxInt64-1)
	if limit < 0 {
		return nil, ErrLimitExceeded
	}
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if int64(len(data)) > limit {
		return nil, ErrLimitExceeded
	}
	if err != nil {
		return nil, err
	}
	return m.Read(data)
}

// ReadPath reads a local file, like PHP read($path), e.g. m.ReadPath("photo.jpg").
func (m *Manager) ReadPath(path string) (*Image, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return m.ReadStream(file)
}

// ReadFileNoFollow reads a regular file, like PHP read($path) with a final-component symlink check.
// For example, m.ReadFileNoFollow("upload.png"). See design/threat-model.md for platform details.
func (m *Manager) ReadFileNoFollow(path string) (*Image, error) {
	file, err := openFileNoFollow(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return m.ReadStream(file)
}

// ReadBase64 decodes PHP-style base64 input, e.g. m.ReadBase64(text).
func (m *Manager) ReadBase64(text string) (*Image, error) {
	limit := m.options.MaxInputBytes
	if limit < 0 || uint64(len(text)) > ((uint64(limit)+2)/3)*4 {
		return nil, ErrLimitExceeded
	}
	if len(text)%4 == 0 {
		decodedLength := len(text) / 4 * 3
		if strings.HasSuffix(text, "==") {
			decodedLength -= 2
		} else if strings.HasSuffix(text, "=") {
			decodedLength--
		}
		if int64(decodedLength) > limit {
			return nil, ErrLimitExceeded
		}
	}
	for n := range len(text) {
		if text[n] == '\r' || text[n] == '\n' {
			return nil, ErrUnsupportedInput
		}
	}
	decoded, err := base64.StdEncoding.Strict().DecodeString(text)
	if err != nil {
		return nil, ErrUnsupportedInput
	}
	return m.Read(decoded)
}

const maxDataURIHeader = 128

// ReadDataURI decodes a PHP-style data URI, e.g. m.ReadDataURI("data:image/png;base64,"+text).
func (m *Manager) ReadDataURI(uri string) (*Image, error) {
	const prefix = "data:image/"
	delimiter := strings.IndexByte(uri[:min(len(uri), maxDataURIHeader)], ',')
	if len(uri) < len(prefix) || !strings.EqualFold(uri[:len(prefix)], prefix) {
		return nil, ErrUnsupportedInput
	}
	if delimiter < 0 && len(uri) > maxDataURIHeader {
		return nil, ErrLimitExceeded
	}
	if delimiter < len(prefix) {
		return nil, ErrUnsupportedInput
	}
	header, payload := uri[:delimiter], uri[delimiter+1:]
	mime, _, _ := strings.Cut(header, ";")
	if strings.EqualFold(mime, "data:image/svg+xml") {
		return nil, ErrSVG
	}
	if len(header) < len(";base64") || !strings.EqualFold(header[len(header)-len(";base64"):], ";base64") || strings.EqualFold(mime, "data:image/") {
		return nil, ErrUnsupportedInput
	}
	return m.ReadBase64(payload)
}

// IsSVG detects common SVG prefixes without parsing XML, e.g. IsSVG([]byte("<svg/>")).
func IsSVG(data []byte) bool {
	prefix := bytes.TrimPrefix(data[:min(len(data), 4096)], []byte("\xef\xbb\xbf"))
	remaining := strings.TrimSpace(string(prefix))
	for {
		var end string
		switch {
		case strings.HasPrefix(remaining, "<?xml"):
			end = "?>"
		case strings.HasPrefix(remaining, "<!--"):
			end = "-->"
		default:
			for _, prefix := range []string{"<svg", "<!DOCTYPE svg"} {
				if s, ok := strings.CutPrefix(remaining, prefix); ok && len(s) > 0 && strings.ContainsRune(" \t\r\n/>", rune(s[0])) {
					return true
				}
			}
			return false
		}
		_, after, ok := strings.Cut(remaining, end)
		if !ok {
			return false
		}
		remaining = strings.TrimSpace(after)
	}
}

func unsupportedSignature(data []byte) bool {
	if bytes.HasPrefix(data, []byte("\x00\x00\x00\x0c\x6a\x50\x20\x20")) || bytes.HasPrefix(data, []byte("\xff\x4f\xff\x51")) {
		return true
	}
	if len(data) < 16 || string(data[4:8]) != "ftyp" {
		return false
	}
	header, end := uint64(8), uint64(binary.BigEndian.Uint32(data))
	switch end {
	case 0:
		end = uint64(len(data))
	case 1:
		header, end = 16, binary.BigEndian.Uint64(data[8:16])
	}
	if end < header+8 || end > uint64(len(data)) || (end-header)%4 != 0 {
		return false
	}
	for pos := header; pos < end; pos += 4 {
		if pos == header+4 {
			continue // Minor version, not a brand.
		}
		switch string(data[pos : pos+4]) {
		case "avif", "avis", "heic", "heix", "hevc", "hevx", "mif1", "msf1":
			return true
		}
	}
	return false
}

// Read decodes binary input, like PHP's Image::read, e.g. Read(data).
func Read(data []byte) (*Image, error) { return DefaultManager().Read(data) }

// ReadStream reads PHP-style resource input, e.g. ReadStream(file).
func ReadStream(r io.Reader) (*Image, error) { return DefaultManager().ReadStream(r) }

// ReadPath reads PHP-style path input, e.g. ReadPath("photo.jpg").
func ReadPath(path string) (*Image, error) { return DefaultManager().ReadPath(path) }

// ReadBase64 reads PHP-style base64 input, e.g. ReadBase64(text).
func ReadBase64(text string) (*Image, error) { return DefaultManager().ReadBase64(text) }

// ReadDataURI reads PHP-style data URI input, e.g. ReadDataURI(uri).
func ReadDataURI(uri string) (*Image, error) { return DefaultManager().ReadDataURI(uri) }

// Create makes a canvas, like PHP's Image::create, e.g. Create(24, 16).
func Create(width, height int) (*Image, error) { return DefaultManager().Create(width, height) }

// Animate creates an animation, like PHP's Image::animate, e.g. Animate(frames, 0).
func Animate(frames []FrameInput, loops int) (*Image, error) {
	return DefaultManager().Animate(frames, loops)
}
