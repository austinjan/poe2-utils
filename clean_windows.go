package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"
)

const backupFolder = "backups"

func (d *desktop) confirmClean() {
	count := len(d.items)
	if count == 0 {
		d.show(notice{"清單已是空的", "在遊戲中按 Ctrl+C 即可開始收錄", false})
		return
	}
	msg := fmt.Sprintf("要備份並清空全部 %d 件裝備嗎？\n\n四份檔案會保存在收錄資料夾的 backups 內。未完成的估價會停止，新一批可重新收錄相同裝備。\n\n請先儲存並關閉試算表。", count)
	// Yes/No, warning, default No. The dialog runs a nested message loop.
	answer, _, _ := user.NewProc("MessageBoxW").Call(d.window, uintptr(unsafe.Pointer(wide(msg))), uintptr(unsafe.Pointer(wide("Clean · 開始新一批"))), 0x134)
	if answer != 6 {
		return
	}
	if len(d.items) != count {
		d.show(notice{"清單已變動，未清空", "請確認件數後再選 Clean", true})
		return
	}
	_, err := d.clean("")
	if err != nil {
		alert("未清空清單。請關閉檔案並確認備份目錄可寫入。\n\n" + err.Error())
		return
	}
	d.show(notice{fmt.Sprintf("已備份 %d 件 · 目前 0 件", count), "新一批已就緒，可從選單開啟備份資料夾", false})
}

// Backup the exact original bytes, including unsynced spreadsheet edits.
// Replace the views first and commit the empty JSONL last. The UI thread
// owns all writes, so a background estimate cannot modify the files mid-reset.
func (d *desktop) clean(expectedHash string) (string, error) {
	if len(d.items) == 0 {
		return "", nil
	}
	fresh := &collection{dir: d.dir, index: make(map[string]int), character: d.character}
	csv, err := fresh.csvData()
	if err != nil {
		return "", err
	}
	fresh.lastCSV = sha256.Sum256(csv)
	files := []struct {
		name       string
		empty, old []byte
	}{
		{"items.csv", csv, nil},
		{"items.md", fresh.markdown(), nil},
		{reportName, fresh.report(), nil},
		{"items.jsonl", nil, nil},
	}
	for i, f := range files {
		data, err := os.ReadFile(filepath.Join(d.dir, f.name))
		if err != nil {
			return "", err
		}
		if f.name == "items.jsonl" && expectedHash != "" && !strings.EqualFold(expectedHash, fmt.Sprintf("%x", sha256.Sum256(data))) {
			return "", errors.New("主檔已變動，取消清空")
		}
		files[i].old = data
	}
	root := filepath.Join(d.dir, backupFolder)
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	path, err := os.MkdirTemp(root, time.Now().Format("2006-01-02_150405")+"-")
	if err != nil {
		return "", err
	}
	backup := collection{dir: path}
	for _, f := range files {
		if err := backup.replace(f.name, f.old); err != nil {
			return path, err
		}
		check, err := os.ReadFile(filepath.Join(path, f.name))
		if err != nil || !bytes.Equal(check, f.old) {
			return path, fmt.Errorf("備份驗證失敗 %s", f.name)
		}
	}
	for i, f := range files {
		data, err := os.ReadFile(filepath.Join(d.dir, f.name))
		if err == nil && !bytes.Equal(data, f.old) {
			err = fmt.Errorf("%s 已變動", f.name)
		}
		if err == nil {
			err = d.replace(f.name, f.empty)
		}
		if err != nil {
			for _, prev := range files[:i] {
				if restoreErr := d.replace(prev.name, prev.old); restoreErr != nil {
					err = errors.Join(err, fmt.Errorf("請從 %s 還原 %s：%w", path, prev.name, restoreErr))
				}
			}
			return path, err
		}
	}
	// Detach the old result channel. A late completion message can only
	// inspect the new queue, even if the same item is collected again.
	if d.cancel != nil {
		d.cancel()
	}
	d.queue = queue{}
	d.collection = fresh
	return path, nil
}
