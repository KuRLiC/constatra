//go:build windows

package tray

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

const (
	wmDestroy       = 0x0002
	wmClose         = 0x0010
	wmNull          = 0x0000
	wmContextMenu   = 0x007b
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmUser          = 0x0400
	wmApp           = 0x8000

	ninSelect    = wmUser
	ninKeySelect = wmUser + 1

	trayCallbackMessage = wmApp + 1
	trayUpdateMessage   = wmApp + 2

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004
	nifShowTip = 0x00000080

	nimAdd        = 0x00000000
	nimModify     = 0x00000001
	nimDelete     = 0x00000002
	nimSetFocus   = 0x00000003
	nimSetVersion = 0x00000004

	notifyIconVersion4 = 4

	mfString    = 0x00000000
	mfSeparator = 0x00000800

	tpmRightButton = 0x0002
	tpmReturnCmd   = 0x0100

	menuOpen = 1001
	menuStop = 1002
	trayID   = 100
)

var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")

	procGetModuleHandleW       = kernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW       = user32.NewProc("RegisterClassExW")
	procUnregisterClassW       = user32.NewProc("UnregisterClassW")
	procCreateWindowExW        = user32.NewProc("CreateWindowExW")
	procDestroyWindow          = user32.NewProc("DestroyWindow")
	procDefWindowProcW         = user32.NewProc("DefWindowProcW")
	procGetMessageW            = user32.NewProc("GetMessageW")
	procTranslateMessage       = user32.NewProc("TranslateMessage")
	procDispatchMessageW       = user32.NewProc("DispatchMessageW")
	procPostMessageW           = user32.NewProc("PostMessageW")
	procPostQuitMessage        = user32.NewProc("PostQuitMessage")
	procRegisterWindowMessageW = user32.NewProc("RegisterWindowMessageW")
	procCreatePopupMenu        = user32.NewProc("CreatePopupMenu")
	procAppendMenuW            = user32.NewProc("AppendMenuW")
	procTrackPopupMenu         = user32.NewProc("TrackPopupMenu")
	procDestroyMenu            = user32.NewProc("DestroyMenu")
	procGetCursorPos           = user32.NewProc("GetCursorPos")
	procSetForegroundWindow    = user32.NewProc("SetForegroundWindow")
	procCreateIcon             = user32.NewProc("CreateIcon")
	procDestroyIcon            = user32.NewProc("DestroyIcon")
	procShellNotifyIconW       = shell32.NewProc("Shell_NotifyIconW")

	windowProcedure = syscall.NewCallback(trayWindowProcedure)
	windowRegistry  sync.Map
)

type point struct {
	x int32
	y int32
}

type message struct {
	hWnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	point   point
	private uint32
}

type windowClassEx struct {
	cbSize     uint32
	style      uint32
	wndProc    uintptr
	clsExtra   int32
	wndExtra   int32
	instance   uintptr
	icon       uintptr
	cursor     uintptr
	background uintptr
	menuName   *uint16
	className  *uint16
	iconSmall  uintptr
}

type notifyIconData struct {
	cbSize          uint32
	hWnd            uintptr
	uID             uint32
	uFlags          uint32
	callbackMessage uint32
	hIcon           uintptr
	tip             [128]uint16
	state           uint32
	stateMask       uint32
	info            [256]uint16
	version         uint32
	infoTitle       [64]uint16
	infoFlags       uint32
	guid            [16]byte
	balloonIcon     uintptr
}

type windowsController struct {
	config Config

	hWnd           uintptr
	instance       uintptr
	className      *uint16
	taskbarCreated uint32
	notifyData     notifyIconData
	icon           uintptr
	displayedLevel string

	statusMu sync.Mutex
	status   Status

	ready     chan error
	done      chan struct{}
	closeOnce sync.Once
}

// Start adds a native Windows notification-area icon and starts its message loop.
func Start(config Config) (Controller, error) {
	controller := &windowsController{
		config: config,
		status: Status{Level: "checking", Label: "CHECKING"},
		ready:  make(chan error, 1),
		done:   make(chan struct{}),
	}
	go controller.run()
	if err := <-controller.ready; err != nil {
		<-controller.done
		return Disabled(), err
	}
	return controller, nil
}

