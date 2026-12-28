//go:build !windows

package hls

import "os"

func openMedia(path string) (*os.File, error) { return os.Open(path) }
