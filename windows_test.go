//go:build windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestLivePricing(t *testing.T) {
	if os.Getenv("COLLECTOR_PRICING_TEST") != "1" {
		t.Skip("opt-in Codex test")
	}
	dir := t.TempDir()
	d := &desktop{collection: mustLoad(t, dir)}
	for _, s := range []string{boots, boots, "Item Class: Belts\nRarity: Unique\nHeadhunter\nHeavy Belt\n--------\nItem Level: 82\n--------\n+25 to Strength\n+50 to maximum Life\nWhen you Kill a Rare Monster, you gain its Modifiers for 20 seconds"} {
		d.capture(sample(s))
	}
	d.startPending()
	if len(d.active) != 2 {
		t.Fatal(d.active)
	}
	d.applyBatch(<-d.done)
	t.Log(string(readFile(t, filepath.Join(dir, reportName))))
	for _, it := range mustLoad(t, dir).items {
		if it.AI == nil || it.AI.Failure != "" || it.AI.Decision == "" {
			t.Fatal(it.AI)
		}
	}
}

func TestFileLocks(t *testing.T) {
	dir := t.TempDir()
	c := mustLoad(t, dir)
	if a, b := c.save(); a != nil || b != nil {
		t.Fatal(a, b)
	}
	for _, file := range []string{"items.jsonl", "items.csv", "items.md", reportName} {
		f, err := os.Open(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		old := len(c.items)
		n := c.capture(sample(strings.Replace(en, "Silver Volley", file, 1)))
		f.Close()
		if !n.warn {
			t.Fatal(n)
		}
		if file == "items.jsonl" {
			if len(c.items) != old || len(c.index) != old {
				t.Fatal("commit not rolled back")
			}
		} else if len(mustLoad(t, dir).items) != old+1 {
			t.Fatal("lost item")
		}
		if a, b := c.save(); a != nil || b != nil {
			t.Fatal(a, b)
		}
	}
}

func TestCopyGate(t *testing.T) {
	var g copyGate
	if g.accept(false, true, false, true) || g.accept(true, false, false, true) || g.accept(true, true, true, false) || g.accept(true, true, false, false) {
		t.Fatal("unrelated update")
	}
	if !g.accept(true, true, false, true) || g.accept(true, true, false, true) {
		t.Fatal("repeat")
	}
	g.held = false
	if !g.accept(true, true, true, true) {
		t.Fatal("next press")
	}
	if err := kernel.NewProc("RtlMoveMemory").Find(); err != nil {
		t.Fatal(err)
	}
	if unsafe.Sizeof(uintptr(0)) == 8 && (unsafe.Sizeof(notifyIcon{}) != 976 || unsafe.Sizeof(message{}) != 48 || unsafe.Sizeof(windowClass{}) != 72) {
		t.Fatal("Win64 ABI")
	}
}

func TestUnicodeMemory(t *testing.T) {
	raw := strings.ReplaceAll(zh, "\n", "\r\n") + "💎"
	u := syscall.StringToUTF16(raw)
	size := uintptr(len(u) * 2)
	h, _, err := kernel.NewProc("GlobalAlloc").Call(2, size)
	if h == 0 {
		t.Fatal(err)
	}
	defer kernel.NewProc("GlobalFree").Call(h)
	p, _, err := kernel.NewProc("GlobalLock").Call(h)
	if p == 0 {
		t.Fatal(err)
	}
	kernel.NewProc("RtlMoveMemory").Call(p, uintptr(unsafe.Pointer(&u[0])), size)
	kernel.NewProc("GlobalUnlock").Call(h)
	if s, err := decodeText(h); err != nil || s != raw {
		t.Fatal(s, err)
	}
}

// Opt-in desktop smoke test. No user clipboard access or synthetic input.
func TestDesktop(t *testing.T) {
	if os.Getenv("COLLECTOR_DESKTOP_TEST") != "1" {
		t.Skip("requires interactive Windows desktop")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := &desktop{collection: mustLoad(t, t.TempDir())}
	if err := d.create(); err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(d.window)
	if err := d.listen(); err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("RemoveClipboardFormatListener").Call(d.window)
	if poeWindow(d.window) {
		t.Fatal("wrong window")
	}
	game, _, _ := user.NewProc("FindWindowW").Call(0, uintptr(unsafe.Pointer(wide("Path of Exile 2"))))
	if game != 0 {
		if !poeWindow(game) {
			t.Fatal("game detection failed")
		}
		t.Log("POE2 window matched")
	}
	if !d.icon(0) {
		t.Fatal("tray icon")
	}
	defer d.icon(2)
	d.show(d.capture(sample(zh)))
	if visible, _, _ := user.NewProc("IsWindowVisible").Call(d.window); visible == 0 || d.last.warn {
		t.Fatal("notification", d.last)
	}
	if active, _, _ := user.NewProc("GetForegroundWindow").Call(); active == d.window {
		t.Fatal("took focus")
	}
	d.proc(d.window, 0x113, 1, 0)
	if visible, _, _ := user.NewProc("IsWindowVisible").Call(d.window); visible != 0 {
		t.Fatal("still visible")
	}
}

func TestBatchPersistence(t *testing.T) {
	dir := t.TempDir()
	d := &desktop{collection: mustLoad(t, dir)}
	d.capture(sample(zh))
	d.capture(sample(boots))
	d.active = []int{0, 1}
	d.capture(sample(en))
	d.startPending()
	if len(d.active) != 2 {
		t.Fatal("overlapping jobs")
	}
	body := []byte(`{"items":[{"number":2,"decision":"不建議賣","reason":"缺抗性","price":"3 ex"},{"number":1,"decision":"值得賣","price":"12 Exalted Orb","reason":"高物理","league":"Test","source":"https://example.com","confidence":"中"}]}`)
	results, err := parseResults(body, 2, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	d.applyBatch(batchResult{results: results})
	c := mustLoad(t, dir)
	if c.items[0].Valuation.Price != "12 Exalted Orb" || c.items[1].AI.Price != "" || c.items[2].AI != nil {
		t.Fatal(c.items)
	}
	d.active = []int{2}
	d.applyBatch(batchResult{err: errors.New("測試離線")})
	d.collection = mustLoad(t, dir)
	d.startPending()
	if len(d.active) != 0 {
		t.Fatal("unexpected restart")
	}
	md := string(readFile(t, filepath.Join(dir, reportName)))
	for _, want := range []string{"值得賣 | 12 Exalted Orb", "不建議賣 | —", "估價失敗", "測試離線"} {
		if !strings.Contains(md, want) {
			t.Fatal(md)
		}
	}
	if !d.capture(sample(zh)).warn || len(d.items) != 3 {
		t.Fatal("duplicate")
	}
}

func TestInvalidReply(t *testing.T) {
	if _, err := parseResults([]byte(`{"items":[{"number":2,"reason":"test"}]}`), 1, time.Now()); err == nil {
		t.Fatal("unknown ID")
	}
	res, err := parseResults([]byte(`{"items":[{"number":1,"decision":"值得賣","price":"100 ex","reason":"test","league":"S","source":"file:///tmp/x"}]}`), 1, time.Now())
	if err != nil || res[0].Decision != "待查" || res[0].Price != "" {
		t.Fatal(res, err)
	}
}
