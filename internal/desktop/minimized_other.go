//go:build !windows

package desktop

// Minimized reports whether a window is minimized (Windows only: elsewhere
// Gio says so itself).
func Minimized(hwnd uintptr) bool { return false }
