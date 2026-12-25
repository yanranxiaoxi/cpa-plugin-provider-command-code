package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	abi "github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	api "github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

type reply struct {
	code   int
	body   string
	header http.Header
}

// fakeHost answers HTTP callbacks from a route function and records streams.
type fakeHost struct {
	mu     sync.Mutex
	route  func(api.HTTPRequest) reply
	seen   []api.HTTPRequest
	chunks []string
	out    []string
	closed chan string
}

func (f *fakeHost) call(method string, raw []byte) ([]byte, error) {
	var in struct {
		api.HTTPRequest
		Payload []byte `json:"payload"`
		Error   string `json:"error"`
	}
	_ = json.Unmarshal(raw, &in)
	f.mu.Lock()
	defer f.mu.Unlock()
	ok := func(v any) ([]byte, error) { return json.Marshal(object{"ok": true, "result": v}) }
	switch method {
	case abi.MethodHostHTTPDo:
		f.seen = append(f.seen, in.HTTPRequest)
		r := f.route(in.HTTPRequest)
		return ok(api.HTTPResponse{StatusCode: r.code, Headers: r.header, Body: []byte(r.body)})
	case abi.MethodHostHTTPDoStream:
		f.seen = append(f.seen, in.HTTPRequest)
		r := f.route(in.HTTPRequest)
		if r.code != 200 {
			f.chunks = []string{r.body}
		}
		return ok(object{"status_code": r.code, "stream_id": "http", "headers": r.header})
	case abi.MethodHostHTTPStreamRead:
		if len(f.chunks) == 0 {
			return ok(object{"done": true})
		}
		b := []byte(f.chunks[0])
		f.chunks = f.chunks[1:]
		return ok(object{"payload": b, "done": len(f.chunks) == 0})
	case abi.MethodHostStreamEmit:
		f.out = append(f.out, string(in.Payload))
	case abi.MethodHostStreamClose:
		f.closed <- in.Error
	}
	return ok(object{})
}

const modelsJSON = `{"data":[
{"id":"claude-x","name":"Claude X","context_length":1000,"supported_endpoints":["/messages"]},
{"id":"open-x","context_length":2000,"supported_endpoints":["/chat/completions","/responses"]},
{"id":"chat-x","supported_endpoints":["/chat/completions"]},
{"id":"decide","supported_endpoints":["/systemone"]}]}`

const metaJSON = `{"commandcode":{"models":{"claude-x":{"description":"d","reasoning":true,"tool_call":true,"reasoning_options":[{"type":"toggle"},{"type":"effort","values":["low",null,"max"]}],"modalities":{"input":["text","image","pdf"]},"limit":{"output":99}},"open-x":{"reasoning":false},"gone":{}}},"anthropic":{"models":{"claude-new":{"reasoning":true,"reasoning_options":[{"type":"effort","values":["high"]}]},"claude-x":{}}}}`

const creditsJSON = `{"credits":{"monthlyCredits":42.5,"purchasedCredits":3,"freeCredits":0},"windowLimits":{"fiveHour":{"used":5,"cap":20,"resetAt":32472144000000},"weekly":{"used":60,"cap":50,"resetAt":"2999-01-03T00:00:00.000Z"}}}`

func planJSON(id string) string {
	return `{"success":true,"data":{"planId":"` + id + `","status":"active","currentPeriodEnd":"2999-02-01T00:00:00Z"}}`
}

func keyCred() []byte { return []byte(`{"type":"command-code","api_key":"fixture-key","note":"n"}`) }

func newFake(t *testing.T, plan string, infer reply) *fakeHost {
	return &fakeHost{closed: make(chan string, 1), route: func(r api.HTTPRequest) reply {
		if r.URL == metadataURL {
			if r.Headers.Get("Authorization") != "" {
				t.Error("credential sent to the public catalog")
			}
			return reply{code: 200, body: metaJSON}
		}
		if r.Headers.Get("Authorization") != "Bearer fixture-key" {
			t.Error("missing credential")
		}
		switch path := strings.TrimPrefix(r.URL, gateway); path {
		case "/provider/v1/models":
			return reply{code: 200, body: modelsJSON}
		case "/v1/whoami":
			return reply{code: 200, body: `{"user":{"email":"mock@example.org"},"org":{"id":"org 1"}}`}
		case "/v1/billing/subscriptions", "/v1/billing/subscriptions?orgId=org+1":
			return reply{code: 200, body: planJSON(plan)}
		case "/v1/billing/credits":
			return reply{code: 200, body: creditsJSON}
		}
		return infer
	}}
}

