package main

import (
	"context"
	"fmt"
	"strings"
	"time"
)

func cell(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return "—"
	}
	return strings.NewReplacer("|", "\\|", "[", "\\[", "]", "\\]", "<", "&lt;", ">", "&gt;").Replace(s)
}

func (c *collection) report() []byte {
	var b, refs strings.Builder
	version := c.character.version()
	fmt.Fprintln(&b, "# 裝備估價")
	fmt.Fprintf(&b, "\n%s · 共 %d 件 · 新收錄在前\n\n", market, len(c.items))
	if p := c.character.Profile; p.valid() {
		fmt.Fprintf(&b, "Lv.%d · %s · %s · %s · %s\n\n", p.Level, cell(p.Class), cell(p.Ascendancy), cell(p.Build), cell(p.Skill))
	}
	if len(c.items) == 0 {
		fmt.Fprintln(&b, "在遊戲中對裝備按 Ctrl+C，新裝備會自動排入估價。")
	} else {
		fmt.Fprintln(&b, "| 值得賣嗎 | 建議售價 | 裝備 | 換裝建議 | 估價理由 | 信心 | 聯盟與估價時間 |")
		fmt.Fprintln(&b, "|---|---|---|---|---|---|---|")
	}
	for i := len(c.items) - 1; i >= 0; i-- {
		it := c.items[i]
		decision, price, reason, confidence, when := "排隊中", "", "", "", ""
		if a := it.AI; a != nil {
			if a.Failure != "" {
				decision, reason = "估價失敗", a.Failure
			} else {
				decision, price, reason, confidence, when = a.Decision, a.Price, a.Reason, a.Confidence, a.League+" "+a.Date
			}
		}
		label := fmt.Sprintf("#%03d %s", i+1, it.Name)
		if it.Base != "" && it.Base != it.Name {
			label += " · " + it.Base
		}
		if it.DPS != nil {
			label += fmt.Sprintf(" · %.2f DPS", it.DPS.Total)
		}
		if it.Valuation.Status == "已售" {
			decision = "已售"
			price = ""
		}
		ref := ""
		if it.AI != nil && it.AI.Source != "" {
			ref = fmt.Sprintf(" [來源][%d]", i+1)
			fmt.Fprintf(&refs, "[%d]: %s\n", i+1, it.AI.Source)
		}
		verdict, _ := c.comparison(it, version)
		if verdict == "現裝" {
			decision = "自用"
			price = ""
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s%s | %s | %s |\n", cell(decision), cell(price), cell(label), cell(verdict), cell(reason), ref, cell(confidence), cell(when))
	}
	if len(c.items) > 0 {
		fmt.Fprintln(&b, "\n## 換裝分析")
		for i, it := range c.items {
			v, why := c.comparison(it, version)
			if why != "" {
				fmt.Fprintf(&b, "\n- #%03d %s · **%s**　%s\n", i+1, cell(it.Name), cell(v), cell(why))
			}
		}
	}
	fmt.Fprintln(&b, "\n建議售價是 AI 試掛價。待查表示缺乏可靠依據，請勿直接當作無價值。")
	if refs.Len() > 0 {
		b.WriteString("\n" + refs.String())
	}
	return []byte(b.String())
}

type batchResult struct {
	results []appraisal
	err     error
}

// Only the window thread owns the collection. A worker receives an immutable
// snapshot of up to six new items and posts one completion back to that thread.
type queue struct {
	review    map[int]bool
	comparing bool
	active    []int
	done      chan batchResult
	cancel    context.CancelFunc
}

func (d *desktop) startPending() {
	if len(d.active) != 0 {
		return
	}
	var jobs []job
	d.comparing = len(d.review) > 0
	for i, it := range d.items {
		if it.Valuation.Status == "已售" || d.worn(it) != "" {
			delete(d.review, i)
			continue
		}
		if (d.comparing && !d.review[i]) || (!d.comparing && it.AI != nil) {
			continue
		}
		d.active = append(d.active, i)
		jobs = append(jobs, job{Number: len(jobs) + 1, Text: it.Raw, DPS: it.DPS, Slots: gearSlots(it.Class)})
		if len(jobs) == 6 {
			break
		}
	}
	if len(jobs) == 0 {
		if d.comparing {
			d.comparing = false
			d.startPending()
		}
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	done := make(chan batchResult, 1)
	d.cancel, d.done = cancel, done
	h := d.window
	ch, onlyCompare := d.character, d.comparing
	go func() {
		defer cancel()
		var results []appraisal
		var err error
		if onlyCompare {
			results, err = compare(ctx, jobs, ch)
		} else {
			results, err = estimate(ctx, jobs, ch)
		}
		done <- batchResult{results, err}
		if h != 0 {
			user.NewProc("PostMessageW").Call(h, wmEstimated, 0, 0)
		}
	}()
}

func (d *desktop) finishBatch() {
	select {
	case result := <-d.done:
		d.applyBatch(result)
		d.startPending()
	default:
	}
}

func (d *desktop) applyBatch(result batchResult) {
	for j, i := range d.active {
		it := &d.items[i]
		if d.comparing {
			delete(d.review, i)
			if result.err == nil {
				it.Upgrade = result.results[j].Upgrade
			} else {
				it.Upgrade = &upgrade{Verdict: "分析失敗", Check: result.err.Error(), Version: d.character.version()}
			}
			continue
		}
		if result.err != nil {
			it.AI = &appraisal{Failure: result.err.Error()}
			continue
		}
		a := result.results[j]
		if a.Upgrade != nil && a.Upgrade.Version == d.character.version() {
			it.Upgrade = a.Upgrade
			delete(d.review, i)
		}
		a.Upgrade = nil
		it.AI = &a
		if it.Valuation.Price == "" {
			it.Valuation.Price = a.Price
		}
		if it.Valuation.Confidence == "" {
			it.Valuation.Confidence = a.Confidence
		}
		if it.Valuation.Status == "待估價" {
			it.Valuation.Status = a.Decision
		}
	}
	d.active = nil
	wasComparison := d.comparing
	d.comparing = false
	d.done = nil
	d.cancel = nil
	commit, view := d.save()
	if d.window == 0 {
		return
	}
	switch {
	case commit != nil:
		d.show(notice{"估價儲存失敗", "請關閉主檔後按重新整理", true})
	case view != nil:
		d.show(notice{"估價檔案待更新", view.Error(), true})
	case wasComparison && result.err != nil:
		d.show(notice{"換裝分析失敗", result.err.Error(), true})
	case wasComparison && len(d.review) == 0:
		d.show(notice{"換裝分析完成", "請開啟管理頁或估價.md 查看", false})
	case result.err != nil:
		d.show(notice{"估價失敗，可從系統匣重試", result.err.Error(), true})
	}
}

func (d *desktop) retryFailed() {
	for i, it := range d.items {
		if it.AI != nil && (it.AI.Failure != "" || it.AI.Decision == "待查") {
			d.items[i].AI = nil
			if it.Valuation.Status == "待查" {
				d.items[i].Valuation.Status = "待估價"
				d.items[i].Valuation.Confidence = ""
			}
		}
	}
	d.refresh(false)
	d.startPending()
}
