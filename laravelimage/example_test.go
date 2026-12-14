package laravelimage_test

import (
	"fmt"

	"github.com/bowerbird-si/laravel-go-image"
	"github.com/bowerbird-si/laravel-go-image/laravelimage"
	laravel "go.laravel.com"
)

func ExampleIntoResponse() {
	img, err := image.Create(32, 24)
	if err != nil {
		panic(err)
	}
	encoded, err := img.ToPNG()
	if err != nil {
		panic(err)
	}
	res := laravelimage.IntoResponse(encoded)
	fmt.Println(res.Status, res.Header.Get("Content-Type"))
	// Output: 200 image/png
}

func ExampleResponse() {
	img, err := image.Create(32, 24)
	if err != nil {
		panic(err)
	}
	res, err := laravelimage.Response(img, "", image.DefaultQuality)
	if err != nil {
		panic(err)
	}
	fmt.Println(res.Status, res.Header.Get("Content-Type"))
	// Output: 200 image/jpeg
}

func ExampleNew() {
	_ = laravel.Options{
		Packages: []laravel.Package{
			laravelimage.New(func(cfg *laravelimage.Config) {
				cfg.Options.Strip = true
			}),
		},
	}
}