func TestModels(t *testing.T) {
	f := newFake(t, "individual-goat", reply{})
	s := newService(f.call)
	k, _ := parse(keyCred())
	out, err := s.catalog(client{host: f.call}, k, true)
	if err != nil || len(out.Models) != 3 {
		t.Fatalf("%v %+v", err, out.Models)
	}
	a, b, u := out.Models[0], out.Models[1], out.Models[2]
	if a.ContextLength != 1000 || a.OutputTokenLimit != 99 || strings.Join(a.SupportedInputModalities, ",") != "text,image" || strings.Join(a.Thinking.Levels, ",") != "low,max" || !a.Thinking.ZeroAllowed || a.UserDefined {
		t.Fatalf("%+v %+v", a, a.Thinking)
	}
	if b.Thinking != nil || b.UserDefined || !u.UserDefined {
		t.Fatal("undescribed models must keep reasoning settings")
	}
}

func TestQuota(t *testing.T) {
	f := newFake(t, "individual-goat", reply{})
	k, _ := parse(keyCred())
	out, err := client{host: f.call}.quota(k)
	if err != nil || len(out.Groups) != 1 || len(out.Summary) != 3 {
		t.Fatalf("%v %+v", err, out)
	}
	b := out.Groups[0].Buckets
	if b[0].RemainingFraction != 0.75 || b[0].ResetTime != "2999-01-01T00:00:00Z" || b[1].RemainingFraction != 0 || b[1].ResetTime != "2999-01-03T00:00:00Z" {
		t.Fatalf("%+v", b)
	}
	if out.Subscription.Plan != "Command Code GOAT" || out.Summary[0].Value != 42.5 || !strings.Contains(out.Summary[0].Label, "2999-02-01") {
		t.Fatalf("%+v %+v", out.Subscription, out.Summary)
	}
}

func TestPlans(t *testing.T) {
	for id, want := range map[string]string{"individual-go": "Go", "individual_go_v1": "Go", "individual-goat": "GOAT", "individual-goat-v1": "GOAT", "individual-pro-v1": "Pro", "individual-provider": "Provider", "individual-ultra": "Max 20×", "teams-pro": "Team Pro", "future": "future", "": "按量付费"} {
		if s := (subscription{Plan: id}); s.name() != want || s.goPlan() != (want == "Go") {
			t.Fatal(id, s.name(), s.goPlan())
		}
	}
}

func connect(t *testing.T, plan string) (int, *service, string) {
	f := newFake(t, plan, reply{})
	s := newService(f.call)
	l, err := s.startKey()
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(object{"state": l.State, "key": "fixture-key"})
	res := s.manage(client{host: f.call}, api.ManagementRequest{Method: "POST", Path: "/" + provider + "/connect", Body: body})
	if strings.Contains(string(res.Body), "fixture-key") {
		t.Fatal("key disclosed")
	}
	return res.StatusCode, s, l.State
}

func TestConnect(t *testing.T) {
	if code, s, state := connect(t, "individual-go-v1"); code != 422 || s.pollKey(state).Status != api.AuthLoginStatusPending {
		t.Fatal("Go plan accepted", code)
	}
	code, s, state := connect(t, "individual-goat")
	p := s.pollKey(state)
	if code != 200 || p.Status != api.AuthLoginStatusSuccess || p.Auth.Metadata["email"] != "mock@example.org" {
		t.Fatal(code, p.Status)
	}
	if k, err := parse(p.Auth.StorageJSON); err != nil || k.Org != "org 1" || k.auth(p.Auth.StorageJSON, "").ID != p.Auth.ID {
		t.Fatal("credential changed after saving")
	}
}

const claudeReply = `{"id":"m","type":"message","role":"assistant","model":"claude-x","content":[{"type":"text","text":"hello"}],"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":2}}`
const chatReply = `{"id":"c","object":"chat.completion","model":"chat-x","choices":[{"index":0,"message":{"role":"assistant","content":"hello"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`

