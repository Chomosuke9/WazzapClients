package translate

import (
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/tetratelabs/wazero/experimental"
)

// mapped is a WASM memory outside the Go heap: its maximum reserved at
// once, so it never moves, and committed as it grows. A committed page
// takes memory only once it's written to.
type mapped struct {
	base      uintptr
	max, done uint64 // bytes reserved and committed
}

func (m *mapped) Reallocate(size uint64) []byte {
	if size > m.max {
		return nil
	}
	if size > m.done {
		if _, err := windows.VirtualAlloc(m.base, uintptr(size), windows.MEM_COMMIT, windows.PAGE_READWRITE); err != nil {
			return nil
		}
		m.done = size
	}
	// The memory is the system's, never Go's: reading the address as a
	// pointer is safe.
	p := *(*unsafe.Pointer)(unsafe.Pointer(&m.base))
	return unsafe.Slice((*byte)(p), size)
}

func (m *mapped) Free() {
	if m.base != 0 {
		windows.VirtualFree(m.base, 0, windows.MEM_RELEASE)
		m.base = 0
	}
}

// offHeap is the allocator of the translator's memory.
var offHeap experimental.MemoryAllocator = experimental.MemoryAllocatorFunc(func(_, max uint64) experimental.LinearMemory {
	base, err := windows.VirtualAlloc(0, uintptr(max), windows.MEM_RESERVE, windows.PAGE_NOACCESS)
	if err != nil {
		return nil
	}
	return &mapped{base: base, max: max}
})
