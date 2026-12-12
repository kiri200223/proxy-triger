package main

import (
	_ "embed"
	"syscall"
	"unsafe"
)

//go:embed icon.ico
var trayIconBytes []byte

const (
	regPath                       = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`
	internetOptionSettingsChanged = 39
	internetOptionRefresh         = 37

	hkeyCurrentUser = 0x80000001
	keyQueryValue   = 0x0001
	keySetValue     = 0x0002
	regDword        = 4

	wmUser        = 0x0400
	wmTrayIcon    = wmUser + 1
	wmDestroy     = 0x0002
	wmCommand     = 0x0111
	wmLButtonDown = 0x0201
	wmRButtonDown = 0x0204
	wmLButtonDbl  = 0x0203

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	mfString    = 0x00000000
	mfSeparator = 0x00000800
	mfGrayed    = 0x00000001

	tpmRightAlign = 0x0008
	tpmReturnCmd  = 0x0100
	tpmNonotify   = 0x0080

	lrDefaultColor = 0x0000

	idMenuToggle = 1001
	idMenuExit   = 1002
)

type point struct {
	x int32
	y int32
}

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
}

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type notifyIconDataW struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uTimeoutOrVer    uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         [16]byte
	hBalloonIcon     uintptr
}

type iconInfo struct {
	fIcon    int32
	xHotspot uint32
	yHotspot uint32
	hbmMask  uintptr
	hbmColor uintptr
}

var (
	advapi32 = syscall.NewLazyDLL("advapi32.dll")
	wininet  = syscall.NewLazyDLL("wininet.dll")
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")

	regOpenKeyExW    = advapi32.NewProc("RegOpenKeyExW")
	regQueryValueExW = advapi32.NewProc("RegQueryValueExW")
	regSetValueExW   = advapi32.NewProc("RegSetValueExW")
	regCloseKey      = advapi32.NewProc("RegCloseKey")
	internetSetOptW  = wininet.NewProc("InternetSetOptionW")

	registerClassExW       = user32.NewProc("RegisterClassExW")
	createWindowExW        = user32.NewProc("CreateWindowExW")
	destroyWindow          = user32.NewProc("DestroyWindow")
	defWindowProcW         = user32.NewProc("DefWindowProcW")
	postQuitMessage        = user32.NewProc("PostQuitMessage")
	getMessageW            = user32.NewProc("GetMessageW")
	translateMessage       = user32.NewProc("TranslateMessage")
	dispatchMessageW       = user32.NewProc("DispatchMessageW")
	loadCursorW            = user32.NewProc("LoadCursorW")
	createPopupMenu        = user32.NewProc("CreatePopupMenu")
	appendMenuW            = user32.NewProc("AppendMenuW")
	trackPopupMenu         = user32.NewProc("TrackPopupMenu")
	destroyMenu            = user32.NewProc("DestroyMenu")
	getCursorPos           = user32.NewProc("GetCursorPos")
	setForegroundWnd       = user32.NewProc("SetForegroundWindow")
	createIconIndirect     = user32.NewProc("CreateIconIndirect")
	createIconFromResEx    = user32.NewProc("CreateIconFromResourceEx")
	lookupIconIdFromDirEx  = user32.NewProc("LookupIconIdFromDirectoryEx")
	destroyIcon            = user32.NewProc("DestroyIcon")
	getDC                  = user32.NewProc("GetDC")
	releaseDC              = user32.NewProc("ReleaseDC")
	getModuleHandleW       = kernel32.NewProc("GetModuleHandleW")
	shellNotifyIconW       = shell32.NewProc("Shell_NotifyIconW")

	createCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	deleteDC           = gdi32.NewProc("DeleteDC")
	createBitmap       = gdi32.NewProc("CreateBitmap")
	createSolidBrush   = gdi32.NewProc("CreateSolidBrush")
	selectObject       = gdi32.NewProc("SelectObject")
	deleteObject       = gdi32.NewProc("DeleteObject")
	ellipse            = gdi32.NewProc("Ellipse")

	mainHwnd  uintptr
	hIconOn   uintptr
	hIconOff  uintptr
	trayAdded bool
)

func u16(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func fillTip(dst *[128]uint16, s string) {
	u, _ := syscall.UTF16FromString(s)
	for i := 0; i < len(dst)-1 && i < len(u)-1; i++ {
		dst[i] = u[i]
	}
}

func makeFallbackCircleIcon(colorRGB uint32) uintptr {
	const size = 16
	hdcScreen, _, _ := getDC.Call(0)
	defer releaseDC.Call(0, hdcScreen)

	hdcMem, _, _ := createCompatibleDC.Call(hdcScreen)
	defer deleteDC.Call(hdcMem)

	hbmColor, _, _ := createBitmap.Call(size, size, 1, 32, 0)
	hbmMask, _, _ := createBitmap.Call(size, size, 1, 1, 0)

	oldBmp, _, _ := selectObject.Call(hdcMem, hbmColor)
	hBrush, _, _ := createSolidBrush.Call(uintptr(colorRGB))
	oldBrush, _, _ := selectObject.Call(hdcMem, hBrush)
	ellipse.Call(hdcMem, 1, 1, size-1, size-1)
	selectObject.Call(hdcMem, oldBrush)
	deleteObject.Call(hBrush)
	selectObject.Call(hdcMem, oldBmp)

	info := iconInfo{
		fIcon:    1,
		hbmMask:  hbmMask,
		hbmColor: hbmColor,
	}
	hIcon, _, _ := createIconIndirect.Call(uintptr(unsafe.Pointer(&info)))
	deleteObject.Call(hbmColor)
	deleteObject.Call(hbmMask)
	return hIcon
}

func loadIconFromICOBytes(icoData []byte, desiredSize int32, fallbackRGB uint32) uintptr {
	// Заголовок ICO: ICONDIR (6 байт) + массив ICONDIRENTRY (по 16 байт на кадр)
	if len(icoData) < 22 {
		return makeFallbackCircleIcon(fallbackRGB)
	}
	count := int(*(*uint16)(unsafe.Pointer(&icoData[4])))
	entriesEnd := 6 + count*16
	if count <= 0 || len(icoData) < entriesEnd {
		return makeFallbackCircleIcon(fallbackRGB)
	}

	bestIdx := 0
	bestDiff := 1 << 30
	for i := 0; i < count; i++ {
		off := 6 + i*16
		w := int(icoData[off])
		if w == 0 {
			w = 256
		}
		diff := w - int(desiredSize)
		if diff < 0 {
			diff = -diff
		}
		if diff < bestDiff {
			bestDiff = diff
			bestIdx = i
		}
	}

	entryOff := 6 + bestIdx*16
	imgSize := *(*uint32)(unsafe.Pointer(&icoData[entryOff+8]))
	imgOffset := *(*uint32)(unsafe.Pointer(&icoData[entryOff+12]))
	if imgSize == 0 || uint64(imgOffset)+uint64(imgSize) > uint64(len(icoData)) {
		return makeFallbackCircleIcon(fallbackRGB)
	}

	_ = lookupIconIdFromDirEx
	hIcon, _, _ := createIconFromResEx.Call(
		uintptr(unsafe.Pointer(&icoData[imgOffset])),
		uintptr(imgSize),
		1,          // fIcon = TRUE
		0x00030000, // dwVer
		uintptr(desiredSize),
		uintptr(desiredSize),
		lrDefaultColor,
	)
	if hIcon == 0 {
		return makeFallbackCircleIcon(fallbackRGB)
	}
	return hIcon
}

func readRegistryState() (enabled bool, addr string) {
	var hKey uintptr
	r1, _, _ := regOpenKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(u16(regPath))),
		0,
		keyQueryValue,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if r1 != 0 {
		return false, "не задан"
	}
	defer regCloseKey.Call(hKey)

	var current uint32
	size := uint32(unsafe.Sizeof(current))
	regQueryValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(u16("ProxyEnable"))),
		0,
		0,
		uintptr(unsafe.Pointer(&current)),
		uintptr(unsafe.Pointer(&size)),
	)

	buf := make([]uint16, 256)
	bufBytes := uint32(len(buf) * 2)
	addr = "не задан"
	res, _, _ := regQueryValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(u16("ProxyServer"))),
		0,
		0,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&bufBytes)),
	)
	if res == 0 && bufBytes > 2 {
		parsed := syscall.UTF16ToString(buf[:bufBytes/2])
		if parsed != "" {
			addr = parsed
		}
	}

	return current != 0, addr
}

func setProxyEnabled(enable bool) {
	var hKey uintptr
	r1, _, _ := regOpenKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(u16(regPath))),
		0,
		keySetValue,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if r1 != 0 {
		return
	}
	defer regCloseKey.Call(hKey)

	var val uint32
	if enable {
		val = 1
	}
	regSetValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(u16("ProxyEnable"))),
		0,
		regDword,
		uintptr(unsafe.Pointer(&val)),
		unsafe.Sizeof(val),
	)

	internetSetOptW.Call(0, internetOptionSettingsChanged, 0, 0)
	internetSetOptW.Call(0, internetOptionRefresh, 0, 0)
}

func updateTrayIcon() {
	enabled, addr := readRegistryState()
	icon := hIconOff
	stateText := "ВЫКЛ"
	if enabled {
		icon = hIconOn
		stateText = "ВКЛ"
	}

	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = mainHwnd
	nid.uID = 1
	nid.uFlags = nifMessage | nifIcon | nifTip
	nid.uCallbackMessage = wmTrayIcon
	nid.hIcon = icon
	fillTip(&nid.szTip, "Proxy: "+stateText+" ("+addr+")")

	cmd := uintptr(nimModify)
	if !trayAdded {
		cmd = nimAdd
		trayAdded = true
	}
	shellNotifyIconW.Call(cmd, uintptr(unsafe.Pointer(&nid)))
}

func removeTrayIcon() {
	if !trayAdded {
		return
	}
	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = mainHwnd
	nid.uID = 1
	shellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
	trayAdded = false
}

func toggleNow() {
	enabled, _ := readRegistryState()
	setProxyEnabled(!enabled)
	updateTrayIcon()
}

func showContextMenu(hwnd uintptr) {
	hMenu, _, _ := createPopupMenu.Call()
	defer destroyMenu.Call(hMenu)

	enabled, addr := readRegistryState()
	toggleLabel := "Включить прокси"
	statusLabel := "Статус: ВЫКЛ (" + addr + ")"
	if enabled {
		toggleLabel = "Выключить прокси"
		statusLabel = "Статус: ВКЛ (" + addr + ")"
	}

	appendMenuW.Call(hMenu, mfString|mfGrayed, 0, uintptr(unsafe.Pointer(u16(statusLabel))))
	appendMenuW.Call(hMenu, mfSeparator, 0, 0)
	appendMenuW.Call(hMenu, mfString, idMenuToggle, uintptr(unsafe.Pointer(u16(toggleLabel))))
	appendMenuW.Call(hMenu, mfString, idMenuExit, uintptr(unsafe.Pointer(u16("Выход"))))

	var pt point
	getCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	setForegroundWnd.Call(hwnd)

	cmd, _, _ := trackPopupMenu.Call(
		hMenu,
		tpmRightAlign|tpmReturnCmd|tpmNonotify,
		uintptr(pt.x),
		uintptr(pt.y),
		0,
		hwnd,
		0,
	)

	switch cmd {
	case idMenuToggle:
		toggleNow()
	case idMenuExit:
		destroyWindow.Call(hwnd)
	}
}

func wndProc(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
	switch uMsg {
	case wmTrayIcon:
		switch lParam {
		case wmLButtonDown, wmLButtonDbl:
			toggleNow()
		case wmRButtonDown:
			showContextMenu(hwnd)
		}
		return 0

	case wmCommand:
		switch uint16(wParam & 0xFFFF) {
		case idMenuToggle:
			toggleNow()
		case idMenuExit:
			destroyWindow.Call(hwnd)
		}
		return 0

	case wmDestroy:
		removeTrayIcon()
		postQuitMessage.Call(0)
		return 0
	}

	ret, _, _ := defWindowProcW.Call(hwnd, uintptr(uMsg), wParam, lParam)
	return ret
}

func main() {
	hInst, _, _ := getModuleHandleW.Call(0)
	hCursor, _, _ := loadCursorW.Call(0, 32512)
	className := u16("ProxyTrayHiddenWnd")

	hIconOn = loadIconFromICOBytes(trayIconBytes, 16, 0x0055C522)
	hIconOff = loadIconFromICOBytes(trayIconBytes, 16, 0x008B7464)
	defer destroyIcon.Call(hIconOn)
	defer destroyIcon.Call(hIconOff)

	wc := wndClassExW{
		lpfnWndProc:   syscall.NewCallback(wndProc),
		hInstance:     hInst,
		hCursor:       hCursor,
		lpszClassName: className,
	}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	registerClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	const hwndMessage = ^uintptr(2) // (HWND)-3
	hwnd, _, _ := createWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(u16("ProxyTray"))),
		0,
		0, 0, 0, 0,
		hwndMessage, 0, hInst, 0,
	)
	if hwnd == 0 {
		return
	}
	mainHwnd = hwnd

	updateTrayIcon()

	var m msg
	for {
		ret, _, _ := getMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		translateMessage.Call(uintptr(unsafe.Pointer(&m)))
		dispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}