func TestEndpointSelection(t *testing.T) {
	const chatBody = `{"messages":[{"role":"user","content":"hi"}]}`
	const claudeBody = `{"max_tokens":9,"messages":[{"role":"user","content":"hi"}]}`
	const respBody = `{"input":"hi"}`
	for _, tc := range []struct{ model, format, body, path, reply, want string }{
		{"open-x", "openai", chatBody, "/chat/completions", chatReply, `"object":"chat.completion"`},
		{"open-x", "openai-response", respBody, "/responses", `{"object":"response"}`, `"object":"response"`},
		{"claude-x", "claude", claudeBody, "/messages", claudeReply, `"type":"message"`},
		{"claude-x", "openai", chatBody, "/messages", claudeReply, `"chat.completion"`},
		{"claude-x", "openai-response", respBody, "/messages", claudeReply, `"object":"response"`},
		{"chat-x", "claude", claudeBody, "/chat/completions", chatReply, `"type":"message"`},
		{"chat-x", "openai-response", respBody, "/chat/completions", chatReply, `"object":"response"`},
	} {
		f := newFake(t, "", reply{code: 200, body: tc.reply})
		req := api.ExecutorRequest{StorageJSON: keyCred(), Model: tc.model, Format: tc.format, Payload: []byte(tc.body), Metadata: object{"canonical_session_id": "conversation"}}
		v, err := newService(f.call).execute(client{host: f.call}, req, "", false)
		if err != nil {
			t.Fatal(tc, err)
		}
		got := f.seen[len(f.seen)-1]
		var sent struct {
			Model    string
			Stream   *bool
			Messages []any
		}
		if json.Unmarshal(got.Body, &sent) != nil || got.URL != gateway+"/provider/v1"+tc.path || sent.Model != tc.model || sent.Stream == nil || *sent.Stream || (tc.path != "/responses" && len(sent.Messages) == 0) {
			t.Fatal(tc.model, tc.format, got.URL, string(got.Body))
		}
		if id := got.Headers.Get("CommandCode-Session-Id"); id != session(req) || strings.Contains(id, "conversation") {
			t.Fatal("session", id)
		}
		out := strings.ReplaceAll(string(v.(api.ExecutorResponse).Payload), " ", "")
		if !strings.Contains(out, tc.want) || (tc.reply != `{"object":"response"}` && !strings.Contains(out, "hello")) {
			t.Fatal(tc.model, tc.format, out)
		}
	}
}

func TestStreamTranslation(t *testing.T) {
	claude := []string{
		"event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m\",\"model\":\"claude-x\",\"role\":\"assistant\",\"content\":[],\"usage\":{\"input_tokens\":3,\"output_tokens\":0}}}\n\n",
		"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\nevent: content_block_delta\nda",
		"ta: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"hello\"}}\n\nevent: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n",
		"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":2}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n",
	}
	chatSSE := []string{"data: {\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"model\":\"chat-x\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"hello\"}}]}\n\n",
		"data: {\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"model\":\"chat-x\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":2,\"total_tokens\":5}}\n\ndata: [DONE]\n\n"}
	for _, tc := range []struct {
		model, format, body string
		chunks              []string
		want                []string
	}{
		{"claude-x", "claude", `{"messages":[]}`, claude, []string{"event: message_start\n", "hello", "message_stop"}},
		{"claude-x", "openai", `{"messages":[{"role":"user","content":"hi"}]}`, claude, []string{"data: {", "chat.completion.chunk", "hello", `"finish_reason":"stop"`}},
		{"claude-x", "openai-response", `{"input":"hi"}`, claude, []string{"response.output_text.delta", "hello", "response.completed"}},
		{"chat-x", "claude", `{"max_tokens":9,"messages":[{"role":"user","content":"hi"}]}`, chatSSE, []string{"event: message_start", "hello", "message_stop"}},
		{"chat-x", "openai-response", `{"input":"hi"}`, chatSSE, []string{"response.output_text.delta", "hello", "response.completed"}},
	} {
		f := newFake(t, "", reply{code: 200})
		f.chunks = append([]string(nil), tc.chunks...)
		req := api.ExecutorRequest{StorageJSON: keyCred(), Model: tc.model, Format: tc.format, Payload: []byte(tc.body)}
		if _, err := newService(f.call).execute(client{host: f.call}, req, "out", true); err != nil {
			t.Fatal(err)
		}
		if msg := <-f.closed; msg != "" {
			t.Fatal(tc.model, tc.format, msg)
		}
		out := strings.Join(f.out, "")
		for _, w := range tc.want {
			if !strings.Contains(out, w) {
				t.Fatalf("%s %s: missing %q in %s", tc.model, tc.format, w, out)
			}
		}
		if strings.Contains(out, "data: data:") || strings.Count(out, "hello") == 0 {
			t.Fatal("bad framing", out)
		}
	}
}

