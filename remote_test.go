package main

import (
	"encoding/json"
	api "github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestRemoteCallback(t *testing.T) {
	f := newFake(t, "individual-goat", reply{})
	s := newService(f.call)
	defer s.Close()
	l, err := s.startKey()
	if err != nil {
		t.Fatal(err)
	}
	step := func(action, nonce, key string, status int) string {
		t.Helper()
		body, _ := json.Marshal(object{"state": l.State, "action": action, "nonce": nonce, "key": key})
		r := s.manage(client{host: f.call}, api.ManagementRequest{Method: "POST", Path: "/" + provider + "/connect", Body: body})
		if r.StatusCode != status || strings.Contains(string(r.Body), "fixture-key") {
			t.Fatalf("%s: %d", action, r.StatusCode)
		}
		if action != "remote" || status != 200 {
			return ""
		}
		var res struct{ URL string }
		if json.Unmarshal(r.Body, &res) != nil {
			t.Fatal("response")
		}
		u, e := url.Parse(res.URL)
		if e != nil || u.Scheme != "https" || u.Host != "commandcode.ai" || u.Query().Get("callback") != remoteCallback || u.Query().Get("mode") != "redirect" || u.Query().Get("state") == "" || s.manual[l.State].browser.listener != nil {
			t.Fatal("invalid remote flow")
		}
		return u.Query().Get("state")
	}
	old := step("remote", "", "", 200)
	step("cancel", "", "", 200)
	nonce := step("remote", "", "", 200)
	step("finish", "", "", 409)
	step("complete", old, "fixture-key", 409)
	step("complete", nonce, "", 400)
	step("complete", nonce, "fixture-key", 200)
	step("complete", nonce, "fixture-key", 409)
	if s.pollKey(l.State).Status != api.AuthLoginStatusSuccess {
		t.Fatal("login failed")
	}
	l, err = s.startKey()
	if err != nil {
		t.Fatal(err)
	}
	nonce = step("remote", "", "", 200)
	s.manual[l.State].until = time.Now().Add(-time.Second)
	step("complete", nonce, "fixture-key", 409)
}
