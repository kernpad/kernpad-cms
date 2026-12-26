package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChat(t *testing.T) {
	var gotAuth, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["model"] != "test-model" {
			t.Errorf("model = %v", body["model"])
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"content": "  hello  "}}},
		})
	}))
	defer srv.Close()

	c := Client{BaseURL: srv.URL + "/v1", APIKey: "k", Model: "test-model", MaxTokens: 100, Temperature: 0.5}
	out, err := c.Chat(context.Background(), "sys", "user")
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if out != "hello" {
		t.Fatalf("out = %q", out)
	}
	if gotAuth != "Bearer k" {
		t.Fatalf("auth = %q", gotAuth)
	}
	if gotPath != "/v1/chat/completions" {
		t.Fatalf("path = %q", gotPath)
	}
}

func TestChatErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"bad key"}}`))
	}))
	defer srv.Close()
	c := Client{BaseURL: srv.URL, Model: "m"}
	_, err := c.Chat(context.Background(), "s", "u")
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("err = %v", err)
	}
}

func TestPrompts(t *testing.T) {
	for _, a := range []Action{ActionSummary, ActionTitles, ActionContinue, ActionPolish, ActionSEODesc} {
		sys, user, err := Prompts(a, "标题", "正文")
		if err != nil || sys == "" || !strings.Contains(user, "正文") {
			t.Fatalf("%s: sys=%q err=%v", a, sys, err)
		}
	}
	if _, _, err := Prompts("nope", "", ""); err == nil {
		t.Fatal("expected error for unknown action")
	}
}

func TestBuiltinPromptsAreComplete(t *testing.T) {
	seenID := map[string]bool{}
	seenScene := map[Action]bool{}
	for _, p := range BuiltinPrompts {
		if p.ID == "" || p.Name == "" || p.Scene == "" {
			t.Fatalf("incomplete builtin prompt: %+v", p)
		}
		if seenID[p.ID] || seenScene[p.Scene] {
			t.Fatalf("duplicate builtin prompt id/scene: %+v", p)
		}
		seenID[p.ID] = true
		seenScene[p.Scene] = true
		// Every builtin prompt must state its role, the task, the format
		// constraints and the "output only" rule, and must use placeholders in
		// the user prompt so the handler can fill in the request.
		for _, want := range []string{"任务：", "输出要求：", "只输出"} {
			if !strings.Contains(p.SystemPrompt, want) {
				t.Fatalf("%s system prompt is missing %q", p.ID, want)
			}
		}
		for _, want := range []string{"{{title}}", "{{content}}"} {
			if !strings.Contains(p.UserPrompt, want) {
				t.Fatalf("%s user prompt is missing %q", p.ID, want)
			}
		}
	}
	for _, a := range []Action{ActionSummary, ActionTitles, ActionContinue, ActionPolish, ActionSEODesc} {
		if !seenScene[a] {
			t.Fatalf("action %s has no builtin prompt", a)
		}
	}
}

func TestPromptsFillPlaceholders(t *testing.T) {
	sys, user, err := Prompts(ActionSummary, "我的标题", "我的正文")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(user, "我的标题") || !strings.Contains(user, "我的正文") {
		t.Fatalf("placeholders were not filled: %q", user)
	}
	for _, leftover := range []string{"{{title}}", "{{content}}", "{{action}}"} {
		if strings.Contains(sys+user, leftover) {
			t.Fatalf("unfilled placeholder %q remains", leftover)
		}
	}
}
