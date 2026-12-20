package main

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

type rect struct{ left, top, right, bottom int32 }
type windowClass struct {
	style                              uint32
	callback                           uintptr
	classExtra, windowExtra            int32
	instance, icon, cursor, background uintptr
	menu, name                         *uint16
}
type notifyIcon struct {
	size                uint32
	window              uintptr
	id, flags, callback uint32
	icon                uintptr
	tip                 [128]uint16
	state, mask         uint32
	info                [256]uint16
	version             uint32
	title               [64]uint16
	infoFlags           uint32
	guid                [16]byte
	balloon             uintptr
}
type desktop struct {
	*collection
	queue
	copyGate
	web                   *webUI
	pendingGear           []Item
	nextGear              bool
	window, logo, restart uintptr
	last                  notice
	dpi                   int32
}

func (d *desktop) create() error {
	instance, _, _ := kernel.NewProc("GetModuleHandleW").Call(0)
	d.logo, _, _ = user.NewProc("LoadIconW").Call(instance, 1)
	if d.logo == 0 {
		d.logo, _, _ = user.NewProc("LoadIconW").Call(0, 32512)
	}
	d.restart, _, _ = user.NewProc("RegisterWindowMessageW").Call(uintptr(unsafe.Pointer(wide("TaskbarCreated"))))
	name := wide("POE2Collector.Notification")
	wc := windowClass{callback: syscall.NewCallback(d.proc), instance: instance, icon: d.logo, name: name}
	atom, _, err := user.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		return err
	}
	// WS_EX_NOACTIVATE | LAYERED | TOOLWINDOW | TRANSPARENT | TOPMOST.
	// This short-lived visible surface does not take focus or receive mouse clicks.
	h, _, err := user.NewProc("CreateWindowExW").Call(0x080800A8, atom, uintptr(unsafe.Pointer(wide(appName))), 0x80000000, 0, 0, 1, 1, 0, 0, instance, 0)
	if h == 0 {
		return err
	}
	d.window = h
	user.NewProc("SetLayeredWindowAttributes").Call(h, 0, 246, 2)
	return nil
}

func (d *desktop) icon(action uintptr) bool {
	n := notifyIcon{window: d.window, id: 1, flags: 7, callback: wmTray, icon: d.logo}
	n.size = uint32(unsafe.Sizeof(n))
	tip := fmt.Sprintf("%s · %d 件\n%s 收錄 · Ctrl+Shift+C 現裝", appName, len(d.items), shortcut)
	copy(n.tip[:], syscall.StringToUTF16(tip))
	ok, _, _ := shell.NewProc("Shell_NotifyIconW").Call(action, uintptr(unsafe.Pointer(&n)))
	return ok != 0
}

func (d *desktop) proc(h, msg, w, l uintptr) uintptr {
	switch msg {
	case wmWeb:
		d.webRequest()
	case wmEstimated:
		d.finishBatch()
	case wmClipboard:
		d.copied()
	case wmTray:
		switch l {
		case 0x0202:
			d.openWeb("items")
		case 0x0205:
			d.menu() // button up
		}
	case 0x000f: // WM_PAINT
		d.paint(h)
	case 0x0113: // WM_TIMER never triggers a clipboard read
		if w == releaseTimer {
			if !keyDown('C') {
				d.held = false
				user.NewProc("KillTimer").Call(h, w)
			}
		} else if w == 1 {
			user.NewProc("KillTimer").Call(h, w)
			user.NewProc("ShowWindow").Call(h, 0)
		}
	case 0x0010: // WM_CLOSE
		user.NewProc("PostQuitMessage").Call(0)
	default:
		if msg == d.restart && msg != 0 {
			d.icon(0)
			return 0
		}
		result, _, _ := defWindow.Call(h, msg, w, l)
		return result
	}
	return 0
}