func (controller *windowsController) Update(status Status) {
	select {
	case <-controller.done:
		return
	default:
	}
	controller.statusMu.Lock()
	controller.status = normalizeStatus(status)
	controller.statusMu.Unlock()
	if controller.hWnd != 0 {
		procPostMessageW.Call(controller.hWnd, trayUpdateMessage, 0, 0)
	}
}

func (controller *windowsController) Close() {
	controller.closeOnce.Do(func() {
		if controller.hWnd != 0 {
			procPostMessageW.Call(controller.hWnd, wmClose, 0, 0)
		}
	})
	<-controller.done
}

func (controller *windowsController) run() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(controller.done)
	defer func() {
		windowRegistry.Delete(controller.hWnd)
		if controller.className != nil && controller.instance != 0 {
			procUnregisterClassW.Call(uintptr(unsafe.Pointer(controller.className)), controller.instance)
		}
	}()

	if err := controller.initialize(); err != nil {
		controller.ready <- err
		return
	}
	defer controller.removeIcon()
	controller.ready <- nil

	var msg message
	for {
		result, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(result) == -1 || result == 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}

}

func (controller *windowsController) initialize() error {
	instance, _, _ := procGetModuleHandleW.Call(0)
	if instance == 0 {
		return errors.New("GetModuleHandleW failed")
	}
	controller.instance = instance

	className, err := syscall.UTF16PtrFromString(fmt.Sprintf("ConstatraTrayWindow-%d", os.Getpid()))
	if err != nil {
		return fmt.Errorf("create tray window class name: %w", err)
	}
	controller.className = className
	class := windowClassEx{
		cbSize:    uint32(unsafe.Sizeof(windowClassEx{})),
		wndProc:   windowProcedure,
		instance:  instance,
		className: className,
	}
	registered, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&class)))
	if registered == 0 {
		return errors.New("RegisterClassExW failed")
	}

	windowName, _ := syscall.UTF16PtrFromString("Constatra")
	hWnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(windowName)),
		0,
		0, 0, 0, 0,
		0, 0, instance, 0,
	)
	if hWnd == 0 {
		procUnregisterClassW.Call(uintptr(unsafe.Pointer(className)), instance)
		return errors.New("CreateWindowExW failed")
	}
	controller.hWnd = hWnd
	windowRegistry.Store(hWnd, controller)

	taskbarMessage, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	registeredMessage, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(taskbarMessage)))
	controller.taskbarCreated = uint32(registeredMessage)

	controller.statusMu.Lock()
	status := controller.status
	controller.statusMu.Unlock()
	icon, err := createStatusIcon(status.Level)
	if err != nil {
		windowRegistry.Delete(hWnd)
		procDestroyWindow.Call(hWnd)
		return err
	}
	controller.icon = icon
	controller.displayedLevel = status.Level
	controller.notifyData = notifyIconData{
		cbSize:          uint32(unsafe.Sizeof(notifyIconData{})),
		hWnd:            hWnd,
		uID:             trayID,
		uFlags:          nifMessage | nifIcon | nifTip | nifShowTip,
		callbackMessage: trayCallbackMessage,
		hIcon:           icon,
	}
	copyUTF16(controller.notifyData.tip[:], statusTooltip(status))
	if err := controller.addIcon(); err != nil {
		windowRegistry.Delete(hWnd)
		procDestroyIcon.Call(icon)
		controller.icon = 0
		procDestroyWindow.Call(hWnd)
		return err
	}
	return nil
}

func (controller *windowsController) addIcon() error {
	controller.notifyData.uFlags = nifMessage | nifIcon | nifTip | nifShowTip
	added, _, _ := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&controller.notifyData)))
	if added == 0 {
		return errors.New("Shell_NotifyIconW NIM_ADD failed")
	}
	controller.notifyData.version = notifyIconVersion4
	versioned, _, _ := procShellNotifyIconW.Call(nimSetVersion, uintptr(unsafe.Pointer(&controller.notifyData)))
	if versioned == 0 {
		procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&controller.notifyData)))
		return errors.New("Shell_NotifyIconW NIM_SETVERSION failed")
	}
	return nil
}

