package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSessionPrompt(t *testing.T) {
	t.Setenv("STREAMANALYZER_MODEL_API_KEY", "private-fixture-key")
	session := openTestSession(t, "complete")
	if got, want := session.Info(), (Info{Name: "Test Agent", Version: "1.2.3", Images: true}); got != want {
		t.Fatalf("Agent info = %+v, want %+v", got, want)
	}
	result, err := session.Prompt([]Content{
		{Type: "text", Text: "Analyze fixture"},
		{Type: "image", Data: "AQID", MimeType: "image/jpeg"},
	})
	if err != nil || result != "only Agent text" {
		t.Fatalf("Prompt = %q, %v", result, err)
	}
	dir := session.dir
	session.Close()
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("session directory remained after Close: %v", err)
	}
}

func TestSessionRejectsUnusableAgents(t *testing.T) {
	for _, tc := range []struct {
		name string
		want error
	}{
		{"wrong-version", ErrProtocol},
		{"auth-required", ErrAuthRequired},
		{"no-rpc", ErrProtocol},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			agent, err := Open(ctx, helperConfig(t, tc.name))
			if agent != nil {
				agent.Close()
				t.Fatal("created a session for an unusable Agent")
			}
			if !errors.Is(err, tc.want) || strings.Contains(err.Error(), "private-fixture") {
				t.Fatalf("error = %v, want %v without details from the Agent", err, tc.want)
			}
		})
	}
	if session, err := Open(t.Context(), Config{Command: "agent"}); session != nil || !errors.Is(err, ErrLaunch) {
		t.Fatalf("Open accepted a non-absolute executable: %v", err)
	}
}

func TestSessionRejectsIncompleteReplies(t *testing.T) {
	for _, mode := range []string{"truncated", "too-long"} {
		t.Run(mode, func(t *testing.T) {
			session := openTestSession(t, mode)
			result, err := session.Prompt([]Content{{Type: "text", Text: "Analyze fixture"}})
			if !errors.Is(err, ErrPrompt) || result != "" {
				t.Fatalf("Prompt returned a partial reply: %q, %v", result, err)
			}
		})
	}
}

func TestSessionCancellationUnblocksIO(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	session, err := Open(ctx, helperConfig(t, "blocked"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(session.Close)
	finished := make(chan error, 1)
	go func() {
		_, err := session.Prompt([]Content{{Type: "text", Text: "Analyze fixture"}})
		finished <- err
	}()
	// Wait for the helper's marker so cancellation exercises a blocked read.
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(session.dir, "prompt-started")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the Agent did not start processing the prompt")
		}
	}
	cancel()
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Prompt error = %v, want context.Canceled", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the Agent response did not unblock after cancellation")
	}
}

func openTestSession(t *testing.T, mode string) *Session {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	session, err := Open(ctx, helperConfig(t, mode))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(session.Close)
	return session
}

func helperConfig(t *testing.T, mode string) Config {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return Config{Command: executable, Args: []string{"-test.run=^TestAgentProcess$", "--", mode}}
}

