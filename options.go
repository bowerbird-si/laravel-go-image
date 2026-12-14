package image

import "math"

// Options corresponds to PHP Intervention\Image\Config with resource limits.
// Start with DefaultOptions() and adjust the fields required by the application.
type Options struct {
	// AutoOrientation is PHP's autoOrientation, enabled by default.
	AutoOrientation bool
	// DecodeAnimation is PHP's decodeAnimation, enabled by default for GIF.
	DecodeAnimation bool
	// BlendingColor is PHP's blendingColor, white by default.
	BlendingColor Color
	// Strip is PHP's strip option, disabled by default.
	Strip bool
	// MaxDimension bounds either axis, default 8192.
	MaxDimension int
	// MaxPixels bounds pixels across frames, default 24 million.
	MaxPixels uint64
	// MaxFrames bounds animation length, default 512.
	MaxFrames int
	// MaxInputBytes bounds compressed input, default 32 MiB.
	MaxInputBytes int64
}

// DefaultOptions returns PHP's default image configuration and core limits,
// e.g. opts := DefaultOptions().
func DefaultOptions() Options {
	return Options{
		AutoOrientation: true, DecodeAnimation: true,
		BlendingColor: Color{255, 255, 255, 255},
		MaxDimension:  8192, MaxPixels: 24_000_000, MaxFrames: 512, MaxInputBytes: 32 * 1024 * 1024,
	}
}

func (o Options) check(w, h, frames int) error {
	if w <= 0 || h <= 0 || frames <= 0 {
		return ErrInvalidGeometry
	}
	if w > o.MaxDimension || h > o.MaxDimension || frames > o.MaxFrames ||
		uint64(w) > math.MaxUint32 || uint64(h) > math.MaxUint32 ||
		uint64(w) > min(o.MaxPixels, uint64(math.MaxInt/4))/uint64(frames)/uint64(h) {
		return ErrLimitExceeded
	}
	return nil
}
