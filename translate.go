package main

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"

	abi "github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	api "github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
	translator "github.com/router-for-me/CLIProxyAPI/v8/sdk/translator"
	_ "github.com/router-for-me/CLIProxyAPI/v8/sdk/translator/builtin"
)

var endpoints = map[string]string{chat: "/chat/completions", responses: "/responses", messages: "/messages"}

// route is how a model is reached: the protocols it answers without
// translation, and whether its Messages API takes effort levels.
type route struct {
	formats  []string
	adaptive bool
}

// upstreamCall is one request in the protocol its model answers. Most models
// lack at least one endpoint (Claude only has /messages), so CPA's own
// translators bridge the difference.
type upstreamCall struct {
	client, upstream string
	model            string
	original, body   []byte
	state            any
}

func prepare(r api.ExecutorRequest, body map[string]json.RawMessage, native route, stream bool) (*upstreamCall, error) {
	call := &upstreamCall{client: protocol(r.Format), model: r.Model}
	body["model"], _ = json.Marshal(r.Model)
	body["stream"], _ = json.Marshal(stream)
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	call.original, call.body = raw, raw
	if slices.Contains(native.formats, call.client) {
		call.upstream = call.client
		return call, nil
	}
	from := translator.Format(call.client)
	for _, format := range native.formats {
		to := translator.Format(format)
		if !translator.HasRequestTransformer(from, to) || !translator.HasResponseTransformer(from, to) {
			continue
		}
		out := translator.TranslateRequestEnvelope(context.Background(), from, to, translator.RequestEnvelope{Format: from, Model: r.Model, Stream: stream, Body: raw})
		if out.Err != nil {
			return nil, abi.NewError("request_scoped", out.Err.Error(), 400)
		}
		var doc map[string]json.RawMessage
		if json.Unmarshal(out.Body, &doc) != nil || doc == nil {
			return nil, abi.NewError("request_scoped", "无法转换为该模型支持的协议", 400)
		}
		doc["model"], doc["stream"] = body["model"], body["stream"]
		if format == messages && native.adaptive {
			adaptThinking(doc, body)
		}
		if call.body, err = json.Marshal(doc); err != nil {
			return nil, err
		}
		call.upstream = format
		return call, nil
	}
	return nil, abi.NewError("request_scoped", "该模型不支持当前请求协议", 400)
}

// adaptThinking restores the client's effort level. CPA's translators only know
// CPA's own models and otherwise send a token budget, which current Claude
// models reject.
func adaptThinking(doc, body map[string]json.RawMessage) {
	var effort string
	var nested struct{ Effort string }
	_ = json.Unmarshal(body["reasoning_effort"], &effort)
	if effort == "" && json.Unmarshal(body["reasoning"], &nested) == nil {
		effort = nested.Effort
	}
	switch effort {
	case "", "none":
		return
	case "auto":
		delete(doc, "output_config")
	default:
		doc["output_config"], _ = json.Marshal(object{"effort": effort})
	}
	doc["thinking"] = json.RawMessage(`{"type":"adaptive"}`)
}

func (u *upstreamCall) translated() bool { return u.client != u.upstream }

func (u *upstreamCall) reply(body []byte) []byte {
	if !u.translated() {
		return body
	}
	return translator.TranslateNonStream(context.Background(), translator.Format(u.upstream), translator.Format(u.client), u.model, u.original, u.body, body, &u.state)
}

// frames turns one upstream data line into complete client SSE frames.
func (u *upstreamCall) frames(line []byte) [][]byte {
	if !u.translated() {
		return [][]byte{append(bytes.Clone(line), '\n', '\n')}
	}
	var out [][]byte
	for _, f := range translator.TranslateStream(context.Background(), translator.Format(u.upstream), translator.Format(u.client), u.model, u.original, u.body, line, &u.state) {
		f = bytes.TrimSpace(f)
		if len(f) == 0 {
			continue
		}
		// The chat translators return bare JSON.
		if f[0] == '{' || bytes.Equal(f, []byte("[DONE]")) {
			f = append([]byte("data: "), f...)
		}
		out = append(out, append(bytes.Clone(f), '\n', '\n'))
	}
	return out
}
