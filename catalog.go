package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	abi "github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	api "github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

const metadataURL = "https://models.dev/api.json"

var errGoPlan = abi.NewError("request_scoped", "Command Code Go 套餐只能在官方客户端中使用，不支持 API。请升级到 GOAT 及以上套餐，或使用按量付费的 API Key。", 403)

func (c client) get(k credential, path string, out any) error {
	var r api.HTTPResponse
	if err := c.call(abi.MethodHostHTTPDo, c.request(gateway+path, k.Key, nil), &r); err != nil {
		return err
	}
	if err := status(r.StatusCode, r.Headers, r.Body); err != nil {
		return err
	}
	if json.Unmarshal(r.Body, out) != nil {
		return errors.New("Command Code 响应格式异常")
	}
	return nil
}

type listedModel struct {
	ID, Name  string
	Created   int64
	Context   int64    `json:"context_length"`
	Endpoints []string `json:"supported_endpoints"`
}

// formats lists the protocols a model answers natively, in catalog order.
func (m listedModel) formats() []string {
	var out []string
	for _, e := range m.Endpoints {
		if f := map[string]string{"/chat/completions": chat, "/responses": responses, "/messages": messages}[e]; f != "" && !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	return out
}

// modelMeta is the public models.dev description of a Command Code model.
type modelMeta struct {
	Description string
	Reasoning   bool
	Tools       bool `json:"tool_call"`
	Options     []struct {
		Type     string
		Values   []*string
		Min, Max int
	} `json:"reasoning_options"`
	Modalities struct{ Input []string }
	Limit      struct{ Input, Output int64 }
}

func (m modelMeta) thinking() *api.ThinkingSupport {
	if !m.Reasoning {
		return nil
	}
	t := &api.ThinkingSupport{}
	budget := 0
	for _, o := range m.Options {
		switch o.Type {
		case "toggle":
			t.ZeroAllowed = true
		case "budget_tokens":
			t.Min, budget = max(0, o.Min), max(0, o.Max)
		case "effort":
			for _, v := range o.Values {
				if v == nil || *v == "none" {
					t.ZeroAllowed = true
				} else if *v != "" && !slices.Contains(t.Levels, *v) {
					t.Levels = append(t.Levels, *v)
				}
			}
		}
	}
	if len(t.Levels) == 0 {
		t.Max = budget
	} else {
		t.Min = 0
	}
	return t
}

// metadata is optional: it only describes models the live catalog returns.
func (s *service) metadata(c client) map[string]modelMeta {
	s.metaMu.Lock()
	defer s.metaMu.Unlock()
	if time.Now().Before(s.metaUntil) {
		return s.meta
	}
	s.metaUntil = time.Now().Add(10 * time.Minute)
	var r api.HTTPResponse
	var doc struct {
		CommandCode struct{ Models map[string]modelMeta } `json:"commandcode"`
		Anthropic   struct{ Models map[string]modelMeta }
	}
	if c.call(abi.MethodHostHTTPDo, c.request(metadataURL, "", nil), &r) == nil && r.StatusCode == 200 &&
		json.Unmarshal(r.Body, &doc) == nil && len(doc.CommandCode.Models) > 0 {
		s.meta = doc.CommandCode.Models
		// Claude models keep Anthropic's IDs and often appear there first.
		for id, m := range doc.Anthropic.Models {
			if _, ok := s.meta[id]; !ok {
				s.meta[id] = m
			}
		}
		s.metaUntil = time.Now().Add(12 * time.Hour)
	}
	return s.meta
}

func (s *service) models(c client, k credential) (api.ModelResponse, map[string]route, error) {
	out := api.ModelResponse{Provider: provider, Models: []api.ModelInfo{}}
	var catalog struct{ Data []listedModel }
	if err := c.get(k, "/provider/v1/models", &catalog); err != nil {
		return out, nil, err
	}
	meta := s.metadata(c)
	native := map[string]route{}
	for _, m := range catalog.Data {
		formats := m.formats()
		if m.ID == "" || len(formats) == 0 || native[m.ID].formats != nil {
			continue
		}
		d, known := meta[m.ID]
		thinking := d.thinking()
		native[m.ID] = route{formats: formats, adaptive: !known || (thinking != nil && len(thinking.Levels) > 0)}
		inputs := d.Modalities.Input
		if len(inputs) == 0 {
			inputs = []string{"text"}
		}
		// The Provider API takes text and images only.
		inputs = slices.DeleteFunc(slices.Clone(inputs), func(v string) bool { return v != "text" && v != "image" })
		info := api.ModelInfo{
			ID: m.ID, Name: m.ID, DisplayName: cmp.Or(m.Name, m.ID), Description: d.Description,
			Object: "model", Type: provider, Created: m.Created, OwnedBy: provider,
			ContextLength: max(0, m.Context), InputTokenLimit: max(0, d.Limit.Input),
			MaxCompletionTokens: max(0, d.Limit.Output), OutputTokenLimit: max(0, d.Limit.Output),
			SupportedGenerationMethods: []string{"chat", "responses", "messages"},
			SupportedInputModalities:   inputs, SupportedOutputModalities: []string{"text"},
			Thinking: thinking,
			// CPA drops reasoning settings of models it believes cannot
			// reason. Leave those of undescribed models to Command Code.
			UserDefined: !known,
		}
		if d.Tools {
			info.SupportedParameters = []string{"tools"}
		}
		out.Models = append(out.Models, info)
	}
	if len(out.Models) == 0 {
		return out, nil, errors.New("Command Code 未返回可用的对话模型")
	}
	return out, native, nil
}

type subscription struct {
	Plan   string `json:"planId"`
	Status string
	End    flexTime `json:"currentPeriodEnd"`
}

func (s subscription) id() string {
	if s.Status == "canceled" || s.Status == "incomplete_expired" {
		return ""
	}
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s.Plan)), "_", "-")
}

