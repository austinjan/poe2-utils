package main

import (
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"
)

//go:embed web/*
var assets embed.FS

const wmWeb = 0x8003

type webUI struct {
	base, token string
	requests    chan webCall
	server      *http.Server
}
type webInput struct {
	Action  string
	Version string
	Batch   string
	Profile profile
	ID      string
	Slot    string
}
type webCall struct {
	input webInput
	reply chan []byte
}

func (d *desktop) startWeb() error {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	host := listener.Addr().String()
	ui := &webUI{base: "http://" + host, token: rand.Text(), requests: make(chan webCall, 32)}
	d.web = ui
	h := d.window
	ui.server = &http.Server{ReadTimeout: 5 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; object-src 'none'; base-uri 'none'; form-action 'none'; img-src 'self' data:")
		if r.Host != host {
			http.Error(w, "Invalid host", 403)
			return
		}
		switch r.URL.Path {
		case "/", "/app.css", "/app.js", "/profile.mjs":
			if r.Method != "GET" {
				http.Error(w, "GET only", 405)
				return
			}
			path := "web" + r.URL.Path
			if path == "web/" {
				path += "index.html"
			}
			content, _ := assets.ReadFile(path)
			w.Header().Set("Content-Type", map[string]string{"/": "text/html; charset=utf-8", "/app.js": "text/javascript; charset=utf-8", "/profile.mjs": "text/javascript; charset=utf-8", "/app.css": "text/css; charset=utf-8"}[r.URL.Path])
			w.Write(content)
		case "/api":
			if r.Method != "POST" || r.Header.Get("Origin") != ui.base || r.Header.Get("X-Collector") != ui.token {
				http.Error(w, "Access denied", 403)
				return
			}
			q := webCall{reply: make(chan []byte, 1)}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&q.input); err != nil {
				http.Error(w, "Invalid input", 400)
				return
			}
			select {
			case ui.requests <- q:
			default:
				http.Error(w, "Busy", 503)
				return
			}
			user.NewProc("PostMessageW").Call(h, wmWeb, 0, 0)
			select {
			case b := <-q.reply:
				w.Header().Set("Content-Type", "application/json")
				w.Write(b)
			case <-r.Context().Done():
			case <-time.After(15 * time.Second):
				http.Error(w, "Busy", 503)
			}
		default:
			http.NotFound(w, r)
		}
	})}
	go ui.server.Serve(listener)
	return nil
}

func (d *desktop) openWeb(page string) {
	if d.web == nil {
		alert("管理頁未啟動，請重新開啟收錄工具")
		return
	}
	// A fragment stays in the browser. The server never accepts the token via URL.
	openPath(d.web.base + "/#" + page + "/" + d.web.token)
}
func (d *desktop) webRequest() {
	if d.web == nil {
		return
	}
	select {
	case call := <-d.web.requests:
		info, err := d.action(call.input)
		if err != nil {
			b, _ := json.Marshal(map[string]string{"error": err.Error()})
			call.reply <- b
			return
		}
		call.reply <- d.webState(info)
	default:
	}
}

func (c *collection) batchKey() string {
	h := sha256.New()
	for _, it := range c.items {
		fmt.Fprintln(h, it.ID, it.Collected.UnixNano())
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}
func (d *desktop) action(in webInput) (string, error) {
	if in.Action == "state" {
		return "", nil
	}
	if in.Version != d.character.version() || in.Batch != d.batchKey() {
		return "", errors.New("清單或角色已更新，請確認最新資料後重試")
	}
	switch in.Action {
	case "profile":
		if !in.Profile.valid() {
			return "", errors.New("請填寫職業、流派及 1～100 的等級")
		}
		next := d.character
		next.Profile = in.Profile
		if err := d.writeCharacter(next); err != nil {
			return "", err
		}
	case "equip", "discard":
		if len(d.pendingGear) == 0 || d.pendingGear[0].ID != in.ID {
			return "", errors.New("這件裝備已處理")
		}
		if in.Action == "equip" {
			if err := d.equip(in.Slot, &d.pendingGear[0]); err != nil {
				return "", err
			}
		}
		d.pendingGear = d.pendingGear[1:]
		if in.Action == "discard" {
			return "已取消這件現裝更新", nil
		}
	case "remove":
		if err := d.equip(in.Slot, nil); err != nil {
			return "", err
		}
	case "next":
		d.nextGear = !d.nextGear
		if d.nextGear {
			return "下一次遊戲內 Ctrl+C 將更新現裝", nil
		}
		return "已恢復一般收錄", nil
	case "compare":
		n, err := d.recheck()
		if err != nil {
			return "", err
		}
		if n == 0 {
			return "沒有可比較的候選裝備", nil
		}
		return fmt.Sprintf("已排入 %d 件換裝分析", n), nil
	case "clean":
		if len(d.items) == 0 {
			return "清單已是空的", nil
		}
		if _, err := d.clean(""); err != nil {
			return "", err
		}
		d.show(notice{"清單已備份 · 目前 0 件", "角色與現裝已保留", false})
		return "已備份並清空，角色與現裝已保留", nil
	default:
		return "", errors.New("未知操作")
	}
	if err := d.replace(reportName, d.report()); err != nil {
		return "已儲存，請關閉估價文件再重新整理", nil
	}
	return "已儲存，舊建議可用「換裝分析」重新計算", nil
}

func (d *desktop) webState(info string) []byte {
	type row struct {
		No                                                                               int
		Name, Base, Class, Rarity, Sale, Price, Reason, Confidence, Advice, Detail, Text string
		Level                                                                            int
		DPS                                                                              *Damage
		Working                                                                          bool
	}
	version := d.character.version()
	rows := make([]row, 0, len(d.items))
	for i, it := range d.items {
		v, detail := d.comparison(it, version)
		active := slices.Contains(d.active, i)
		r := row{No: i + 1, Name: it.Name, Base: it.Base, Class: it.Class, Rarity: it.Rarity, Level: it.Level, DPS: it.DPS, Text: it.Raw, Advice: v, Detail: detail, Sale: "排隊中", Working: active || d.review[i]}
		if a := it.AI; a != nil {
			r.Sale, r.Price, r.Reason, r.Confidence = a.Decision, a.Price, a.Reason, a.Confidence
			if a.Failure != "" {
				r.Sale = "估價失敗"
				r.Reason = a.Failure
			}
		} else if active && !d.comparing {
			r.Sale = "估價中"
		}
		if v == "已售" || v == "現裝" {
			r.Sale = v
			r.Price = ""
		}
		if d.review[i] {
			r.Advice = "分析中"
		}
		rows = append(rows, r)
	}
	var pending any
	if len(d.pendingGear) > 0 {
		it := d.pendingGear[0]
		pending = map[string]any{"id": it.ID, "name": it.Name, "slots": gearSlots(it.Class), "count": len(d.pendingGear)}
	}
	state := map[string]any{"info": info, "version": version, "batch": d.batchKey(), "player": d.character, "slots": slots, "rows": rows, "pending": pending, "next": d.nextGear, "busy": len(d.review) > 0, "market": strings.TrimPrefix(market, "POE2 ")}
	b, _ := json.Marshal(state)
	return b
}
