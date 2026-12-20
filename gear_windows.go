package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const characterFile = "角色.json"

type profile struct {
	Class      string `json:"class"`
	Ascendancy string `json:"ascendancy"`
	Level      int    `json:"level"`
	Build      string `json:"build"`
	Skill      string `json:"skill"`
	Priorities string `json:"priorities"`
	Stats      string `json:"stats"`
}

func (p profile) valid() bool {
	return strings.TrimSpace(p.Class) != "" && strings.TrimSpace(p.Build) != "" && p.Level >= 1 && p.Level <= 100
}

type equipped struct {
	Name    string  `json:"name"`
	Text    string  `json:"text"`
	DPS     *Damage `json:"dps,omitempty"`
	Updated string  `json:"updated"`
}
type character struct {
	Profile profile             `json:"profile"`
	Gear    map[string]equipped `json:"gear"`
}

func (ch character) version() string {
	b, _ := json.Marshal(ch)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

var slots = []string{"武器 I 主手", "武器 I 副手", "武器 II 主手", "武器 II 副手", "武器 III 主手", "武器 III 副手", "頭盔", "胸甲", "手套", "鞋子", "項鍊", "左戒指", "右戒指", "腰帶", "生命藥劑", "魔力藥劑", "護符 1", "護符 2", "護符 3"}

func gearSlots(class string) []string {
	switch strings.ToLower(strings.TrimSpace(class)) {
	case "helmet", "helmets", "頭部", "頭盔", "頭盔類":
		return slots[6:7]
	case "body armour", "body armours", "body armor", "body armors", "胸甲", "身體護甲":
		return slots[7:8]
	case "gloves", "手套":
		return slots[8:9]
	case "boots", "鞋子", "靴子", "鞋":
		return slots[9:10]
	case "amulet", "amulets", "項鍊", "項鏈":
		return slots[10:11]
	case "rings", "ring", "戒指":
		return slots[11:13]
	case "belt", "belts", "腰帶":
		return slots[13:14]
	case "life flasks", "life flask", "生命藥劑", "生命藥瓶":
		return slots[14:15]
	case "mana flasks", "mana flask", "魔力藥劑", "魔力藥瓶":
		return slots[15:16]
	case "charms", "charm", "護符":
		return slots[16:]
	case "盾牌", "盾", "圓盾", "箭袋", "法器", "聚能器", "shields", "bucklers", "quivers", "foci", "focus":
		return []string{slots[1], slots[3], slots[5]}
	case "弓", "十字弓", "弩", "長杖", "細杖", "魔符", "bows", "crossbows", "staves", "quarterstaves", "talismans":
		return []string{slots[0], slots[2], slots[4]}
	case "單手劍", "雙手劍", "單手斧", "雙手斧", "單手錘", "雙手錘", "單手鎚", "雙手鎚", "匕首", "長矛", "法杖", "權杖", "爪", "魔杖", "one hand swords", "two hand swords", "one hand axes", "two hand axes", "one hand maces", "two hand maces", "daggers", "spears", "wands", "sceptres", "scepters", "claws", "swords":
		return slots[:6]
	}
	return nil
}

func (c *collection) readCharacter() error {
	b, err := os.ReadFile(filepath.Join(c.dir, characterFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = json.Unmarshal(b, &c.character); err != nil {
		return fmt.Errorf("無法讀取角色設定，原檔已保留：%w", err)
	}
	return nil
}
func (c *collection) writeCharacter(ch character) error {
	b, err := json.MarshalIndent(ch, "", "  ")
	if err != nil {
		return err
	}
	if err = c.replace(characterFile, b); err != nil {
		return err
	}
	c.character = ch
	return nil
}

func (c *collection) equip(slot string, it *Item) error {
	if !slices.Contains(slots, slot) {
		return errors.New("未知部位")
	}
	next := c.character
	next.Gear = maps.Clone(next.Gear)
	if next.Gear == nil {
		next.Gear = map[string]equipped{}
	}
	if it == nil {
		delete(next.Gear, slot)
	} else {
		if !slices.Contains(gearSlots(it.Class), slot) {
			return errors.New("裝備部位不符")
		}
		next.Gear[slot] = equipped{it.Name, it.Raw, it.DPS, time.Now().Format("2006-01-02 15:04:05")}
	}
	return c.writeCharacter(next)
}

func (c *collection) worn(it Item) string {
	raw := normalized(it.Raw)
	for slot, g := range c.character.Gear {
		if normalized(g.Text) == raw {
			return slot
		}
	}
	return ""
}

func (d *desktop) updateGear(read func() (string, error)) notice {
	text, err := read()
	if err != nil {
		return notice{"未更新現裝", err.Error(), true}
	}
	it, err := parseItem(text, time.Now())
	if err != nil {
		return notice{"未更新現裝", errFormat.Error(), true}
	}
	options := gearSlots(it.Class)
	if len(options) == 0 {
		return notice{"未更新現裝", "無法辨識部位 · " + it.Class, true}
	}
	if len(options) > 1 {
		d.pendingGear = append(d.pendingGear, it)
		return notice{"請在管理頁選擇部位", it.Name + " · 已暫存，不會加入待售清單", false}
	}
	if err := d.equip(options[0], &it); err != nil {
		return notice{"未更新現裝", "無法寫入角色檔", true}
	}
	if err := d.replace(reportName, d.report()); err != nil {
		return notice{"現裝已更新", "請關閉估價文件再重新整理", true}
	}
	return notice{"已更新現裝 · " + options[0], it.Name, false}
}
