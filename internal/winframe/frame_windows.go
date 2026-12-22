// Package winframe owns the native frame of the single Wails window.
package winframe

import (
	"errors"
	"golang.org/x/sys/windows"
	"os"
	"sync/atomic"
	"unsafe"
)

const Class = "ApiSwitchMain"
const (
	htClient      = 1
	htCaption     = 2
	htLeft        = 10
	htRight       = 11
	htTop         = 12
	htTopLeft     = 13
	htTopRight    = 14
	htBottom      = 15
	htBottomLeft  = 16
	htBottomRight = 17
)

type Rect struct {
	Left   float64 `json:"left"`
	Top    float64 `json:"top"`
	Right  float64 `json:"right"`
	Bottom float64 `json:"bottom"`
}
type point struct{ X, Y int32 }
type monitorInfo struct {
	Size          uint32
	Monitor, Work windows.Rect
	Flags         uint32
}

func (m monitorInfo) limits() [2]point {
	return [2]point{{m.Work.Right - m.Work.Left, m.Work.Bottom - m.Work.Top}, {m.Work.Left - m.Monitor.Left, m.Work.Top - m.Monitor.Top}}
}
func hit(x, y, w, h int32, dpi uintptr, zoom bool, safe []Rect) uintptr {
	scale := float64(max(96, dpi)) / 96
	px, py := float64(x)/scale, float64(y)/scale
	if !zoom {
		left, right := px < 6, float64(w-x) <= 6*scale
		top, bottom := py < 6, float64(h-y) <= 6*scale
		switch {
		case top && left:
			return htTopLeft
		case top && right:
			return htTopRight
		case bottom && left:
			return htBottomLeft
		case bottom && right:
			return htBottomRight
		case left:
			return htLeft
		case right:
			return htRight
		case top:
			return htTop
		case bottom:
			return htBottom
		}
	}
	if py >= 40 || len(safe) == 0 {
		return htClient
	}
	for _, r := range safe {
		if px >= r.Left && px < r.Right && py >= r.Top && py < r.Bottom {
			return htClient
		}
	}
	return htCaption
}

var (
	user       = windows.NewLazySystemDLL("user32.dll")
	common     = windows.NewLazySystemDLL("comctl32.dll")
	dwm        = windows.NewLazySystemDLL("dwmapi.dll")
	copyMemory = windows.NewLazySystemDLL("ntdll.dll").NewProc("RtlMoveMemory")
	next       = common.NewProc("DefSubclassProc")
	getDPI     = user.NewProc("GetDpiForWindow")
	clientRect = user.NewProc("GetClientRect")
	toClient   = user.NewProc("ScreenToClient")
	zoomed     = user.NewProc("IsZoomed")
	safeAreas  atomic.Pointer[[]Rect]
)

func Report(rects []Rect) { safeAreas.Store(&rects) }

