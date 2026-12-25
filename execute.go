package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	abi "github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	api "github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

const (
	chat      = "openai"
	responses = "openai-response"
	messages  = "claude"
)

func protocol(format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "openai-response", "responses":
		return responses
	case "claude", "anthropic":
		return messages
	}
	return chat
}

func (s *service) execute(c client, r api.ExecutorRequest, streamID string, stream bool) (any, error) {
	k, err := parse(r.StorageJSON)
	if err != nil {
		return nil, err
	}
	if k.Disabled {
		return nil, errors.New("Command Code 凭据已禁用")
	}
	var body map[string]json.RawMessage
	if json.Unmarshal(r.Payload, &body) != nil || body == nil || r.Model == "" {
		return nil, abi.NewError("invalid_request", "invalid request", 400)
	}
	native, err := s.native(c, k, r.Model)
	if err != nil {
		return nil, err
	}
	call, err := prepare(r, body, native, stream)
	if err != nil {
		return nil, err
	}
	req := c.request(gateway+"/provider/v1"+endpoints[call.upstream], k.Key, call.body)
	hdr := req["headers"].(http.Header)
	hdr.Set("CommandCode-Session-Id", session(r))
	if call.upstream == messages {
		hdr.Set("Anthropic-Version", "2023-06-01")
		if beta := r.Headers.Get("Anthropic-Beta"); beta != "" {
			hdr.Set("Anthropic-Beta", beta)
		}
	}
	if !stream {
		var res api.HTTPResponse
		if err = c.call(abi.MethodHostHTTPDo, req, &res); err != nil {
			return nil, err
		}
		if err = upstreamError(res.StatusCode, res.Headers, res.Body); err != nil {
			return nil, err
		}
		if !json.Valid(res.Body) {
			return nil, abi.NewError("invalid_output", "invalid Command Code JSON", 502)
		}
		return api.ExecutorResponse{Payload: call.reply(res.Body), Headers: http.Header{"Content-Type": {"application/json"}}}, nil
	}
	if streamID == "" {
		return nil, errors.New("missing CPA stream ID")
	}
	hdr.Set("Accept", "text/event-stream")
	var res struct {
		Status  int    `json:"status_code"`
		Stream  string `json:"stream_id"`
		Headers http.Header
	}
	if err = c.call(abi.MethodHostHTTPDoStream, req, &res); err != nil {
		return nil, err
	}
	if res.Status < 200 || res.Status >= 300 {
		return nil, upstreamError(res.Status, res.Headers, c.drain(res.Stream))
	}
	if res.Stream == "" {
		return nil, errors.New("missing HTTP stream ID")
	}
	go c.pipe(res.Stream, streamID, call)
	return object{"headers": http.Header{"Content-Type": {"text/event-stream"}, "Cache-Control": {"no-cache"}}}, nil
}

// session returns one stable, opaque ID per conversation, which the Provider API
// requires.
// CPA already derives the conversation from native client headers or content.
func session(r api.ExecutorRequest) string {
	id := r.Headers.Get("CommandCode-Session-Id")
	for _, key := range []string{"canonical_session_id", "execution_session_id", "derived_session_id", "lcp_affinity_session_id"} {
		if id != "" {
			break
		}
		id, _ = r.Metadata[key].(string)
	}
	if id == "" {
		id = rand.Text()
	}
	sum := sha256.Sum256([]byte(r.AuthID + "\x00" + id))
	return fmt.Sprintf("%x", sum[:16])
}

type streamChunk struct {
	Payload []byte
	Done    bool
	Error   string
}

// drain reads a short error body and closes the stream.
func (c client) drain(id string) (data []byte) {
	if id == "" {
		return nil
	}
	read := object{"stream_id": id}
	defer c.call(abi.MethodHostHTTPStreamClose, read, nil)
	for range 8 {
		var chunk streamChunk
		if c.call(abi.MethodHostHTTPStreamRead, read, &chunk) != nil || chunk.Error != "" || len(data)+len(chunk.Payload) > 65536 {
			break
		}
		data = append(data, chunk.Payload...)
		if chunk.Done {
			break
		}
	}
	return data
}

// terminal reports whether an SSE data line ends the response.
func terminal(format string, data []byte) bool {
	if bytes.Equal(data, []byte("[DONE]")) {
		return true
	}
	if format == chat {
		return false
	}
	var event struct{ Type string }
	if json.Unmarshal(data, &event) != nil {
		return false
	}
	switch event.Type {
	case "message_stop":
		return format == messages
	case "response.completed", "response.incomplete", "response.failed":
		return format == responses
	}
	return false
}

// pipe forwards whole SSE lines, because CPA receives arbitrary HTTP chunks.
// Messages clients also need the event lines; the others only read data lines.
func (c client) pipe(src, dst string, call *upstreamCall) {
	format := call.upstream
	read := object{"stream_id": src}
	closeMsg := object{"stream_id": dst, "error": "Command Code stream interrupted"}
	defer c.call(abi.MethodHostStreamClose, closeMsg, nil)
	defer c.call(abi.MethodHostHTTPStreamClose, read, nil)
	emit := func(b []byte) bool {
		return c.call(abi.MethodHostStreamEmit, object{"stream_id": dst, "payload": b}, nil) == nil
	}
	var buf []byte
	for {
		var chunk streamChunk
		if c.call(abi.MethodHostHTTPStreamRead, read, &chunk) != nil || chunk.Error != "" {
			return
		}
		buf = append(buf, chunk.Payload...)
		for len(buf) > 0 {
			i := bytes.IndexByte(buf, '\n') + 1
			if i == 0 {
				if !chunk.Done {
					break
				}
				i = len(buf)
			}
			line := bytes.TrimSpace(buf[:i])
			buf = buf[i:]
			data, ok := bytes.CutPrefix(line, []byte("data:"))
			if !ok {
				if !call.translated() && format == messages && bytes.HasPrefix(line, []byte("event:")) && !emit(append(bytes.Clone(line), '\n')) {
					return
				}
				continue
			}
			for _, frame := range call.frames(line) {
				if !emit(frame) {
					return
				}
			}
			if terminal(format, bytes.TrimSpace(data)) {
				delete(closeMsg, "error")
				return
			}
		}
		if len(buf) > 32<<20 || chunk.Done {
			return
		}
	}
}
