package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Valuation struct {
	Quick      string `json:"quick_sale_price"`
	Price      string `json:"suggested_price"`
	Build      string `json:"suitable_builds"`
	Confidence string `json:"confidence"`
	Status     string `json:"sale_status"`
}

type Item struct {
	ID         string            `json:"id"`
	Collected  time.Time         `json:"collected_at"`
	Language   string            `json:"language"`
	Class      string            `json:"item_class"`
	Rarity     string            `json:"rarity"`
	Name       string            `json:"name"`
	Base       string            `json:"base_type,omitempty"`
	Level      int               `json:"item_level,omitempty"`
	Properties map[string]string `json:"properties"`
	Modifiers  []Modifier        `json:"modifiers"`
	DPS        *Damage           `json:"dps"`
	Valuation  Valuation         `json:"valuation"`
	AI         *appraisal        `json:"appraisal,omitempty"`
	Upgrade    *upgrade          `json:"upgrade,omitempty"`
	Raw        string            `json:"raw_text"`
}

type Modifier struct {
	Header string   `json:"header,omitempty"`
	Tier   int      `json:"tier,omitempty"`
	Lines  []string `json:"lines"`
}

type Damage struct {
	APS       float64 `json:"attacks_per_second"`
	Physical  float64 `json:"physical"`
	Elemental float64 `json:"elemental"`
	Chaos     float64 `json:"chaos"`
	Total     float64 `json:"total"`
}

var (
	separator  = regexp.MustCompile("^-{6,}$")
	tier       = regexp.MustCompile(`(?i)(?:tier|階層|階級|等階|層級)\s*[:：]?\s*(\d+)`)
	number     = regexp.MustCompile(`^\d+(?:\.\d+)?`)
	span       = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*(?:[-–—−~～至到]|to)\s*(\d+(?:\.\d+)?)`)
	annotation = regexp.MustCompile(`\([^()]*\)|（[^（）]*）`)
	link       = regexp.MustCompile(`\[[^\]|]+\|([^\]]+)\]`)
	errFormat  = errors.New("找不到裝備資料，請對裝備按 Ctrl+C 再收錄")
)

var normalizeEOL = strings.NewReplacer("\r\n", "\n", "\r", "\n")

func normalized(s string) string {
	return strings.TrimSpace(normalizeEOL.Replace(strings.TrimPrefix(s, "\ufeff")))
}

func itemID(s string) string {
	return fmt.Sprintf("p2-%x", sha256.Sum256([]byte(s)))
}

func field(line string) (string, string) {
	key, val, _ := strings.Cut(strings.Replace(line, "：", ":", 1), ":")
	key = link.ReplaceAllString(key, "$1")
	return strings.TrimSpace(key), strings.TrimSpace(val)
}

func parseItem(raw string, now time.Time) (Item, error) {
	text := normalized(raw)
	var sections [][]string
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if separator.MatchString(line) {
			if len(lines) > 0 {
				sections = append(sections, lines)
				lines = nil
			}
		} else if line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) > 0 {
		sections = append(sections, lines)
	}
	if len(sections) < 2 || len(sections[0]) < 3 {
		return Item{}, errFormat
	}
	header := sections[0]
	classKey, class := field(header[0])
	rarityKey, rarity := field(header[1])
	if class == "" || rarity == "" {
		return Item{}, errFormat
	}
	it := Item{ID: itemID(text), Collected: now, Raw: raw, Class: link.ReplaceAllString(class, "$1"), Rarity: rarity, Name: header[2],
		Properties: map[string]string{}, Modifiers: []Modifier{}, Valuation: Valuation{Status: "待估價"}}
	switch {
	case strings.EqualFold(classKey, "Item Class") && strings.EqualFold(rarityKey, "Rarity"):
		it.Language = "en"
	case (classKey == "物品種類" || classKey == "物品類別" || classKey == "物品類型") && rarityKey == "稀有度":
		it.Language = "zh-TW"
	default:
		return Item{}, errFormat
	}
	switch strings.ToLower(rarity) {
	case "normal", "magic", "rare", "unique", "普通", "一般", "魔法", "稀有", "傳奇":
	default:
		return Item{}, errFormat
	}
	if len(header) > 3 {
		it.Base = header[len(header)-1]
	} else if rarity == "普通" || rarity == "一般" || strings.EqualFold(rarity, "normal") {
		it.Base = it.Name
	}

	var stats weaponStats
	for _, section := range sections[1:] {
		advanced := false
		for _, line := range section {
			k, v := field(line)
			key := strings.ToLower(k)
			switch key {
			case "item class", "物品種類", "物品類別", "物品類型":
				return Item{}, errFormat
			case "item level", "物品等級":
				it.Level, _ = strconv.Atoi(number.FindString(v))
				continue
			}
			if strings.HasPrefix(line, "{") || strings.HasPrefix(line, "｛") {
				m := Modifier{Header: line}
				if match := tier.FindStringSubmatch(line); match != nil {
					m.Tier, _ = strconv.Atoi(match[1])
				}
				it.Modifiers = append(it.Modifiers, m)
				advanced = true
			} else if advanced {
				m := &it.Modifiers[len(it.Modifiers)-1]
				m.Lines = append(m.Lines, line)
			} else if it.Level == 0 && v != "" {
				it.Properties[k] = v
				stats.add(key, v)
			} else if it.Level > 0 || v == "" && !strings.HasSuffix(line, ":") && !strings.HasSuffix(line, "：") {
				it.Modifiers = append(it.Modifiers, Modifier{Lines: []string{line}})
			}
		}
	}
	it.DPS = stats.result()
	return it, nil
}

// Only the displayed weapon properties include the final local rolls. Never add affixes again.
type weaponStats struct {
	aps, physical, combined, separate, chaos float64
	invalid                                  bool
}

func (w *weaponStats) add(key, value string) {
	var target *float64
	switch key {
	case "attacks per second", "每秒攻擊次數", "每秒攻擊速度", "每秒攻擊":
		w.aps, _ = strconv.ParseFloat(number.FindString(value), 64)
		return
	case "physical damage", "物理傷害":
		target = &w.physical
	case "elemental damage", "元素傷害":
		target = &w.combined
	case "fire damage", "cold damage", "lightning damage", "火焰傷害", "冰冷傷害", "閃電傷害", "冰霜傷害":
		target = &w.separate
	case "chaos damage", "混沌傷害":
		target = &w.chaos
	default:
		return
	}
	plain := annotation.ReplaceAllString(value, "")
	matches := span.FindAllStringSubmatch(plain, -1)
	remainder := strings.Trim(span.ReplaceAllString(plain, ""), " \t,，、")
	if len(matches) == 0 || remainder != "" {
		w.invalid = true
		return
	}
	for _, m := range matches {
		lo, _ := strconv.ParseFloat(m[1], 64)
		hi, _ := strconv.ParseFloat(m[2], 64)
		*target += (lo + hi) / 2
	}
}

func (w weaponStats) result() *Damage {
	e := w.combined
	if e == 0 {
		e = w.separate
	}
	sum := w.physical + e + w.chaos
	if w.invalid || w.aps <= 0 || sum == 0 || math.IsInf(sum*w.aps*100, 0) {
		return nil
	}
	dps := func(x float64) float64 { return math.Round(x*w.aps*100+1e-8) / 100 }
	return &Damage{w.aps, dps(w.physical), dps(e), dps(w.chaos), dps(sum)}
}
