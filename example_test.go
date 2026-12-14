package image_test

import (
	"fmt"
	"log"

	"github.com/bowerbird-si/laravel-go-image"
)

// The quick start: the README shows this example, and CI runs it.
func Example() {
	img, err := image.Create(24, 16)
	if err != nil {
		log.Fatal(err)
	}
	img.Fill(image.ColorRGB(80, 120, 150))
	png, err := img.ToPNG()
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(img.Width(), img.Height(), png.MediaType())
	// Output: 24 16 image/png
}
