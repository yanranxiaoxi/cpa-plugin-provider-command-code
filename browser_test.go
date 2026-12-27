package main

import (
	"encoding/json"
	api "github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestBrowserFlow(t *testing.T) {
	for _, form := range []bool{true, false} {
		f := newFake(t, "individual-goat", reply{})
		s := newService(f.call)
		defer s.Close()
		l, err := s.startKey()
		if err != nil {
			t.Fatal(err)
		}
		action := func(act string, want int) api.ManagementResponse {
			body, _ := json.Marshal(object{"state": l.State, "action": act})
			r := s.manage(client{host: f.call}, api.ManagementRequest{Method: "POST", Path: "/" + provider + "/connect", Body: body})
			if r.StatusCode != want || strings.Contains(string(r.Body), "fixture-key") {
				t.Fatalf("action %s status %d", act, r.StatusCode)
			}
			return r
		}
		action("start", 200)
		action("cancel", 200)
		action("finish", 409)
		var data struct{ URL, Proof string }
		if err := json.Unmarshal(action("start", 200).Body, &data); err != nil {
			t.Fatal(err)
		}
		dest, err := url.Parse(data.URL)
		if err != nil || dest.Host != "commandcode.ai" || dest.Scheme != "https" {
			t.Fatal("authorization destination")
		}
		cb := dest.Query().Get("callback")
		nonce := dest.Query().Get("state")
		if !strings.HasPrefix(cb, "http://127.0.0.1:") || nonce == l.State || nonce == "" {
			t.Fatal("unsafe callback")
		}
		for _, origin := range []string{"https://bad.example", "http://localhost:8317"} {
			req, _ := http.NewRequest("GET", strings.TrimSuffix(cb, "/callback")+"/ready", nil)
			req.Header.Set("Origin", origin)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if origin == "https://bad.example" {
				if resp.StatusCode != 403 {
					t.Fatal("foreign origin accepted")
				}
			} else if data.Proof == "" || string(b) != data.Proof || data.Proof == nonce {
				t.Fatal("invalid loopback proof")
			}
		}
		action("start", 409)
		action("finish", 202)
		post := func(origin, state string, want int) {
			typ := "application/json"
			b, _ := json.Marshal(object{"state": state, "apiKey": "fixture-key"})
			if form {
				typ = "application/x-www-form-urlencoded"
				b = []byte(url.Values{"state": {state}, "apiKey": {"fixture-key"}}.Encode())
			}
			req, _ := http.NewRequest("POST", cb, strings.NewReader(string(b)))
			req.Header.Set("Origin", origin)
			req.Header.Set("Content-Type", typ)
			res, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != want {
				t.Fatal(res.StatusCode)
			}
		}
		post("https://bad.example", nonce, 403)
		post(studio, "bad", 403)
		post(studio, nonce, 200)
		if s.pollKey(l.State).Status != api.AuthLoginStatusPending {
			t.Fatal("unverified key")
		}
		action("finish", 200)
		action("finish", 409)
		p := s.pollKey(l.State)
		if p.Status != api.AuthLoginStatusSuccess || p.Auth.Metadata["email"] != "mock@example.org" {
			t.Fatal("not saved")
		}
		if s.pollKey(l.State).Status != api.AuthLoginStatusError {
			t.Fatal("replayed")
		}
	}
}
