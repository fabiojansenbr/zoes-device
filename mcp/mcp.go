// Package mcp serves tools over MCP's stdio transport: newline-delimited JSON-RPC 2.0.
package mcp

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"sync"

	"github.com/mingo023/zoes-device/tools"
)

const protocolVersion = "2025-06-18"

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type content struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

// Serve answers requests from r on w until r ends. Tool calls run concurrently; responses are written whole.
func Serve(ctx context.Context, r io.Reader, w io.Writer, list []tools.Tool, version string) error {
	byName := map[string]tools.Tool{}
	for _, t := range list {
		byName[t.Name] = t
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	write := func(res response) {
		b, _ := json.Marshal(res)
		mu.Lock()
		defer mu.Unlock()
		w.Write(append(b, '\n'))
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var req request
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			write(response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{Code: -32700, Message: "parse error"}})
			continue
		}
		if req.ID == nil {
			continue
		}
		switch req.Method {
		case "initialize":
			var p struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			json.Unmarshal(req.Params, &p)
			v := p.ProtocolVersion
			if v == "" {
				v = protocolVersion
			}
			write(response{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{
				"protocolVersion": v,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]string{"name": "zoes-device", "version": version},
			}})
		case "ping":
			write(response{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}})
		case "tools/list":
			out := make([]map[string]any, 0, len(list))
			for _, t := range list {
				out = append(out, map[string]any{"name": t.Name, "description": t.Description, "inputSchema": json.RawMessage(t.Schema)})
			}
			write(response{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"tools": out}})
		case "tools/call":
			var p struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}
			json.Unmarshal(req.Params, &p)
			t, ok := byName[p.Name]
			if !ok {
				write(response{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "unknown tool " + p.Name}})
				continue
			}
			if len(p.Arguments) == 0 || string(p.Arguments) == "null" {
				p.Arguments = json.RawMessage("{}")
			}
			wg.Add(1)
			go func(id json.RawMessage) {
				defer wg.Done()
				write(response{JSONRPC: "2.0", ID: id, Result: call(ctx, t, p.Arguments)})
			}(req.ID)
		default:
			write(response{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32601, Message: "no method " + req.Method}})
		}
	}
	wg.Wait()
	return sc.Err()
}

func call(ctx context.Context, t tools.Tool, args json.RawMessage) map[string]any {
	v, err := t.Run(ctx, args)
	if err != nil {
		return map[string]any{"content": []content{{Type: "text", Text: err.Error()}}, "isError": true}
	}
	switch v := v.(type) {
	case tools.Image:
		return map[string]any{"content": []content{{Type: "image", Data: base64.StdEncoding.EncodeToString(v.Data), MimeType: v.MimeType}}}
	case string:
		return map[string]any{"content": []content{{Type: "text", Text: v}}}
	default:
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return map[string]any{"content": []content{{Type: "text", Text: fmt.Sprint(v)}}}
		}
		return map[string]any{"content": []content{{Type: "text", Text: string(b)}}}
	}
}
