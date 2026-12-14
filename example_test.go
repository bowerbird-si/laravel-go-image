package image_test

import (
	"fmt"

	"github.com/bowerbird-si/laravel-go-image"
)

// The quick start: the README shows this example, and CI runs it.
func Example() {
	fmt.Println(image.Version != "")
	// Output: true
}
