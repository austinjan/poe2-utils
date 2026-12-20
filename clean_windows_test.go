package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func snapshot(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	data := make(map[string][]byte)
	for _, name := range []string{"items.jsonl", "items.csv", "items.md", reportName} {
		data[name] = readFile(t, filepath.Join(dir, name))
	}
	return data
}

func checkSnapshot(t *testing.T, dir string, want map[string][]byte) {
	t.Helper()
	for name, data := range snapshot(t, dir) {
		if !bytes.Equal(data, want[name]) {
			t.Fatal("changed", name)
		}
	}
}

func TestCleanRecollect(t *testing.T) {
	dir := t.TempDir()
	d := &desktop{collection: mustLoad(t, dir)}
	d.capture(sample(zh))
	d.capture(sample(boots))
	path := filepath.Join(dir, "items.csv")
	edited := bytes.Replace(readFile(t, path), []byte("待估價"), []byte("已售"), 1)
	if err := os.WriteFile(path, edited, 0600); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, dir)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	old := make(chan batchResult, 1)
	d.queue = queue{active: []int{1}, cancel: cancel, done: old}
	backup, err := d.clean(fmt.Sprintf("%X", sha256.Sum256(before["items.jsonl"])))
	if err != nil {
		t.Fatal(err)
	}
	checkSnapshot(t, backup, before)
	if len(mustLoad(t, backup).items) != 2 || ctx.Err() == nil || d.done != nil || len(d.index) != 0 || len(d.items) != 0 {
		t.Fatal("reset failed")
	}
	after := snapshot(t, dir)
	if len(after["items.jsonl"]) != 0 || bytes.Count(after["items.csv"], []byte("\n")) != 1 {
		t.Fatal("stale items")
	}
	for _, name := range []string{"items.md", reportName} {
		if !bytes.Contains(after[name], []byte("共 0 件")) {
			t.Fatal(name)
		}
	}
	if path, err := d.clean(""); path != "" || err != nil {
		t.Fatal("empty reset")
	}
	if n := d.capture(sample(boots)); n.warn {
		t.Fatal(n)
	}
	old <- batchResult{results: []appraisal{{Decision: "不建議賣"}}}
	d.finishBatch()
	if len(d.items) != 1 || d.items[0].AI != nil || d.items[0].Valuation.Status != "待估價" {
		t.Fatal("stale result")
	}
	if !d.capture(sample(boots)).warn {
		t.Fatal("duplicate accepted within new batch")
	}
	second, err := d.clean("")
	if err != nil || second == backup {
		t.Fatal("backup collision", err)
	}
	checkSnapshot(t, backup, before)
}

func TestCleanFailure(t *testing.T) {
	for _, name := range []string{"changed", "backups", "items.csv", "items.md", reportName, "items.jsonl"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			d := &desktop{collection: mustLoad(t, dir)}
			d.capture(sample(en))
			before := snapshot(t, dir)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			d.cancel = cancel
			expected := ""
			switch name {
			case "changed":
				expected = strings.Repeat("0", 64)
			case "backups":
				if err := os.WriteFile(filepath.Join(dir, name), []byte("blocked"), 0600); err != nil {
					t.Fatal(err)
				}
			default:
				f, err := os.Open(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
			}
			if _, err := d.clean(expected); err == nil {
				t.Fatal("unexpected success")
			}
			checkSnapshot(t, dir, before)
			if ctx.Err() != nil || len(d.items) != 1 || len(d.index) != 1 {
				t.Fatal("lost active state")
			}
		})
	}
}
