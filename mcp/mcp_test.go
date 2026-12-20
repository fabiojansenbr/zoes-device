package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/mingo023/zoes-device/tools"
)

func run(t *testing.T, in string, list []tools.Tool) []map[string]any {
	var out bytes.Buffer
	if err := Serve(context.Background(), strings.NewReader(in), &out, list, "test"); err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		got = append(got, m)
	}
	return got
}

var echo = []tools.Tool{
	{Name: "echo", Schema: `{"type":"object"}`, Run: func(_ context.Context, a json.RawMessage) (any, error) { return string(a), nil }},
	{Name: "fail", Schema: `{"type":"object"}`, Run: func(context.Context, json.RawMessage) (any, error) { return nil, errors.New("nope") }},
	{Name: "picture", Schema: `{"type":"object"}`, Run: func(context.Context, json.RawMessage) (any, error) {
		return tools.Image{Data: []byte{1, 2}, MimeType: "image/jpeg"}, nil
	}},
}

func TestAClientCanInitializeListAndCall(t *testing.T) {
	got := run(t, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"echo","arguments":{"a":1}}}
`, echo)
	if len(got) != 3 {
		t.Fatalf("got %d responses, want 3 (the notification gets none)", len(got))
	}
	byID := map[float64]map[string]any{}
	for _, m := range got {
		byID[m["id"].(float64)] = m
	}
	if v := byID[1]["result"].(map[string]any)["protocolVersion"]; v != "2025-03-26" {
		t.Errorf("version %v", v)
	}
	if n := len(byID[2]["result"].(map[string]any)["tools"].([]any)); n != 3 {
		t.Errorf("%d tools", n)
	}
	text := byID[3]["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"]
	if text != `{"a":1}` {
		t.Errorf("echo %v", text)
	}
}

func TestAFailingToolIsAnErrorResultAndAnImageIsImageContent(t *testing.T) {
	got := run(t, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"fail"}}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"picture"}}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"missing"}}
`, echo)
	byID := map[float64]map[string]any{}
	for _, m := range got {
		byID[m["id"].(float64)] = m
	}
	if r := byID[1]["result"].(map[string]any); r["isError"] != true {
		t.Errorf("fail: %v", r)
	}
	c := byID[2]["result"].(map[string]any)["content"].([]any)[0].(map[string]any)
	if c["type"] != "image" || c["data"] != "AQI=" || c["mimeType"] != "image/jpeg" {
		t.Errorf("picture: %v", c)
	}
	if byID[3]["error"] == nil {
		t.Errorf("missing tool: %v", byID[3])
	}
}