func (controller *windowsController) applyStatus() {
	controller.statusMu.Lock()
	status := controller.status
	controller.statusMu.Unlock()
	icon := controller.icon
	previous := uintptr(0)
	controller.notifyData.uFlags = nifTip | nifShowTip
	if status.Level != controller.displayedLevel {
		createdIcon, err := createStatusIcon(status.Level)
		if err != nil {
			return
		}
		previous = controller.icon
		icon = createdIcon
		controller.notifyData.hIcon = createdIcon
		controller.notifyData.uFlags |= nifIcon
	}
	copyUTF16(controller.notifyData.tip[:], statusTooltip(status))
	modified, _, _ := procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&controller.notifyData)))
	if modified == 0 {
		if previous != 0 {
			procDestroyIcon.Call(icon)
			controller.notifyData.hIcon = previous
		}
		return
	}
	controller.icon = icon
	controller.displayedLevel = status.Level
	if previous != 0 {
		procDestroyIcon.Call(previous)
	}
}

func (controller *windowsController) removeIcon() {
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&controller.notifyData)))
	if controller.icon != 0 {
		procDestroyIcon.Call(controller.icon)
		controller.icon = 0
	}
}

func (controller *windowsController) openDashboard() {
	if controller.config.OpenDashboard != nil {
		go controller.config.OpenDashboard()
	}
}

func (controller *windowsController) showContextMenu() {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)

	openLabel, _ := syscall.UTF16PtrFromString("Open Dashboard")
	stopLabel, _ := syscall.UTF16PtrFromString("Stop Constàtra")
	procAppendMenuW.Call(menu, mfString, menuOpen, uintptr(unsafe.Pointer(openLabel)))
	procAppendMenuW.Call(menu, mfSeparator, 0, 0)
	procAppendMenuW.Call(menu, mfString, menuStop, uintptr(unsafe.Pointer(stopLabel)))

	var cursor point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&cursor)))
	procSetForegroundWindow.Call(controller.hWnd)
	command, _, _ := procTrackPopupMenu.Call(
		menu,
		tpmRightButton|tpmReturnCmd,
		uintptr(cursor.x), uintptr(cursor.y),
		0,
		controller.hWnd,
		0,
	)
	procPostMessageW.Call(controller.hWnd, wmNull, 0, 0)
	procShellNotifyIconW.Call(nimSetFocus, uintptr(unsafe.Pointer(&controller.notifyData)))

	switch command {
	case menuOpen:
		controller.openDashboard()
	case menuStop:
		if controller.config.RequestStop != nil {
			go controller.config.RequestStop()
		}
	}
	runtime.KeepAlive(openLabel)
	runtime.KeepAlive(stopLabel)
}

func createStatusIcon(level string) (uintptr, error) {
	bitmap := renderStatusIcon(level)
	icon, _, _ := procCreateIcon.Call(
		0,
		iconSize,
		iconSize,
		1,
		32,
		uintptr(unsafe.Pointer(&bitmap.andMask[0])),
		uintptr(unsafe.Pointer(&bitmap.xorBits[0])),
	)
	runtime.KeepAlive(bitmap)
	if icon == 0 {
		return 0, errors.New("CreateIcon failed")
	}
	return icon, nil
}

func copyUTF16(destination []uint16, value string) {
	clear(destination)
	encoded, err := syscall.UTF16FromString(value)
	if err != nil {
		return
	}
	if len(encoded) > len(destination) {
		encoded = encoded[:len(destination)]
		encoded[len(encoded)-1] = 0
	}
	copy(destination, encoded)
}

func trayWindowProcedure(hWnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	value, found := windowRegistry.Load(hWnd)
	if !found {
		result, _, _ := procDefWindowProcW.Call(hWnd, uintptr(message), wParam, lParam)
		return result
	}
	controller := value.(*windowsController)

	switch message {
	case trayUpdateMessage:
		controller.applyStatus()
		return 0
	case trayCallbackMessage:
		notification := uint32(lParam & 0xffff)
		switch notification {
		case ninSelect, ninKeySelect, wmLButtonUp, wmLButtonDblClk:
			controller.openDashboard()
		case wmContextMenu:
			controller.showContextMenu()
		}
		return 0
	case wmClose:
		procDestroyWindow.Call(hWnd)
		return 0
	case wmDestroy:
		controller.removeIcon()
		procPostQuitMessage.Call(0)
		return 0
	default:
		if controller.taskbarCreated != 0 && message == controller.taskbarCreated {
			_ = controller.addIcon()
			return 0
		}
	}

	result, _, _ := procDefWindowProcW.Call(hWnd, uintptr(message), wParam, lParam)
	return result
}
