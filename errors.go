package image

import "errors"

var (
	// ErrLimitExceeded reports a configured resource limit, e.g. when reading an oversized PNG.
	ErrLimitExceeded = errors.New("image exceeds configured limits")
	// ErrInvalidGeometry corresponds to PHP's GeometryException, e.g. when resizing to zero.
	ErrInvalidGeometry = errors.New("invalid image geometry")
	// ErrUnsupportedInput corresponds to PHP's DecoderException for an unrecognized source.
	ErrUnsupportedInput = errors.New("unsupported raster image input")
	// ErrUnsupported corresponds to PHP's NotSupportedException, e.g. for AVIF encoding.
	ErrUnsupported = errors.New("unsupported image operation")
	// ErrSVG reports an SVG source, e.g. a data:image/svg+xml URI.
	ErrSVG = errors.New("SVG is not a supported raster input")
	// ErrInvalidColor corresponds to PHP's ColorDecoderException, e.g. when parsing "#xyz".
	ErrInvalidColor = errors.New("expected RGB or RGBA hex, or transparent")
	// ErrCodec corresponds to PHP's DecoderException or EncoderException for codec failures.
	ErrCodec = errors.New("image codec failure")
)
