//go:build !linux && !darwin && !windows

package translate

import "github.com/tetratelabs/wazero/experimental"

// offHeap is nil where nothing maps memory: wazero's own allocator.
var offHeap experimental.MemoryAllocator
