package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	appName     = "POE2 Item Collector"
	shortcut    = "Ctrl+C"
	usageHint   = "Ctrl+C 估價與比較 · Ctrl+Shift+C 更新現裝"
	wmClipboard = 0x31D
	wmEstimated = 0x8002
	wmTray      = 0x8001
)

var (
	user             = syscall.NewLazyDLL("user32.dll")
	kernel           = syscall.NewLazyDLL("kernel32.dll")
	shell            = syscall.NewLazyDLL("shell32.dll")
	gdi              = syscall.NewLazyDLL("gdi32.dll")
	defWindow        = user.NewProc("DefWindowProcW")
	getMessage       = user.NewProc("GetMessageW")
	translateMessage = user.NewProc("TranslateMessage")
	dispatchMessage  = user.NewProc("DispatchMessageW")
)

func wide(s string) *uint16 { return syscall.StringToUTF16Ptr(s) }
func alert(s string) {
	user.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(wide(s))), uintptr(unsafe.Pointer(wide(appName))), 0x10)
}

// Called once after a copy event paired with a manual in-game Ctrl+C.
func clipboardText(game uintptr) (string, error) {
	ok, _, _ := user.NewProc("OpenClipboard").Call(0)
	if ok == 0 {
		return "", errors.New("剪貼簿忙碌，請再按一次快捷鍵")
	}
	defer user.NewProc("CloseClipboard").Call()
	owner, _, _ := user.NewProc("GetClipboardOwner").Call()
	front, _, _ := user.NewProc("GetForegroundWindow").Call()
	if front != game || (owner != 0 && windowPID(owner) != windowPID(game)) {
		return "", errors.New("剪貼簿來源已變更，請重新複製")
	}
	handle, _, _ := user.NewProc("GetClipboardData").Call(13) // CF_UNICODETEXT
	return decodeText(handle)
}

func decodeText(handle uintptr) (string, error) {
	if handle == 0 {
		return "", errFormat
	}
	size, _, _ := kernel.NewProc("GlobalSize").Call(handle)
	if size < 2 || size > 2<<20 {
		return "", errFormat
	}
	src, _, _ := kernel.NewProc("GlobalLock").Call(handle)
	if src == 0 {
		return "", errFormat
	}
	defer kernel.NewProc("GlobalUnlock").Call(handle)
	buf := make([]uint16, size/2)
	kernel.NewProc("RtlMoveMemory").Call(uintptr(unsafe.Pointer(&buf[0])), src, uintptr(len(buf)*2))
	return syscall.UTF16ToString(buf), nil
}

type point struct{ X, Y int32 }
type message struct {
	window  uintptr
	id      uint32
	w, l    uintptr
	time    uint32
	pt      point
	private uint32
}

func dataDir() (string, error) {
	var buf [260]uint16
	hr, _, _ := shell.NewProc("SHGetFolderPathW").Call(0, 0x1c, 0, 0, uintptr(unsafe.Pointer(&buf[0]))) // CSIDL_LOCAL_APPDATA
	if hr != 0 {
		return "", errors.New("找不到使用者的 LocalAppData")
	}
	return filepath.Join(syscall.UTF16ToString(buf[:]), appName), nil
}

func main() {
	runtime.LockOSThread()
	if err := run(); err != nil {
		alert(err.Error())
		os.Exit(1)
	}
}

func run() error {
	dir, err := dataDir()
	if err != nil {
		return err
	}
	lock, _, err := kernel.NewProc("CreateMutexW").Call(0, 0, uintptr(unsafe.Pointer(wide(`Local\POE2ItemCollector-6DA4779F`))))
	if lock == 0 {
		return err
	}
	defer syscall.CloseHandle(syscall.Handle(lock))
	if err == syscall.ERROR_ALREADY_EXISTS {
		h, _, _ := user.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(wide("POE2Collector.Notification"))), 0)
		if h != 0 {
			user.NewProc("PostMessageW").Call(h, wmTray, 0, 0x0202)
		} else {
			openPath(dir)
		}
		return nil
	}
	c, err := load(dir)
	if err != nil {
		return err
	}
	ui := &desktop{collection: c}
	// One-shot maintenance only when the caller supplies the exact batch hash.
	if len(os.Args) == 3 && os.Args[1] == "--clean-if-unchanged" {
		if len(os.Args[2]) != 64 {
			return errors.New("需要指定完整的主檔 SHA-256")
		}
		_, err := ui.clean(os.Args[2])
		return err
	}
	if err := ui.create(); err != nil {
		return err
	}
	defer user.NewProc("DestroyWindow").Call(ui.window)
	if !ui.icon(0) {
		return errors.New("無法新增系統匣圖示，請確認檔案總管正在執行。")
	}
	defer ui.icon(2)
	if err := ui.listen(); err != nil {
		return err
	}
	defer user.NewProc("RemoveClipboardFormatListener").Call(ui.window)
	if err := ui.startWeb(); err != nil {
		return err
	}
	defer ui.web.server.Close()
	defer func() {
		if ui.cancel != nil {
			ui.cancel()
			<-ui.done
		}
	}()
	ui.refresh(true)
	ui.startPending()
	if len(os.Args) == 2 && os.Args[1] == "--open" {
		ui.openWeb("items")
	}
	var msg message
	for {
		result, _, err := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(result) == -1 {
			return err
		}
		if result == 0 {
			return nil
		}
		translateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		dispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func openPath(path string) {
	result, _, _ := shell.NewProc("ShellExecuteW").Call(0, 0, uintptr(unsafe.Pointer(wide(path))), 0, 0, 1)
	if result <= 32 {
		alert("無法開啟 " + path + "，請從資料夾選擇開啟程式。")
	}
}
