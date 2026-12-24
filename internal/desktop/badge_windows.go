//go:build windows && (amd64 || arm64)

package desktop

import (
	"image"
	"syscall"
	"unsafe"
)

// The count on the window's taskbar button is an overlay icon
// (ITaskbarList3), which Explorer draws in the button's corner. The
// window's own thread sets it, through the subclass EnableDrop installs:
// COM is up there, and Explorer tells that window when its button is made.

var (
	procCoCreateInstance = ole32.NewProc("CoCreateInstance")
	procDestroyIcon      = user32.NewProc("DestroyIcon")

	clsidTaskbarList = guid{0x56fdf344, 0xfd6d, 0x11d0, [8]byte{0x95, 0x8a, 0x00, 0x60, 0x97, 0xc9, 0xa0, 0x90}}
	iidTaskbarList3  = guid{0xea1afb91, 0x9e28, 0x4b86, [8]byte{0x90, 0xe9, 0x9e, 0x9f, 0x8a, 0x5e, 0xef, 0xaf}}
)

const clsctxInprocServer = 1

// Guarded by dropMu, as the subclass's other state is.
var (
	badgeMsg  uintptr // asks the window's thread to show the badge
	buttonMsg uintptr // Explorer made the window's button, or made it again
	badgeImg  *image.RGBA
	badgeText string
)

// SetBadge shows the picture draw draws in the corner of the window
// hwnd's taskbar button, described by text to screen readers; a nil draw
// takes it away. EnableDrop must have been called for the window. It
// doesn't wait for the window.
func SetBadge(hwnd uintptr, text string, draw func(px int) *image.RGBA) {
	if hwnd == 0 {
		return
	}
	var img *image.RGBA
	if draw != nil {
		px, _, _ := procGetSystemMetrics.Call(smCXSmIcon)
		img = draw(int(px))
	}
	dropMu.Lock()
	if badgeMsg == 0 {
		name, _ := syscall.UTF16PtrFromString("WazzapClientsBadge")
		badgeMsg, _, _ = procRegisterWindowMsgDnD.Call(uintptr(unsafe.Pointer(name)))
		name, _ = syscall.UTF16PtrFromString("TaskbarButtonCreated")
		buttonMsg, _, _ = procRegisterWindowMsgDnD.Call(uintptr(unsafe.Pointer(name)))
	}
	badgeImg, badgeText = img, text
	_, sub := dropOld[hwnd]
	msg := badgeMsg
	dropMu.Unlock()
	if sub && msg != 0 {
		procPostMessageW.Call(hwnd, msg, 0, 0)
	}
}

// showBadge runs on the window's thread.
func showBadge(hwnd uintptr) {
	dropMu.Lock()
	img, text := badgeImg, badgeText
	dropMu.Unlock()
	var list uintptr
	hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidTaskbarList)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidTaskbarList3)), uintptr(unsafe.Pointer(&list)))
	if int32(hr) < 0 || list == 0 {
		return
	}
	vtbl := *(**[19]uintptr)(pointer(list))
	defer syscall.SyscallN(vtbl[2], list)                           // Release
	if hr, _, _ := syscall.SyscallN(vtbl[3], list); int32(hr) < 0 { // HrInit
		return
	}
	icon := createIcon(img) // 0, no badge, for a nil img
	desc, _ := syscall.UTF16PtrFromString(text)
	syscall.SyscallN(vtbl[18], list, hwnd, icon, uintptr(unsafe.Pointer(desc))) // SetOverlayIcon
	if icon != 0 {
		procDestroyIcon.Call(icon) // the taskbar has a copy
	}
}
