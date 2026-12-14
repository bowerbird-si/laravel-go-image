//go:build !(aix || darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris)

package image

import "os"

func openFileNoFollow(path string) (*os.File, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, &os.PathError{Op: "open regular file", Path: path, Err: ErrUnsupportedInput}
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	opened, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		file.Close()
		return nil, &os.PathError{Op: "open regular file", Path: path, Err: ErrUnsupportedInput}
	}
	return file, nil
}
