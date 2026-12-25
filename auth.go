package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	api "github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

type credential struct {
	Note          string `json:"note,omitempty"`
	Type          string `json:"type"`
	AuthKind      string `json:"auth_kind,omitempty"`
	OAuthProvider string `json:"oauth_provider,omitempty"`
	Key           string `json:"api_key"`
	Email         string `json:"email,omitempty"`
	Org           string `json:"org_id,omitempty"`
	Disabled      bool   `json:"disabled,omitempty"`
	Prefix        string `json:"prefix,omitempty"`
	Proxy         string `json:"proxy_url,omitempty"`
}

func parse(raw []byte) (credential, error) {
	var k credential
	if json.Unmarshal(raw, &k) != nil || k.Type != provider || (k.OAuthProvider != "" && k.OAuthProvider != provider) || k.Key == "" || len(k.Key) > 4096 || strings.IndexFunc(k.Key, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return credential{}, errors.New("无效的 Command Code 认证文件")
	}
	return k, nil
}

func (k credential) auth(raw []byte, name string) api.AuthData {
	sum := sha256.Sum256([]byte("key:" + k.Key))
	id := fmt.Sprintf("%s-%x", provider, sum[:10])
	if name == "" {
		name = id + ".json"
	}
	meta := object{"note": k.Note, "auth_kind": "oauth", "oauth_provider": provider}
	if k.Email != "" {
		meta["email"] = k.Email
	}
	return api.AuthData{
		ID: id, FileName: name, Provider: provider, Label: cmp.Or(k.Email, display+" · "+id[len(id)-6:]),
		Prefix: k.Prefix, ProxyURL: k.Proxy, Disabled: k.Disabled, StorageJSON: raw,
		Metadata: meta, Attributes: map[string]string{"auth_provider": provider}, NextRefreshAfter: time.Now().Add(24 * time.Hour),
	}
}

// identify checks a key and refuses the Go plan, whose terms only allow
// Command Code's own clients. The Provider API answers it with a 403.
func (c client) identify(k *credential) error {
	var who struct {
		User struct{ Email string }
		Org  struct{ ID string }
	}
	if err := c.get(*k, "/v1/whoami", &who); err != nil {
		return err
	}
	k.Email, k.Org = who.User.Email, who.Org.ID
	// The subscription may be briefly unreadable. A Go key is then still
	// refused by the Provider API itself.
	if sub, err := c.subscription(*k); err == nil && sub.goPlan() {
		return errGoPlan
	}
	return nil
}