func (d *desktop) refresh(start bool) {
	commitErr, viewErr := d.save()
	switch {
	case commitErr != nil:
		d.show(notice{"無法儲存資料", "請確認資料夾與 items.jsonl 可寫入", true})
	case viewErr != nil:
		d.show(notice{"部分檔案待更新", viewErr.Error(), true})
	case start:
		d.show(notice{fmt.Sprintf("收錄工具就緒 · 共 %d 件", len(d.items)), usageHint, false})
	default:
		d.show(notice{fmt.Sprintf("已同步 · 共 %d 件", len(d.items)), "估價欄位與收錄檔案已更新", false})
	}
}

func (d *desktop) menu() {
	m, _, _ := user.NewProc("CreatePopupMenu").Call()
	if m == 0 {
		return
	}
	defer user.NewProc("DestroyMenu").Call(m)
	entry := func(flags, id uintptr, label string) {
		user.NewProc("AppendMenuW").Call(m, flags, id, uintptr(unsafe.Pointer(wide(label))))
	}
	entry(3, 0, fmt.Sprintf("POE2   ·   %d 件    |    %s", len(d.items), shortcut))
	entry(3, 0, d.last.title+"　"+d.last.detail)
	entry(0x800, 0, "")
	entry(0, 11, "開啟管理頁面")
	entry(0, 12, "角色與流派設定")
	entry(0, 13, fmt.Sprintf("身上裝備　·　待選部位 %d", len(d.pendingGear)))
	entry(0, 14, "換裝分析　·　重新比較清單")
	entry(0x800, 0, "")
	entry(0, 7, "查看估價結果　·　估價.md")
	entry(0, 8, "重新估價失敗與待查裝備")
	entry(0, 1, "開啟收錄資料夾")
	entry(0, 2, "查看裝備原文　·　Markdown")
	entry(0, 3, "開啟估價表　·　CSV")
	entry(0, 4, "同步 CSV 估價並重新整理")
	entry(0x800, 0, "")
	entry(0, 9, "Clean　·　備份並清空全部…")
	entry(0, 10, "開啟備份資料夾")
	entry(0x800, 0, "")
	entry(0, 5, "使用說明與隱私")
	entry(0, 6, "結束收錄工具")
	var p point
	user.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&p)))
	user.NewProc("SetForegroundWindow").Call(d.window)
	id, _, _ := user.NewProc("TrackPopupMenu").Call(m, 0x182, uintptr(p.X), uintptr(p.Y), 0, d.window, 0)
	user.NewProc("PostMessageW").Call(d.window, 0, 0, 0)
	switch id {
	case 11:
		d.openWeb("items")
	case 12:
		d.openWeb("settings")
	case 13:
		d.openWeb("gear")
	case 14:
		n, err := d.recheck()
		if err != nil {
			d.show(notice{"未開始比較", err.Error(), true})
		} else {
			d.show(notice{"換裝分析", fmt.Sprintf("已排入 %d 件", n), false})
		}
		d.openWeb("items")
	case 9:
		d.confirmClean()
	case 10:
		path := filepath.Join(d.dir, backupFolder)
		if _, err := os.Stat(path); os.IsNotExist(err) {
			d.show(notice{"尚無備份", "執行 Clean 後會保留舊批次", false})
		} else {
			openPath(path)
		}
	case 7:
		viewText(filepath.Join(d.dir, reportName))
	case 8:
		d.retryFailed()
	case 1:
		openPath(d.dir)
	case 2:
		viewText(filepath.Join(d.dir, "items.md"))
	case 3:
		openPath(filepath.Join(d.dir, "items.csv"))
	case 4:
		d.refresh(false)
	case 5:
		exe, _ := os.Executable()
		path := filepath.Join(filepath.Dir(exe), "README.md")
		if _, err := os.Stat(path); err == nil {
			viewText(path)
		} else {
			user.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(wide(usageHint+"。\nThis product isn't affiliated with or endorsed by Grinding Gear Games in any way."))), uintptr(unsafe.Pointer(wide(appName))), 0)
		}
	case 6:
		user.NewProc("PostQuitMessage").Call(0)
	}
}

