package laravelimage

import (
	"fmt"
	"strconv"

	"github.com/bowerbird-si/laravel-go-image"
	"go.laravel.com/config"
)

// Config corresponds to PHP's config/intervention-image.php.
// For example, start with DefaultConfig() and set cfg.Options.Strip = true.
type Config struct {
	// Options corresponds to PHP's intervention-image.options, e.g.
	// cfg.Options.AutoOrientation = false.
	Options image.Options
}

// DefaultConfig returns the defaults from PHP's config/intervention-image.php
// with Go's resource limits, e.g. cfg := DefaultConfig().
func DefaultConfig() Config {
	return Config{Options: image.DefaultOptions()}
}

// Driver identifies the fixed codec engine corresponding to PHP's
// intervention-image.driver, e.g. DefaultConfig().Driver() returns "go".
func (c Config) Driver() string {
	return "go"
}

// Validate checks the resource limits accompanying PHP's image configuration,
// e.g. err := cfg.Validate() before constructing a manager.
func (c Config) Validate() error {
	switch {
	case c.Options.MaxDimension <= 0:
		return fmt.Errorf("IMAGE_MAX_DIMENSION (MaxDimension) must be positive: %w", image.ErrLimitExceeded)
	case c.Options.MaxPixels == 0:
		return fmt.Errorf("IMAGE_MAX_PIXELS (MaxPixels) must be positive: %w", image.ErrLimitExceeded)
	case c.Options.MaxFrames <= 0:
		return fmt.Errorf("IMAGE_MAX_FRAMES (MaxFrames) must be positive: %w", image.ErrLimitExceeded)
	case c.Options.MaxInputBytes <= 0:
		return fmt.Errorf("IMAGE_MAX_INPUT_BYTES (MaxInputBytes) must be positive: %w", image.ErrLimitExceeded)
	}
	return nil
}

// Manager builds a manager with the given options, like PHP's ImageManager
// constructor, e.g. manager := DefaultConfig().Manager().
func (c Config) Manager() *image.Manager {
	return image.NewManager(c.Options)
}

func (c *Config) readFrom(env *config.Env) error {
	o := &c.Options
	o.AutoOrientation = env.Bool("IMAGE_AUTO_ORIENTATION", o.AutoOrientation)
	o.DecodeAnimation = env.Bool("IMAGE_DECODE_ANIMATION", o.DecodeAnimation)
	o.BlendingColor = env.Value("IMAGE_BLENDING_COLOR", o.BlendingColor, image.ParseColor)
	o.Strip = env.Bool("IMAGE_STRIP", o.Strip)
	o.MaxDimension = env.Int("IMAGE_MAX_DIMENSION", o.MaxDimension)
	o.MaxPixels = env.Value("IMAGE_MAX_PIXELS", o.MaxPixels, func(raw string) (uint64, error) {
		return strconv.ParseUint(raw, 10, 64)
	})
	o.MaxFrames = env.Int("IMAGE_MAX_FRAMES", o.MaxFrames)
	o.MaxInputBytes = env.Value("IMAGE_MAX_INPUT_BYTES", o.MaxInputBytes, func(raw string) (int64, error) {
		return strconv.ParseInt(raw, 10, 64)
	})
	if err := env.Err(); err != nil {
		return err
	}
	return c.Validate()
}
