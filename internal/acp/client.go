// Package acp connects to local Agent Client Protocol v1 agents over stdio.
package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	protocolVersion = 1
	maxMessageBytes = 1 << 20
	maxReplyBytes   = 256 << 10
)

var (
	ErrLaunch       = errors.New("无法启动本地 ACP Agent，请检查可执行文件路径和启动参数")
	ErrProtocol     = errors.New("本地 Agent 未完成 ACP v1 通信，请检查启动参数和协议兼容性")
	ErrAuthRequired = errors.New("本地 ACP Agent 需要登录，请先在该 Agent 中完成认证")
	ErrPrompt       = errors.New("本地 ACP Agent 未完成解读，请检查 Agent 状态后重试")
)

type Config struct {
	Command string
	Args    []string
}

type Info struct {
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
	Images  bool   `json:"images"`
}

type Content struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

// Session owns a single local Agent process and ACP conversation. The context
// passed to Open limits its lifetime, and Close releases its process and files.
type Session struct {
	ctx       context.Context
	cancel    context.CancelFunc
	process   *exec.Cmd
	dir       string
	input     io.WriteCloser
	output    io.ReadCloser
	messages  *bufio.Scanner
	encoder   *json.Encoder
	info      Info
	sessionID string
	requestID int
	promptMu  sync.Mutex
	closeOnce sync.Once
}

type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	Result  json.RawMessage `json:"result"`
	Error   *rpcError       `json:"error"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message,omitempty"`
}

func Open(ctx context.Context, config Config) (*Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !filepath.IsAbs(config.Command) {
		return nil, ErrLaunch
	}
	dir, err := os.MkdirTemp("", "streamanalyzer-acp-")
	if err != nil {
		return nil, ErrLaunch
	}
	workingDir, err := filepath.Abs(dir)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, ErrLaunch
	}
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, config.Command, config.Args...)
	cmd.Dir = workingDir
	cmd.Env = agentEnvironment(cmd)
	cmd.WaitDelay = time.Second
	configureProcess(cmd)

	session := &Session{ctx: ctx, cancel: cancel, process: cmd, dir: workingDir}
	if err := session.start(); err != nil {
		session.Close()
		return nil, err
	}
	// Closing the pipes also stops blocked I/O if an inherited descriptor
	// outlives the original Agent process.
	go func() {
		<-ctx.Done()
		session.Close()
	}()
	if err := session.initialize(); err != nil {
		session.Close()
		return nil, err
	}
	return session, nil
}

func (s *Session) start() error {
	var err error
	s.input, err = s.process.StdinPipe()
	if err != nil {
		return ErrLaunch
	}
	s.output, err = s.process.StdoutPipe()
	if err != nil {
		return ErrLaunch
	}
	if err := s.process.Start(); err != nil {
		return s.contextError(ErrLaunch)
	}
	s.messages = bufio.NewScanner(s.output)
	s.messages.Buffer(make([]byte, 32<<10), maxMessageBytes)
	s.encoder = json.NewEncoder(s.input)
	return nil
}

func (s *Session) initialize() error {
	var initialized struct {
		ProtocolVersion int  `json:"protocolVersion"`
		AgentInfo       Info `json:"agentInfo"`
		Capabilities    struct {
			Prompt struct {
				Image bool `json:"image"`
			} `json:"promptCapabilities"`
		} `json:"agentCapabilities"`
	}
	params := map[string]any{
		"protocolVersion":    protocolVersion,
		"clientCapabilities": struct{}{},
		"clientInfo":         map[string]string{"name": "streamanalyzer", "title": "Stream Analyzer", "version": "1.0.0"},
	}
	if err := s.call("initialize", params, &initialized, nil); err != nil {
		return err
	}
	if initialized.ProtocolVersion != protocolVersion {
		return ErrProtocol
	}
	s.info = Info{
		Name:    boundedLabel(initialized.AgentInfo.Name),
		Version: boundedLabel(initialized.AgentInfo.Version),
		Images:  initialized.Capabilities.Prompt.Image,
	}
	var created struct {
		SessionID string `json:"sessionId"`
	}
	params = map[string]any{"cwd": s.dir, "mcpServers": []struct{}{}}
	if err := s.call("session/new", params, &created, nil); err != nil {
		return err
	}
	if strings.TrimSpace(created.SessionID) == "" || len(created.SessionID) > 4096 {
		return ErrProtocol
	}
	s.sessionID = created.SessionID
	return nil
}

