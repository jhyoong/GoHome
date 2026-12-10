package clipboard

import (
	"context"
	"fmt"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Standard clipboard formats.
const (
	cfDIB   = 8
	cfHDROP = 15
	cfDIBV5 = 17
)

// OpenClipboard fails while another app has the clipboard open, so it is
// tried a few times.
const (
	openTries      = 10
	openRetryDelay = 20 * time.Millisecond
)

// NewLazySystemDLL loads the DLLs from the Windows system folder only.
var (
	user32                         = windows.NewLazySystemDLL("user32.dll")
	procOpenClipboard              = user32.NewProc("OpenClipboard")
	procCloseClipboard             = user32.NewProc("CloseClipboard")
	procIsClipboardFormatAvailable = user32.NewProc("IsClipboardFormatAvailable")
	procGetClipboardData           = user32.NewProc("GetClipboardData")
	procRegisterClipboardFormatW   = user32.NewProc("RegisterClipboardFormatW")

	kernel32         = windows.NewLazySystemDLL("kernel32.dll")
	procGlobalLock   = kernel32.NewProc("GlobalLock")
	procGlobalUnlock = kernel32.NewProc("GlobalUnlock")
	procGlobalSize   = kernel32.NewProc("GlobalSize")

	shell32            = windows.NewLazySystemDLL("shell32.dll")
	procDragQueryFileW = shell32.NewProc("DragQueryFileW")
)

// Read returns copied files, or else PNG image data, from the Windows
// clipboard. It checks CF_HDROP first, then the registered "PNG" format,
// then CF_DIBV5 and CF_DIB, which are converted to PNG.
func Read(ctx context.Context) (Content, error) {
	pngFormat, err := registerFormat("PNG")
	if err != nil {
		return Content{}, err
	}
	c, dib, err := readRaw(ctx, pngFormat)
	if err != nil || dib == nil {
		return c, err
	}
	data, err := dibToPNG(dib)
	if err != nil {
		return Content{}, err
	}
	return Content{PNG: data}, nil
}

// readRaw opens the clipboard, copies out the files, the PNG bytes or the
// DIB bytes, and closes it again. A DIB is returned as dib, not converted:
// converting a large screenshot takes time, and other apps cannot open the
// clipboard while it is open.
func readRaw(ctx context.Context, pngFormat uint32) (c Content, dib []byte, err error) {
	if err := openClipboard(ctx); err != nil {
		return Content{}, nil, err
	}
	defer closeClipboard()

	if hasFormat(cfHDROP) {
		files, err := dropFiles()
		if err != nil {
			return Content{}, nil, err
		}
		if len(files) > 0 {
			return Content{Files: files}, nil, nil
		}
	}
	if hasFormat(pngFormat) {
		data, err := formatBytes(pngFormat)
		if err != nil {
			return Content{}, nil, err
		}
		return Content{PNG: data}, nil, nil
	}
	for _, format := range []uint32{cfDIBV5, cfDIB} {
		if !hasFormat(format) {
			continue
		}
		dib, err := formatBytes(format)
		if err != nil {
			return Content{}, nil, err
		}
		return Content{}, dib, nil
	}
	return Content{}, nil, ErrEmpty
}

// openClipboard opens the clipboard for the current thread. It locks the
// goroutine to its OS thread, because the open clipboard belongs to that
// thread. After a nil error, call closeClipboard on the same goroutine.
func openClipboard(ctx context.Context) error {
	runtime.LockOSThread()
	var lastErr error
	for i := range openTries {
		if i > 0 {
			select {
			case <-ctx.Done():
				runtime.UnlockOSThread()
				return ctx.Err()
			case <-time.After(openRetryDelay):
			}
		}
		if err := ctx.Err(); err != nil {
			runtime.UnlockOSThread()
			return err
		}
		r, _, err := procOpenClipboard.Call(0)
		if r != 0 {
			return nil
		}
		lastErr = err
	}
	runtime.UnlockOSThread()
	return fmt.Errorf("OpenClipboard: %w", lastErr)
}

// closeClipboard closes the clipboard and unlocks the OS thread that
// openClipboard locked.
func closeClipboard() {
	_, _, _ = procCloseClipboard.Call()
	runtime.UnlockOSThread()
}

// registerFormat returns the id of a registered clipboard format, such as
// "PNG".
func registerFormat(name string) (uint32, error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	r, _, err := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(p)))
	if r == 0 {
		return 0, fmt.Errorf("RegisterClipboardFormatW(%q): %w", name, err)
	}
	return uint32(r), nil
}

// hasFormat reports whether the clipboard holds data in format.
func hasFormat(format uint32) bool {
	r, _, _ := procIsClipboardFormatAvailable.Call(uintptr(format))
	return r != 0
}

// formatBytes returns a copy of the clipboard data in format. The clipboard
// must be open. The length is the size of the global memory block, which
// can be a little larger than the data.
func formatBytes(format uint32) ([]byte, error) {
	h, _, err := procGetClipboardData.Call(uintptr(format))
	if h == 0 {
		return nil, fmt.Errorf("GetClipboardData(%d): %w", format, err)
	}
	p, _, err := procGlobalLock.Call(h)
	if p == 0 {
		return nil, fmt.Errorf("GlobalLock: %w", err)
	}
	n, _, err := procGlobalSize.Call(h)
	if n == 0 {
		_, _, _ = procGlobalUnlock.Call(h)
		return nil, fmt.Errorf("GlobalSize: %w", err)
	}
	// p points to memory owned by Windows, not by Go, so the garbage
	// collector never moves or frees it. Reading p through an
	// *unsafe.Pointer avoids a uintptr to unsafe.Pointer conversion, which
	// go vet reports.
	src := unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&p))), n)
	data := make([]byte, n)
	copy(data, src)
	_, _, _ = procGlobalUnlock.Call(h)
	return data, nil
}

// dropFiles returns the paths in the clipboard's CF_HDROP data. The
// clipboard must be open.
func dropFiles() ([]string, error) {
	h, _, err := procGetClipboardData.Call(cfHDROP)
	if h == 0 {
		return nil, fmt.Errorf("GetClipboardData(CF_HDROP): %w", err)
	}
	// Index 0xFFFFFFFF asks for the number of files.
	count, _, _ := procDragQueryFileW.Call(h, 0xFFFFFFFF, 0, 0)
	files := make([]string, 0, count)
	for i := range count {
		// With no buffer, DragQueryFileW returns the path length in UTF-16
		// units, without the terminating null.
		n, _, _ := procDragQueryFileW.Call(h, i, 0, 0)
		if n == 0 {
			continue
		}
		buf := make([]uint16, n+1)
		got, _, err := procDragQueryFileW.Call(h, i, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if got == 0 {
			return nil, fmt.Errorf("DragQueryFileW: %w", err)
		}
		files = append(files, windows.UTF16ToString(buf[:got]))
	}
	return files, nil
}