func TestInterruptedStream(t *testing.T) {
	f := newFake(t, "", reply{code: 200})
	f.chunks = []string{"data: {\"type\":\"message_delta\"}\n\n"}
	req := api.ExecutorRequest{StorageJSON: keyCred(), Model: "claude-x", Format: "claude", Payload: []byte(`{}`)}
	if _, err := newService(f.call).execute(client{host: f.call}, req, "out", true); err != nil {
		t.Fatal(err)
	}
	if <-f.closed == "" {
		t.Fatal("truncated stream reported as complete")
	}
}

func TestUpstreamErrors(t *testing.T) {
	for _, tc := range []struct {
		code       int
		body, want string
		status     int
		wait       bool
	}{
		{429, `{"error":{"message":"x","rateLimit":{"window":"weekly","reset":32472144000}}}`, "credential_quota", 429, true},
		{429, `{"error":{"message":"You've reached your 5-hour usage limit. Resets at 2999-01-01T00:00:00Z"}}`, "credential_quota", 429, true},
		{429, `{"error":{"message":"x","rateLimit":{"window":"daily","model":"m","reset":32472144000}}}`, "command_code_http", 429, true},
		{429, `{"error":{"message":"upstream busy","type":"rate_limit_error"}}`, "command_code_http", 429, false},
		{403, `{"error":{"message":"no","code":"upgrade_required"}}`, "request_scoped", 403, false},
		{403, `{"error":{"message":"no","code":"model_region_unavailable"}}`, "request_scoped", 400, false},
		{403, `{"error":{"message":"no"}}`, "command_code_http", 403, false},
		{401, `{"type":"error","error":{"type":"authentication_error","message":"bad key"}}`, "command_code_http", 401, false},
		{502, `not json`, "command_code_http", 502, false},
	} {
		e, ok := upstreamError(tc.code, http.Header{}, []byte(tc.body)).(*abi.Error)
		if !ok || e.Code != tc.want || e.HTTPStatus != tc.status || (e.RetryAfterSeconds > 0) != tc.wait {
			t.Fatalf("%s: %+v", tc.body, e)
		}
	}
	if upstreamError(200, nil, nil) != nil {
		t.Fatal("success reported as an error")
	}
}

func TestClaudeThinking(t *testing.T) {
	for _, tc := range []struct {
		format, body string
		adaptive     bool
		want, absent string
	}{
		{"openai", `{"messages":[{"role":"user","content":"hi"}],"reasoning_effort":"max"}`, true, `"output_config":{"effort":"max"}`, "budget_tokens"},
		{"openai-response", `{"input":"hi","reasoning":{"effort":"low"}}`, true, `"thinking":{"type":"adaptive"}`, "budget_tokens"},
		{"openai", `{"messages":[{"role":"user","content":"hi"}],"reasoning_effort":"low"}`, false, "budget_tokens", "adaptive"},
		{"openai", `{"messages":[{"role":"user","content":"hi"}]}`, true, "max_tokens", "adaptive"},
	} {
		var body map[string]json.RawMessage
		_ = json.Unmarshal([]byte(tc.body), &body)
		call, err := prepare(api.ExecutorRequest{Model: "claude-x", Format: tc.format}, body, route{[]string{messages}, tc.adaptive}, false)
		if err != nil || !strings.Contains(string(call.body), tc.want) || strings.Contains(string(call.body), tc.absent) {
			t.Fatalf("%v %s", err, call.body)
		}
	}
	f := newFake(t, "", reply{})
	s := newService(f.call)
	m := s.metadata(client{host: f.call})
	if m["claude-new"].thinking().Levels[0] != "high" || m["claude-x"].Description != "d" {
		t.Fatal("Anthropic metadata must only fill gaps")
	}
}
