//go:build !windows || !(amd64 || arm64)

package desktop

import "image"

// SetBadge does nothing here: only Windows' taskbar buttons get a badge.
func SetBadge(hwnd uintptr, text string, draw func(px int) *image.RGBA) {}
