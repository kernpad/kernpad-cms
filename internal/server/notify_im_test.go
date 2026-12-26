package server

import (
	"encoding/json"
	"testing"
)

func TestImPayloadShapes(t *testing.T) {
	var wecom map[string]any
	if err := json.Unmarshal(imPayload("wecom", "hi"), &wecom); err != nil {
		t.Fatal(err)
	}
	if wecom["msgtype"] != "markdown" {
		t.Fatalf("wecom msgtype = %v", wecom["msgtype"])
	}
	var feishu map[string]any
	if err := json.Unmarshal(imPayload("feishu", "hi"), &feishu); err != nil {
		t.Fatal(err)
	}
	if feishu["msg_type"] != "text" {
		t.Fatalf("feishu msg_type = %v", feishu["msg_type"])
	}
	var ding map[string]any
	if err := json.Unmarshal(imPayload("dingtalk", "hi"), &ding); err != nil {
		t.Fatal(err)
	}
	if ding["msgtype"] != "markdown" {
		t.Fatalf("dingtalk msgtype = %v", ding["msgtype"])
	}
}

func TestParseIMChannelsFilters(t *testing.T) {
	raw := `[{"type":"wecom","url":"https://a"},{"type":"bad","url":"https://b"},{"type":"feishu","url":""},{"type":"DINGTALK","url":"https://c"}]`
	got := parseIMChannels(raw)
	if len(got) != 2 {
		t.Fatalf("want 2 valid channels, got %d: %+v", len(got), got)
	}
	if got[1].Type != "dingtalk" {
		t.Fatalf("lowercasing failed: %+v", got[1])
	}
	if parseIMChannels("not json") != nil {
		t.Fatal("invalid json should return nil")
	}
}
