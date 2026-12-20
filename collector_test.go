package main

import (
	"bytes"
	"encoding/csv"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const zh = `物品種類：長矛
稀有度: 稀有
燼火 風暴
鋼鐵長矛
--------
物理傷害: 46 到 137 (augmented)
元素傷害：5 至 15 (fire), 1—39 (lightning)
每秒攻擊次數: 1.72 (augmented)
--------
需求: 等級 54, 30 力量
--------
物品等級：82
--------
{ 前綴 "火焰的"(階層：5) — 傷害,元素 }
附加 5(4-6) 至 15(12-17) 火焰傷害
{ 後綴 "迅捷之"(階級: 2) }
增加 11(11-13)% 攻擊速度
`

const en = `Item Class: Crossbows
Rarity: Rare
Silver Volley
Expert Crossbow
--------
Physical Damage: 74-231 (augmented)
Fire Damage: 10-20 (fire)
Cold Damage: 5-7 (cold)
Lightning Damage: 10-273 (lightning)
Chaos Damage: 1-9
Attacks per Second: 1.89 (augmented)
--------
Item Level: 80
--------
{ Prefix Modifier "Storm" (Tier: 2) — Damage }
Adds 10(1-16) to 273(239-300) Lightning Damage
--------
Corrupted`

const boots = `物品種類: 鞋子
稀有度: 魔法
迅捷之皮靴
--------
閃避值: 230
--------
物品等級: 72
--------
增加 30% 移動速度`

func TestBilingualDPS(t *testing.T) {
	for _, tt := range []struct {
		raw, lang, name string
		level, tier     int
		damage          Damage
	}{
		{zh, "zh-TW", "燼火 風暴", 82, 5, Damage{1.72, 157.38, 51.6, 0, 208.98}},
		{en, "en", "Silver Volley", 80, 2, Damage{1.89, 288.23, 307.13, 9.45, 604.8}},
	} {
		raw := "\ufeff" + strings.ReplaceAll(tt.raw, "\n", "\r\n") + "\r\n"
		it, err := parseItem(raw, time.Now())
		if err != nil || it.Language != tt.lang || it.Name != tt.name || it.Raw != raw || it.Level != tt.level ||
			it.Modifiers[0].Tier != tt.tier || len(it.Modifiers[0].Lines) != 1 || it.DPS == nil || *it.DPS != tt.damage {
			t.Fatalf("%+v %v DPS %+v", it, err, it.DPS)
		}
	}
}

func TestPlainAndPartial(t *testing.T) {
	it, err := parseItem(boots, time.Now())
	if err != nil || it.DPS != nil || it.Modifiers[0].Tier != 0 || it.Modifiers[0].Lines[0] != "增加 30% 移動速度" {
		t.Fatal(it, err)
	}
	for _, bad := range []string{"", "unrelated text", zh + en, "Item Class: Bow\nRarity: Normal\nBow", "物品種類: 通貨\n稀有度: 通貨\n測試\n--------\n堆疊: 3"} {
		if _, err := parseItem(bad, time.Now()); err == nil {
			t.Fatal("unexpected item", bad)
		}
	}
	it, _ = parseItem(strings.Replace(zh, "5 至 15", "??", 1), time.Now())
	if it.DPS != nil {
		t.Fatal("partial range")
	}
	it, _ = parseItem("Item Class: Bows\nRarity: Normal\nBow\n--------\n[ElementalDamage|Elemental] Damage: 1-5, 12 to 16\nAttacks per Second: 1.2\n--------\nItem Level: 8", time.Now())
	if it.DPS == nil || it.DPS.Total != 20.4 || it.Base != "Bow" {
		t.Fatal(it)
	}
}

func sample(s string) func() (string, error) { return func() (string, error) { return s, nil } }
func mustLoad(t *testing.T, dir string) *collection {
	t.Helper()
	c, err := load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestOnceAndDuplicateAfterRestart(t *testing.T) {
	dir := t.TempDir()
	c := mustLoad(t, dir)
	calls := 0
	n := c.capture(func() (string, error) { calls++; return zh, nil })
	if n.warn || calls != 1 || !strings.Contains(n.title, "1 件") {
		t.Fatal(n, calls)
	}
	c = mustLoad(t, dir)
	n = c.capture(sample(strings.ReplaceAll(zh, "\n", "\r\n")))
	if !n.warn || !strings.Contains(n.title, "重複") {
		t.Fatal(n)
	}
	n = c.capture(func() (string, error) { calls++; return "", errors.New("busy") })
	if calls != 2 || !n.warn || len(c.items) != 1 || c.items[0].Raw != zh {
		t.Fatal(n, calls)
	}
	if !c.capture(sample("private unrelated text")).warn {
		t.Fatal("unexpected accept")
	}
	if len(mustLoad(t, dir).items) != 1 {
		t.Fatal("wrong count")
	}
}

func TestSyncAfterSort(t *testing.T) {
	dir := t.TempDir()
	c := mustLoad(t, dir)
	for _, s := range []string{zh, en} {
		if n := c.capture(sample(s)); n.warn {
			t.Fatal(n)
		}
	}
	path := filepath.Join(dir, "items.csv")
	data := readFile(t, path)
	if !bytes.HasPrefix(data, []byte("\ufeff")) {
		t.Fatal("missing UTF-8 BOM")
	}
	rows, err := csv.NewReader(bytes.NewReader(data[3:])).ReadAll()
	if err != nil || rows[2][12] != "604.8" {
		t.Fatal(err, rows)
	}
	rows[1], rows[2] = rows[2], rows[1]
	copy(rows[1][13:], []string{"10 ex", "18 ex", "弩, 閃電", "中", "已售"})
	var b bytes.Buffer
	if err = csv.NewWriter(&b).WriteAll(rows); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if n := c.capture(sample(boots)); n.warn {
		t.Fatal(n)
	}
	c = mustLoad(t, dir)
	if len(c.items) != 3 || c.items[0].Valuation.Status != "待估價" || c.items[1].Valuation != (Valuation{"10 ex", "18 ex", "弩, 閃電", "中", "已售"}) {
		t.Fatal(c.items)
	}
	md := string(readFile(t, filepath.Join(dir, "items.md")))
	for _, text := range []string{zh, en, boots, "18 ex", "已售", "Total DPS 208.98"} {
		if !strings.Contains(md, text) {
			t.Fatal(text)
		}
	}
	if safeCell(" =2+2") != "' =2+2" {
		t.Fatal("formula")
	}
}

func TestBadFilesPreserved(t *testing.T) {
	dir := t.TempDir()
	c := mustLoad(t, dir)
	for _, file := range []string{"items.csv", "items.jsonl"} {
		path := filepath.Join(dir, file)
		if err := os.WriteFile(path, []byte("bad"), 0600); err != nil {
			t.Fatal(err)
		}
		if file == "items.csv" {
			if n := c.capture(sample(zh)); !n.warn || len(mustLoad(t, dir).items) != 1 {
				t.Fatal(n)
			}
		} else if _, err := load(dir); err == nil {
			t.Fatal("bad file accepted")
		}
		if string(readFile(t, path)) != "bad" {
			t.Fatal(file)
		}
	}
}
