//go:build windows

package main

import (
	"testing"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/w32"
)

// The generated DIB only matters if Windows accepts it as an icon: a header the
// API rejects would leave the taskbar with no badge at all, and nothing else in
// the window would say so.
func TestResultOverlayBitsCreateAnIcon(t *testing.T) {
	for _, overlay := range []taskbarOutcome{overlaySuccess, overlayFailure} {
		bits := resultOverlayBits(overlay)
		handle, err := w32.CreateIconFromResourceEx(
			uintptr(unsafe.Pointer(&bits[0])),
			uint32(len(bits)),
			true,
			0x00030000,
			overlaySize,
			overlaySize,
			0,
		)
		if err != nil || handle == 0 {
			t.Fatalf("overlay %d: CreateIconFromResourceEx = %#x, %v", overlay, handle, err)
		}
		w32.DestroyIcon(w32.HICON(handle))
	}
}