func TestAgentProcess(t *testing.T) {
	if len(os.Args) != 4 || os.Args[1] != "-test.run=^TestAgentProcess$" || os.Args[2] != "--" {
		return
	}
	if err := modelAgent(os.Args[3]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

func modelAgent(mode string) error {
	if mode == "no-rpc" {
		fmt.Fprintln(os.Stderr, "private-fixture-stderr")
		fmt.Println("not JSON-RPC")
		return nil
	}
	if os.Getenv("STREAMANALYZER_MODEL_API_KEY") != "" {
		return errors.New("the subprocess received a Stream Analyzer credential")
	}
	decoder, encoder := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	request := func(method string) (rpcMessage, error) {
		var msg rpcMessage
		if err := decoder.Decode(&msg); err != nil {
			return msg, err
		}
		if msg.JSONRPC != "2.0" || msg.Method != method || len(msg.ID) == 0 {
			return msg, fmt.Errorf("expected %s request", method)
		}
		return msg, nil
	}
	reply := func(id json.RawMessage, result any) error {
		return encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	}
	initialize, err := request("initialize")
	if err != nil {
		return err
	}
	var initParams struct {
		Version      int                        `json:"protocolVersion"`
		Capabilities map[string]json.RawMessage `json:"clientCapabilities"`
	}
	if json.Unmarshal(initialize.Params, &initParams) != nil || initParams.Version != 1 || len(initParams.Capabilities) != 0 {
		return errors.New("invalid initialization or unexpected client capabilities")
	}
	version := 1
	if mode == "wrong-version" {
		version = 2
	}
	if err := reply(initialize.ID, map[string]any{
		"protocolVersion": version, "agentInfo": map[string]string{"name": "Test Agent\u0007", "version": "1.2.3"},
		"agentCapabilities": map[string]any{"promptCapabilities": map[string]bool{"image": true}},
	}); err != nil || version != 1 {
		return err
	}
	create, err := request("session/new")
	if err != nil {
		return err
	}
	var createParams struct {
		Dir        string          `json:"cwd"`
		MCPServers json.RawMessage `json:"mcpServers"`
	}
	if json.Unmarshal(create.Params, &createParams) != nil || !filepath.IsAbs(createParams.Dir) || string(createParams.MCPServers) != "[]" {
		return errors.New("invalid session parameters")
	}
	actual, err := os.Stat(".")
	if err != nil {
		return err
	}
	claimed, err := os.Stat(createParams.Dir)
	if err != nil || !os.SameFile(actual, claimed) {
		return errors.New("session directory differs from process directory")
	}
	entries, err := os.ReadDir(".")
	if err != nil || len(entries) != 0 {
		return errors.New("session directory must initially be empty")
	}
	if mode == "auth-required" {
		return encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": create.ID, "error": rpcError{Code: -32000, Message: "private-fixture-error"}})
	}
	if err := reply(create.ID, map[string]string{"sessionId": "primary"}); err != nil {
		return err
	}
	prompt, err := request("session/prompt")
	if err != nil {
		return err
	}
	var promptParams struct {
		ID     string    `json:"sessionId"`
		Prompt []Content `json:"prompt"`
	}
	if json.Unmarshal(prompt.Params, &promptParams) != nil || promptParams.ID != "primary" || len(promptParams.Prompt) == 0 {
		return errors.New("invalid prompt parameters")
	}
	if mode == "blocked" {
		if err := os.WriteFile("prompt-started", nil, 0o600); err != nil {
			return err
		}
		var next any
		return decoder.Decode(&next)
	}
	if mode == "complete" {
		if len(promptParams.Prompt) != 2 || promptParams.Prompt[1].MimeType != "image/jpeg" || promptParams.Prompt[1].Data != "AQID" {
			return errors.New("prompt did not preserve the supplied image")
		}
		if err := requestClientTool(decoder, encoder); err != nil {
			return err
		}
	}
	update := func(session, kind, text string) error {
		return encoder.Encode(map[string]any{
			"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
				"sessionId": session, "update": map[string]any{"sessionUpdate": kind, "content": Content{Type: "text", Text: text}},
			},
		})
	}
	if mode == "too-long" {
		return update("primary", "agent_message_chunk", strings.Repeat("a", maxReplyBytes+1))
	}
	for _, part := range [][3]string{
		{"other", "agent_message_chunk", "different session"},
		{"primary", "agent_thought_chunk", "private reasoning"},
		{"primary", "agent_message_chunk", "only "},
		{"primary", "agent_message_chunk", "Agent text"},
	} {
		if err := update(part[0], part[1], part[2]); err != nil {
			return err
		}
	}
	reason := "end_turn"
	if mode == "truncated" {
		reason = "max_tokens"
	}
	return reply(prompt.ID, map[string]string{"stopReason": reason})
}

func requestClientTool(decoder *json.Decoder, encoder *json.Encoder) error {
	if err := encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": "permission", "method": "session/request_permission"}); err != nil {
		return err
	}
	var permission rpcMessage
	if err := decoder.Decode(&permission); err != nil {
		return err
	}
	if string(permission.ID) != `"permission"` || string(permission.Result) != `{"outcome":{"outcome":"cancelled"}}` {
		return errors.New("expected the client to cancel permissions")
	}
	if err := encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "fs/write_text_file"}); err != nil {
		return err
	}
	var result rpcMessage
	if err := decoder.Decode(&result); err != nil {
		return err
	}
	if string(result.ID) != "3" || result.Error == nil || result.Error.Code != -32601 {
		return errors.New("expected client file operations to be unsupported")
	}
	return nil
}