func viewText(path string) {
	var dir [260]uint16
	kernel.NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&dir[0])), 260)
	exe := filepath.Join(syscall.UTF16ToString(dir[:]), "notepad.exe")
	r, _, _ := shell.NewProc("ShellExecuteW").Call(0, 0, uintptr(unsafe.Pointer(wide(exe))), uintptr(unsafe.Pointer(wide(`"`+path+`"`))), 0, 1)
	if r <= 32 {
		openPath(filepath.Dir(path))
	}
}

func (d *desktop) px(n int32) int32 { return (n*d.dpi + 48) / 96 }

func (d *desktop) show(n notice) {
	d.last = n
	d.icon(1)
	status := fmt.Sprintf("%s | %s | %d | %s", appName, shortcut, len(d.items), n.title)
	user.NewProc("SetWindowTextW").Call(d.window, uintptr(unsafe.Pointer(wide(status))))
	front, _, _ := user.NewProc("GetForegroundWindow").Call()
	mon, _, _ := user.NewProc("MonitorFromWindow").Call(front, 1)
	var info struct {
		size         uint32
		bounds, work rect
		flags        uint32
	}
	info.size = uint32(unsafe.Sizeof(info))
	user.NewProc("GetMonitorInfoW").Call(mon, uintptr(unsafe.Pointer(&info)))
	dpi, _, _ := user.NewProc("GetDpiForWindow").Call(front)
	if dpi == 0 {
		dpi, _, _ = user.NewProc("GetDpiForSystem").Call()
	}
	d.dpi = int32(dpi)
	x, y := info.work.right-d.px(404), info.work.bottom-d.px(102)
	user.NewProc("SetWindowPos").Call(d.window, ^uintptr(0), uintptr(x), uintptr(y), uintptr(d.px(386)), uintptr(d.px(84)), 0x50)
	user.NewProc("InvalidateRect").Call(d.window, 0, 0)
	user.NewProc("UpdateWindow").Call(d.window)
	ms := uintptr(1750)
	if n.warn || n.detail == usageHint {
		ms = 3400
	}
	user.NewProc("SetTimer").Call(d.window, 1, ms, 0)
}

func (d *desktop) paint(h uintptr) {
	var ps struct {
		dc                 uintptr
		erase              int32
		dirty              rect
		restore, incUpdate int32
		reserved           [32]byte
	}
	dc, _, _ := user.NewProc("BeginPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
	defer user.NewProc("EndPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
	fill := func(r rect, color uintptr) {
		brush, _, _ := gdi.NewProc("CreateSolidBrush").Call(color)
		user.NewProc("FillRect").Call(dc, uintptr(unsafe.Pointer(&r)), brush)
		gdi.NewProc("DeleteObject").Call(brush)
	}
	accent := uintptr(0xbfe768) // COLORREF is 0xBBGGRR
	if d.last.warn {
		accent = 0x74baff
	}
	fill(rect{0, 0, d.px(386), d.px(84)}, 0x262019)
	fill(rect{0, 0, d.px(4), d.px(84)}, accent)
	gdi.NewProc("SetBkMode").Call(dc, 1)
	draw := func(s string, y, size int32, weight, color uintptr) {
		font, _, _ := gdi.NewProc("CreateFontW").Call(uintptr(-d.px(size)), 0, 0, 0, weight, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(wide("Microsoft JhengHei UI"))))
		old, _, _ := gdi.NewProc("SelectObject").Call(dc, font)
		gdi.NewProc("SetTextColor").Call(dc, color)
		r := rect{d.px(20), d.px(y), d.px(373), d.px(y + 30)}
		user.NewProc("DrawTextW").Call(dc, uintptr(unsafe.Pointer(wide(s))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), 0x8824)
		gdi.NewProc("SelectObject").Call(dc, old)
		gdi.NewProc("DeleteObject").Call(font)
	}
	draw(d.last.title, 11, 18, 700, accent)
	draw(d.last.detail, 42, 14, 400, 0xf8f3ef)
}