// goPlan must not match "individual-goat".
func (s subscription) goPlan() bool {
	return s.id() == "individual-go" || strings.HasPrefix(s.id(), "individual-go-")
}

func (s subscription) name() string {
	id := s.id()
	if id == "" {
		return "按量付费"
	}
	for _, p := range [][2]string{{"individual-goat", "GOAT"}, {"individual-provider", "Provider"}, {"individual-pro", "Pro"}, {"individual-max", "Max 10×"}, {"individual-ultra", "Max 20×"}, {"teams-pro", "Team Pro"}} {
		if id == p[0] || strings.HasPrefix(id, p[0]+"-") {
			return p[1]
		}
	}
	if s.goPlan() {
		return "Go"
	}
	return s.Plan
}

// flexTime accepts RFC 3339 text and Unix seconds or milliseconds.
type flexTime struct{ time.Time }

func (t *flexTime) UnmarshalJSON(b []byte) error {
	var text string
	var n float64
	if json.Unmarshal(b, &text) == nil {
		t.Time, _ = time.Parse(time.RFC3339, text)
	} else if json.Unmarshal(b, &n) == nil && n > 0 {
		if n < 1e12 {
			n *= 1000
		}
		t.Time = time.UnixMilli(int64(n))
	}
	return nil
}

func (k credential) scoped(path string) string {
	if k.Org != "" {
		path += "?orgId=" + url.QueryEscape(k.Org)
	}
	return path
}

func (c client) subscription(k credential) (subscription, error) {
	var out struct {
		Success *bool
		Data    *subscription
	}
	if err := c.get(k, k.scoped("/v1/billing/subscriptions"), &out); err != nil {
		return subscription{}, err
	}
	if out.Success != nil && !*out.Success {
		return subscription{}, errors.New("Command Code 未返回套餐信息")
	}
	if out.Data == nil {
		return subscription{}, nil
	}
	return *out.Data, nil
}

type usageWindow struct {
	Used, Cap *float64
	Reset     flexTime `json:"resetAt"`
}

