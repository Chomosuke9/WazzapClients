package desktop

var procIsIconic = user32.NewProc("IsIconic")

// Minimized reports whether a window is minimized.
func Minimized(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	r, _, _ := procIsIconic.Call(hwnd)
	return r != 0
}