func (s *Session) Info() Info { return s.info }

// Prompt waits for a completed turn and returns only that session's Agent text.
func (s *Session) Prompt(parts []Content) (string, error) {
	s.promptMu.Lock()
	defer s.promptMu.Unlock()
	var answer strings.Builder
	var completed struct {
		Reason string `json:"stopReason"`
	}
	params := map[string]any{"sessionId": s.sessionID, "prompt": parts}
	err := s.call("session/prompt", params, &completed, func(raw json.RawMessage) error {
		var event struct {
			SessionID string `json:"sessionId"`
			Update    struct {
				Kind    string  `json:"sessionUpdate"`
				Content Content `json:"content"`
			} `json:"update"`
		}
		if json.Unmarshal(raw, &event) != nil {
			return ErrProtocol
		}
		if event.SessionID == s.sessionID && event.Update.Kind == "agent_message_chunk" && event.Update.Content.Type == "text" {
			if len(event.Update.Content.Text) > maxReplyBytes-answer.Len() {
				return ErrPrompt
			}
			answer.WriteString(event.Update.Content.Text)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if completed.Reason != "end_turn" || strings.TrimSpace(answer.String()) == "" {
		return "", ErrPrompt
	}
	return answer.String(), nil
}

func (s *Session) Close() {
	s.closeOnce.Do(func() {
		s.cancel()
		if s.input != nil {
			_ = s.input.Close()
		}
		if s.output != nil {
			_ = s.output.Close()
		}
		if s.process.Process != nil {
			_ = s.process.Wait()
		}
		_ = os.RemoveAll(s.dir)
	})
}

func (s *Session) call(method string, params, result any, update func(json.RawMessage) error) error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	s.requestID++
	requestID := strconv.Itoa(s.requestID)
	if err := s.encoder.Encode(map[string]any{
		"jsonrpc": "2.0", "id": s.requestID, "method": method, "params": params,
	}); err != nil {
		return s.contextError(ErrProtocol)
	}
	for s.messages.Scan() {
		if err := s.ctx.Err(); err != nil {
			return err
		}
		var msg rpcMessage
		line := s.messages.Bytes()
		if !utf8.Valid(line) || json.Unmarshal(line, &msg) != nil || msg.JSONRPC != "2.0" {
			return ErrProtocol
		}
		if msg.Method != "" {
			if err := s.handleAgentMessage(msg, update); err != nil {
				return err
			}
			continue
		}
		if string(msg.ID) != requestID {
			return ErrProtocol
		}
		if msg.Error != nil {
			if msg.Error.Code == -32000 {
				return ErrAuthRequired
			}
			if method == "session/prompt" {
				return ErrPrompt
			}
			return ErrProtocol
		}
		if json.Unmarshal(msg.Result, result) != nil {
			return ErrProtocol
		}
		return nil
	}
	return s.contextError(ErrProtocol)
}

func (s *Session) handleAgentMessage(msg rpcMessage, update func(json.RawMessage) error) error {
	if len(msg.ID) == 0 {
		if msg.Method == "session/update" && update != nil {
			return update(msg.Params)
		}
		return nil
	}
	response := map[string]any{"jsonrpc": "2.0", "id": msg.ID}
	if msg.Method == "session/request_permission" {
		response["result"] = map[string]any{"outcome": map[string]string{"outcome": "cancelled"}}
	} else {
		response["error"] = rpcError{Code: -32601, Message: "Method not found"}
	}
	if err := s.encoder.Encode(response); err != nil {
		return s.contextError(ErrProtocol)
	}
	return nil
}

func (s *Session) contextError(fallback error) error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	return fallback
}

func boundedLabel(value string) string {
	var label strings.Builder
	for _, char := range value {
		if unicode.IsControl(char) {
			continue
		}
		if label.Len()+utf8.RuneLen(char) > 128 {
			break
		}
		label.WriteRune(char)
	}
	return strings.TrimSpace(label.String())
}
