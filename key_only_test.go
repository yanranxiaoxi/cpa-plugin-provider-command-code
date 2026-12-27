package main

import (
	"encoding/json"
	api "github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
	"strings"
	"testing"
)

func TestKeyOnly(t *testing.T) {
	s := newService(nil)
	defer s.Close()
	l, err := s.startKey()
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"start", "remote", "finish", "cancel", "complete", ""} {
		key := "demo"
		if action == "" {
			key = "http://127.0.0.1:5959/callback"
		}
		body, _ := json.Marshal(object{"state": l.State, "action": action, "key": key})
		res := s.manage(client{}, api.ManagementRequest{Method: "POST", Path: "/" + provider + "/connect", Body: body})
		if res.StatusCode != 400 {
			t.Fatal(action, res.StatusCode)
		}
	}
	if s.pollKey(l.State).Status != api.AuthLoginStatusPending {
		t.Fatal("failed request consumed pending login")
	}
	for _, text := range []string{"5959", "studio/auth/cli", "浏览器授权登录", "回调链接授权"} {
		if strings.Contains(string(connectPage), text) {
			t.Fatal(text)
		}
	}
}
