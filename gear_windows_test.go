package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func sampleDesktop(t *testing.T) *desktop {
	t.Helper()
	d := &desktop{collection: mustLoad(t, t.TempDir())}
	p := profile{Class: "Ranger", Ascendancy: "Deadeye", Level: 75, Build: "Lightning Bow", Skill: "Lightning Arrow"}
	if _, err := d.action(webInput{Action: "profile", Version: d.character.version(), Batch: d.batchKey(), Profile: p}); err != nil {
		t.Fatal(err)
	}
	if n := d.updateGear(sample(strings.Replace(boots, "30%", "10%", 1))); n.warn {
		t.Fatal(n)
	}
	return d
}

func TestGearAndSettings(t *testing.T) {
	d := sampleDesktop(t)
	if len(d.items) != 0 || d.character.Gear["鞋子"].Name == "" {
		t.Fatal(d.character)
	}
	reads := 0
	ring := "Item Class: Rings\nRarity: Rare\nSun Band\nGold Ring\n--------\nItem Level: 64"
	d.updateGear(func() (string, error) { reads++; return ring, nil })
	if reads != 1 || len(d.pendingGear) != 1 || len(d.character.Gear) != 1 {
		t.Fatal(reads, d.pendingGear)
	}
	in := webInput{Action: "equip", ID: d.pendingGear[0].ID, Version: d.character.version(), Batch: d.batchKey(), Slot: "鞋子"}
	if _, err := d.action(in); err == nil {
		t.Fatal("invalid slot")
	}
	in.Slot = "右戒指"
	if _, err := d.action(in); err != nil {
		t.Fatal(err)
	}
	if _, err := d.action(in); err == nil {
		t.Fatal("stale submission")
	}
	if len(d.pendingGear) > 0 || d.character.Gear["右戒指"].Name != "Sun Band" {
		t.Fatal("wrong ring")
	}
	d.capture(sample(boots))
	d.items[0].Upgrade = &upgrade{Version: d.character.version(), Verdict: "建議更換", Slot: "鞋子", Gain: "移速提升"}
	if !strings.Contains(string(d.report()), "建議更換") {
		t.Fatal(string(d.report()))
	}
	p := d.character.Profile
	p.Build = "另一流派"
	if _, err := d.action(webInput{Action: "profile", Profile: p, Version: d.character.version(), Batch: d.batchKey()}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(d.report()), "待重算") {
		t.Fatal("old recommendation")
	}
	if _, err := d.clean(""); err != nil {
		t.Fatal(err)
	}
	reloaded := mustLoad(t, d.dir)
	if reloaded.character.Profile != p || len(reloaded.character.Gear) != 2 || reloaded.character.version() != d.character.version() {
		t.Fatal("profile lost")
	}
	if !json.Valid(d.webState("")) {
		t.Fatal("invalid state")
	}
}

func TestWebRestrictions(t *testing.T) {
	d := sampleDesktop(t)
	if err := d.startWeb(); err != nil {
		t.Fatal(err)
	}
	defer d.web.server.Close()
	for _, a := range []struct{ host, origin, token string }{
		{"", d.web.base, ""},
		{"", "https://example.com", d.web.token},
		{"example.com", d.web.base, d.web.token},
	} {
		req, _ := http.NewRequest("POST", d.web.base+"/api", strings.NewReader(`{"action":"clean"}`))
		if a.host != "" {
			req.Host = a.host
		}
		req.Header.Set("Origin", a.origin)
		req.Header.Set("X-Collector", a.token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 403 {
			t.Fatal(res.Status)
		}
	}
	for _, path := range []string{"/", "/app.js", "/profile.mjs", "/app.css"} {
		resp, err := http.Get(d.web.base + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 || resp.ContentLength == 0 || resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatal(resp.Status)
		}
	}
}

func TestCompareOnly(t *testing.T) {
	d := sampleDesktop(t)
	d.capture(sample(boots))
	d.capture(sample(en))
	d.items[1].Valuation.Status = "已售"
	d.items[0].AI = &appraisal{Decision: "不建議賣"}
	d.active = []int{0}
	if n, err := d.recheck(); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	d.comparing = true
	d.applyBatch(batchResult{results: []appraisal{{Upgrade: &upgrade{Verdict: "建議更換", Slot: "鞋子", Version: d.character.version()}}}})
	c := mustLoad(t, d.dir)
	if c.items[0].AI.Decision != "不建議賣" || c.items[0].Upgrade.Verdict != "建議更換" || c.items[1].Upgrade != nil {
		t.Fatal("wrong result")
	}
}

func TestProfileHTTPRoundTrip(t *testing.T) {
	d := sampleDesktop(t)
	if err := d.startWeb(); err != nil {
		t.Fatal(err)
	}
	defer d.web.server.Close()
	// Use the same request dispatcher as the tray, without a desktop window.
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		timer := time.NewTicker(time.Millisecond)
		defer timer.Stop()
		for {
			select {
			case <-stop:
				return
			case <-timer.C:
				d.webRequest()
			}
		}
	}()
	p := d.character.Profile
	p.Level++
	p.Stats = "火焰抗性 70%"
	body, err := json.Marshal(map[string]any{"action": "profile", "version": d.character.version(), "batch": d.batchKey(), "profile": p})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest("POST", d.web.base+"/api", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", d.web.base)
	req.Header.Set("X-Collector", d.web.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var payload struct {
		Player character
		Info   string
	}
	if err := json.NewDecoder(res.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 200 || payload.Player.Profile != p || !strings.Contains(payload.Info, "已儲存") {
		t.Fatal(res.Status, payload)
	}
	c := mustLoad(t, d.dir)
	if c.character.Profile != p || len(c.character.Gear) != 1 {
		t.Fatal(c.character)
	}
}

func TestGearLive(t *testing.T) {
	if os.Getenv("COLLECTOR_GEAR_TEST") != "1" {
		t.Skip("opt-in live estimates")
	}
	d := sampleDesktop(t)
	d.capture(sample(boots))
	for _, mode := range []string{"pricing", "comparison"} {
		if mode == "pricing" {
			d.startPending()
		} else if n, err := d.recheck(); n != 1 || err != nil {
			t.Fatal(n, err)
		}
		select {
		case r := <-d.done:
			if r.err != nil {
				t.Fatal(mode, r.err)
			}
			d.applyBatch(r)
			it := d.items[0]
			if it.AI == nil || it.Upgrade == nil || it.Upgrade.Verdict == "分析失敗" {
				t.Fatal(it)
			}
			t.Log(mode, it.AI.Decision, *it.Upgrade)
		case <-time.After(4 * time.Minute):
			t.Fatal("timeout")
		}
	}
}