// Wails starts OnStartup on a goroutine. Subclassing from that thread is
// invalid. Marshal installation to our own window thread on one WM_NULL.
func Install(emit func(bool)) error {
	name, _ := windows.UTF16PtrFromString(Class)
	var hwnd, tid uintptr
	for {
		hwnd, _, _ = user.NewProc("FindWindowExW").Call(0, hwnd, uintptr(unsafe.Pointer(name)), 0)
		if hwnd == 0 {
			return errors.New("main window unavailable")
		}
		var pid uint32
		tid, _, _ = user.NewProc("GetWindowThreadProcessId").Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid == uint32(os.Getpid()) {
			break
		}
	}
	var proc uintptr
	const syncFrame = 0x8611
	var last bool
	proc = windows.NewCallback(func(h, msg, w, l, id, data uintptr) uintptr {
		switch msg {
		case 0x84: // WM_NCHITTEST, signed screen coordinates
			p := point{int32(int16(l)), int32(int16(l >> 16))}
			var rect windows.Rect
			toClient.Call(h, uintptr(unsafe.Pointer(&p)))
			clientRect.Call(h, uintptr(unsafe.Pointer(&rect)))
			dpi, _, _ := getDPI.Call(h)
			z, _, _ := zoomed.Call(h)
			var safe []Rect
			if v := safeAreas.Load(); v != nil {
				safe = *v
			}
			return hit(p.X, p.Y, rect.Right, rect.Bottom, dpi, z != 0, safe)
		case 0x24: // WM_GETMINMAXINFO: keep Wails' minimum tracking size
			result, _, _ := next.Call(h, msg, w, l)
			m, _, _ := user.NewProc("MonitorFromWindow").Call(h, 2)
			var info monitorInfo
			info.Size = uint32(unsafe.Sizeof(info))
			if ok, _, _ := user.NewProc("GetMonitorInfoW").Call(m, uintptr(unsafe.Pointer(&info))); ok != 0 && l != 0 {
				limits := info.limits()
				// MINMAXINFO starts with a reserved POINT, then max size and position.
				copyMemory.Call(l+unsafe.Sizeof(point{}), uintptr(unsafe.Pointer(&limits)), unsafe.Sizeof(limits))
			}
			return result
		case 5: // WM_SIZE
			result, _, _ := next.Call(h, msg, w, l)
			if (w == 0 || w == 2) && last != (w == 2) {
				last = w == 2
				user.NewProc("PostMessageW").Call(h, syncFrame, 0, 0)
				emit(last)
			}
			return result
		case syncFrame:
			// Windows 11 re-adds invisible caption padding to a maximized
			// WS_OVERLAPPEDWINDOW. Keep WS_THICKFRAME for native snapping.
			const caption = 0x00c00000
			const styleIndex = ^uintptr(15)
			style, _, _ := user.NewProc("GetWindowLongPtrW").Call(h, styleIndex)
			setStyle := user.NewProc("SetWindowLongPtrW")
			position := user.NewProc("SetWindowPos")
			if z, _, _ := zoomed.Call(h); z != 0 {
				m, _, _ := user.NewProc("MonitorFromWindow").Call(h, 2)
				var info monitorInfo
				info.Size = uint32(unsafe.Sizeof(info))
				if ok, _, _ := user.NewProc("GetMonitorInfoW").Call(m, uintptr(unsafe.Pointer(&info))); ok != 0 {
					setStyle.Call(h, styleIndex, style&^caption)
					size := info.limits()[0]
					position.Call(h, 0, uintptr(info.Work.Left), uintptr(info.Work.Top), uintptr(size.X), uintptr(size.Y), 0x34)
				}
			} else if style&caption == 0 {
				setStyle.Call(h, styleIndex, style|caption)
				position.Call(h, 0, 0, 0, 0, 0, 0x37)
			}
			return 0
		case 0x82:
			common.NewProc("RemoveWindowSubclass").Call(h, proc, id)
		}
		r, _, _ := next.Call(h, msg, w, l)
		return r
	})
	var attempted, installed atomic.Bool
	hookProc := windows.NewCallback(func(code, w, l uintptr) uintptr {
		if int32(code) >= 0 && attempted.CompareAndSwap(false, true) {
			ok, _, _ := common.NewProc("SetWindowSubclass").Call(hwnd, proc, 1, 0)
			installed.Store(ok != 0)
			round := uint32(2)
			margins := [4]int32{1, 1, 1, 1}
			dwm.NewProc("DwmSetWindowAttribute").Call(hwnd, 33, uintptr(unsafe.Pointer(&round)), 4)
			dwm.NewProc("DwmExtendFrameIntoClientArea").Call(hwnd, uintptr(unsafe.Pointer(&margins)))
		}
		r, _, _ := user.NewProc("CallNextHookEx").Call(0, code, w, l)
		return r
	})
	hook, _, err := user.NewProc("SetWindowsHookExW").Call(4, hookProc, 0, tid)
	if hook == 0 {
		return err
	}
	defer user.NewProc("UnhookWindowsHookEx").Call(hook)
	user.NewProc("SendMessageTimeoutW").Call(hwnd, 0, 0, 0, 2, 3000, 0)
	if !installed.Load() {
		return errors.New("native subclass unavailable")
	}
	return nil
}