func (c client) quota(k credential) (api.QuotaFetchResponse, error) {
	var out api.QuotaFetchResponse
	if k.Disabled {
		return out, errors.New("Command Code 凭据已禁用")
	}
	var data struct {
		Credits struct {
			Monthly   *float64 `json:"monthlyCredits"`
			Purchased *float64 `json:"purchasedCredits"`
			Free      *float64 `json:"freeCredits"`
		}
		Windows struct{ FiveHour, Weekly *usageWindow } `json:"windowLimits"`
	}
	if err := c.get(k, k.scoped("/v1/billing/credits"), &data); err != nil {
		return out, err
	}
	group := api.QuotaGroup{DisplayName: "套餐共享额度"}
	for _, w := range []struct {
		window, label string
		data          *usageWindow
	}{{"5h", "5 小时", data.Windows.FiveHour}, {"weekly", "每周", data.Windows.Weekly}} {
		if w.data == nil || w.data.Used == nil || w.data.Cap == nil || *w.data.Cap <= 0 {
			continue
		}
		left := min(*w.data.Cap, max(0, *w.data.Cap-*w.data.Used))
		b := api.QuotaBucket{Window: w.window, RemainingFraction: left / *w.data.Cap, Description: w.label + " · 剩余 " + amount(left) + " / " + amount(*w.data.Cap)}
		if !w.data.Reset.IsZero() {
			b.ResetTime = w.data.Reset.UTC().Format(time.RFC3339)
		}
		group.Buckets = append(group.Buckets, b)
	}
	if len(group.Buckets) > 0 {
		out.Groups = []api.QuotaGroup{group}
	}
	plan := display
	monthly := "本月套餐剩余"
	if sub, err := c.subscription(k); err == nil {
		plan = display + " " + sub.name()
		if !sub.End.IsZero() {
			monthly += " · 重置 " + sub.End.UTC().Format(time.RFC3339)
		}
	}
	out.Subscription = &api.QuotaSubscription{Plan: plan, TierName: plan, TierID: provider}
	for _, m := range []struct {
		key, label string
		value      *float64
	}{{"monthly", monthly, data.Credits.Monthly}, {"purchased", "已购余额", data.Credits.Purchased}, {"free", "赠送余额", data.Credits.Free}} {
		if m.value != nil {
			out.Summary = append(out.Summary, api.QuotaMetric{Key: m.key, Label: m.label, Value: max(0, *m.value), Format: "currency", Currency: "USD"})
		}
	}
	if len(out.Groups) == 0 && len(out.Summary) == 0 {
		return out, errors.New("Command Code 未返回可用的额度信息")
	}
	return out, nil
}

func amount(v float64) string { return fmt.Sprintf("$%.2f", v) }

var resetText = regexp.MustCompile(`(?i)resets at (\d{4}-\d{2}-\d{2}T[\d:.]+Z)`)

// upstreamError separates the account's rolling windows from limits of a
// single model, and requests the account cannot fix from credential faults.
func upstreamError(code int, h http.Header, body []byte) error {
	err := status(code, h, body)
	var reply struct {
		Error struct {
			Code, Message string
			RateLimit     struct {
				Window string
				Reset  float64
			} `json:"rateLimit"`
		}
	}
	_ = json.Unmarshal(body, &reply)
	e := reply.Error
	lower := strings.ToLower(e.Message)
	switch code {
	case http.StatusForbidden:
		if e.Code == "upgrade_required" || strings.Contains(lower, "go plan can only be used") {
			return errGoPlan
		}
		// These name the model or the content, not the account.
		if e.Code == "model_region_unavailable" || e.Code == "content_policy_refused" || e.Code == "upstream_refused" {
			return abi.NewError("request_scoped", err.Error(), 400)
		}
	case http.StatusTooManyRequests:
		window := e.RateLimit.Window == "fiveHour" || e.RateLimit.Window == "weekly"
		if e.RateLimit.Window == "" {
			window = strings.Contains(lower, "5-hour usage limit") || strings.Contains(lower, "weekly usage limit") || strings.Contains(lower, "usage limit for your plan")
		}
		var until time.Time
		if e.RateLimit.Reset > 0 {
			until = time.Unix(int64(e.RateLimit.Reset), 0)
		} else if m := resetText.FindStringSubmatch(e.Message); m != nil {
			until, _ = time.Parse(time.RFC3339, m[1])
		}
		q, _ := err.(*abi.Error)
		if window {
			q = abi.NewError("credential_quota", "Command Code 套餐窗口额度已用尽", 429)
			q.Retryable = true
		}
		if d := time.Until(until); d > 0 {
			q.RetryAfterSeconds = max(q.RetryAfterSeconds, int(math.Ceil(d.Seconds())))
		}
		return q
	}
	return err
}
