package main

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	api "github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

const studio = "https://commandcode.ai"
const remoteCallback = "http://127.0.0.1:5959/callback"

type browserFlow struct {
	listener          net.Listener
	nonce, key, proof string
}

// Caller holds s.mu. Closing the listener doesn't interrupt an active response.
func (d *keyLogin) stopBrowser() {
	if b := d.browser; b != nil {
		if b.listener != nil {
			b.listener.Close()
		}
		b.key = ""
		d.browser = nil
	}
}

func (s *service) beginBrowser(state string, remote bool) api.ManagementResponse {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.manual[state]
	if d == nil || d.busy || d.auth != nil || !time.Now().Before(d.until) {
		return keyReply(409, "登录已处理或失效")
	}
	if d.browser != nil {
		return keyReply(409, "已有授权正在进行，请先取消或重新发起登录")
	}
	if remote {
		// The browser is on another machine. Never bind a public listener.
		d.browser = &browserFlow{nonce: rand.Text()}
		params := url.Values{"state": {d.browser.nonce}, "callback": {remoteCallback}, "mode": {"redirect"}}
		res := keyReply(200, "")
		res.Body, _ = json.Marshal(object{"url": studio + "/studio/auth/cli?" + params.Encode()})
		return res
	}
	for port := 5959; port <= 5968; port++ {
		ln, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			continue
		}
		b := &browserFlow{listener: ln, proof: rand.Text(), nonce: rand.Text()}
		d.browser = b
		addr := ln.Addr().String()
		server := &http.Server{ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 8 * time.Second, WriteTimeout: 8 * time.Second, MaxHeaderBytes: 8192, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { s.receive(state, b, addr, w, r) })}
		server.SetKeepAlivesEnabled(false)
		go func() { _ = server.Serve(ln) }()
		params := url.Values{"state": {b.nonce}, "callback": {"http://" + addr + "/callback"}}
		res := keyReply(200, "")
		res.Body, _ = json.Marshal(object{"proof": b.proof, "url": studio + "/studio/auth/cli?" + params.Encode()})
		return res
	}
	return keyReply(503, "本机回调端口不可用，请使用 API Key")
}

func (s *service) receive(state string, b *browserFlow, addr string, w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	if r.Host == addr && r.Method == "GET" && r.URL.Path == "/ready" {
		origin, err := url.Parse(r.Header.Get("Origin"))
		if err != nil || (origin.Scheme != "http" && origin.Scheme != "https") || (origin.Hostname() != "localhost" && origin.Hostname() != "127.0.0.1" && origin.Hostname() != "::1") {
			w.WriteHeader(403)
			return
		}
		h.Set("Access-Control-Allow-Origin", origin.String())
		h.Set("Content-Type", "text/plain")
		io.WriteString(w, b.proof)
		return
	}
	if r.Host != addr || r.URL.Path != "/callback" || r.URL.RawQuery != "" || r.Header.Get("Origin") != studio {
		w.WriteHeader(403)
		return
	}
	h.Set("Access-Control-Allow-Origin", studio)
	h.Set("Access-Control-Allow-Headers", "Content-Type")
	h.Set("Access-Control-Allow-Methods", "POST, OPTIONS")
	h.Set("Access-Control-Allow-Private-Network", "true")
	if r.Method == "OPTIONS" {
		w.WriteHeader(204)
		return
	}
	if r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16384))
	if err != nil {
		w.WriteHeader(413)
		return
	}
	var cb struct{ State, APIKey, Error string }
	typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch typ {
	case "application/json":
		if json.Unmarshal(raw, &cb) != nil {
			w.WriteHeader(400)
			return
		}
	case "application/x-www-form-urlencoded":
		values, e := url.ParseQuery(string(raw))
		if e != nil || len(values["state"]) != 1 || len(values["apiKey"]) > 1 {
			w.WriteHeader(400)
			return
		}
		cb.State = values.Get("state")
		cb.APIKey = values.Get("apiKey")
		cb.Error = values.Get("error")
	default:
		w.WriteHeader(415)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.manual[state]
	if d == nil || d.browser != b || d.busy || d.auth != nil || cb.State != b.nonce || b.key != "" || !time.Now().Before(d.until) {
		w.WriteHeader(403)
		return
	}
	if cb.Error != "" {
		d.stopBrowser()
		w.WriteHeader(400)
		return
	}
	if cb.APIKey == "" || len(cb.APIKey) > 4096 || strings.IndexFunc(cb.APIKey, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		w.WriteHeader(400)
		return
	}
	b.key = cb.APIKey
	b.listener.Close()
	if typ == "application/json" {
		h.Set("Content-Type", "application/json")
		io.WriteString(w, `{"success":true}`)
	} else {
		h.Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, "已收到授权，请返回 CPA 接入页完成验证。")
	}
}
