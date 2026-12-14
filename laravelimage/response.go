package laravelimage

import (
	"net/http"

	"github.com/bowerbird-si/laravel-go-image"
	"go.laravel.com/web"
)

// IntoResponse turns an encoded image into a 200 response, like PHP's
// ImageResponseFactory::response. For example, return IntoResponse(encoded).
// A nil image produces a 500 response.
func IntoResponse(encoded *image.EncodedImage) *web.Response {
	if encoded == nil {
		return web.Text(http.StatusText(http.StatusInternalServerError)).WithStatus(http.StatusInternalServerError)
	}
	return &web.Response{
		Status: http.StatusOK,
		Header: http.Header{
			"Content-Type":           {encoded.MediaType()},
			"X-Content-Type-Options": {"nosniff"},
		},
		Body: encoded.Bytes(),
	}
}

// Response encodes img for HTTP, like PHP's Response::image. An empty format
// uses the source format or JPEG for a new canvas, e.g. Response(img, "", 85).
func Response(img *image.Image, format image.Format, quality int) (*web.Response, error) {
	if img == nil {
		return nil, image.ErrInvalidGeometry
	}

	var encoded *image.EncodedImage
	var err error
	if format == "" {
		encoded, err = img.EncodeAuto(quality)
	} else {
		encoded, err = img.Encode(format, quality)
	}
	if err != nil {
		return nil, err
	}
	return IntoResponse(encoded), nil
}

// ResponseFactory holds the inputs for PHP's ImageResponseFactory.
// For example, factory := NewResponseFactory(img, image.FormatPNG, 0).
type ResponseFactory struct {
	img     *image.Image
	format  image.Format
	quality int
}

// NewResponseFactory corresponds to PHP's ImageResponseFactory::__construct,
// e.g. factory := NewResponseFactory(img, image.FormatWebP, 85).
func NewResponseFactory(img *image.Image, format image.Format, quality int) *ResponseFactory {
	return &ResponseFactory{img: img, format: format, quality: quality}
}

// Make encodes the image like PHP's ImageResponseFactory::make,
// e.g. res, err := factory.Make().
func (f *ResponseFactory) Make() (*web.Response, error) {
	if f == nil {
		return nil, image.ErrInvalidGeometry
	}
	return Response(f.img, f.format, f.quality)
}

// Response encodes the image like PHP's ImageResponseFactory::response,
// e.g. res, err := factory.Response().
func (f *ResponseFactory) Response() (*web.Response, error) {
	return f.Make()
}
