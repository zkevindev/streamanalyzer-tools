package diagnostic

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"streamanalyzer/internal/acp"
)

// Negotiation happens before sending a prompt, so the report must not record
// these images as attempted inputs.
var errACPTextOnly = errors.New("local Agent did not advertise image input")

type acpExplainer struct {
	config     acp.Config
	identity   ModelIdentity
	imageInput string
}

func newACPExplainer(config ModelConfig) (*acpExplainer, error) {
	if !filepath.IsAbs(config.ACPCommand) || strings.ContainsRune(config.ACPCommand+config.ACPArgs, 0) {
		return nil, fmt.Errorf("%w: 请填写本地 ACP Agent 的可执行文件绝对路径及有效参数", ErrInvalid)
	}
	return &acpExplainer{
		config:   acp.Config{Command: config.ACPCommand, Args: acpArguments(config.ACPArgs)},
		identity: ModelIdentity{Provider: ProviderACP, Model: config.Model}, imageInput: config.ImageInput,
	}, nil
}

func acpArguments(input string) []string {
	var args []string
	for _, arg := range strings.Split(strings.ReplaceAll(input, "\r\n", "\n"), "\n") {
		if arg != "" {
			args = append(args, arg)
		}
	}
	return args
}

func (p *acpExplainer) Identity() ModelIdentity { return p.identity }
func (p *acpExplainer) ImageInputMode() string  { return p.imageInput }

func (p *acpExplainer) Explain(ctx context.Context, report Report) (Explanation, error) {
	return p.ExplainWithImages(ctx, report, nil)
}

func (p *acpExplainer) ExplainWithImages(ctx context.Context, report Report, images []ModelImage) (Explanation, error) {
	input, err := modelInputWithImages(report, images)
	if err != nil {
		return Explanation{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	session, err := acp.Open(ctx, p.config)
	if err != nil {
		return Explanation{}, &acpModelError{err}
	}
	defer session.Close()
	if len(images) > 0 && !session.Info().Images {
		return Explanation{}, errACPTextOnly
	}
	content := []acp.Content{{Type: "text", Text: explanationPrompt + "仅使用本次提供的证据直接作答，不执行命令、读取本地文件或调用工具。"}, {Type: "text", Text: string(input)}}
	for _, image := range images {
		content = append(content, acp.Content{Type: "text", Text: modelImageLabel(image)},
			acp.Content{Type: "image", Data: modelImageBase64(image), MimeType: "image/jpeg"})
	}
	answer, err := session.Prompt(content)
	if err != nil {
		return Explanation{}, &acpModelError{err}
	}
	return parseModelExplanation(p.identity, answer, report)
}

// TestACPConnection verifies that the Agent can answer a text prompt and
// returns its advertised capabilities without sending diagnostic data.
func (c ModelConfig) TestACPConnection(ctx context.Context) (acp.Info, error) {
	model, err := c.NewExplainer()
	if err != nil {
		return acp.Info{}, err
	}
	local, ok := model.(*acpExplainer)
	if !ok {
		return acp.Info{}, fmt.Errorf("%w: 请选择本地 ACP Agent", ErrInvalid)
	}
	return local.probe(ctx)
}

func (p *acpExplainer) testConnection(ctx context.Context) error {
	_, err := p.probe(ctx)
	return err
}

func (p *acpExplainer) probe(ctx context.Context) (acp.Info, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	session, err := acp.Open(ctx, p.config)
	if err != nil {
		return acp.Info{}, &acpModelError{err}
	}
	defer session.Close()
	answer, err := session.Prompt([]acp.Content{{Type: "text", Text: "This is a connection test. Reply with exactly OK without using tools."}})
	if err != nil {
		return acp.Info{}, &acpModelError{err}
	}
	if !strings.EqualFold(strings.TrimSpace(answer), "OK") {
		return acp.Info{}, &acpModelError{acp.ErrPrompt}
	}
	return session.Info(), nil
}

type acpModelError struct{ cause error }

func (e *acpModelError) Error() string   { return ErrProvider.Error() + ": " + e.message() }
func (e *acpModelError) Unwrap() []error { return []error{ErrProvider, e.cause} }

func (e *acpModelError) message() string {
	switch {
	case errors.Is(e.cause, context.DeadlineExceeded):
		return "本地 Agent 响应超时，请检查其登录状态后重试"
	case errors.Is(e.cause, context.Canceled):
		return "本地 Agent 请求已取消"
	case errors.Is(e.cause, acp.ErrAuthRequired):
		return "本地 Agent 需要登录，请在 Agent 自身的客户端完成登录后重试"
	case errors.Is(e.cause, acp.ErrLaunch):
		return "无法启动本地 Agent，请检查可执行文件及参数"
	case errors.Is(e.cause, acp.ErrProtocol):
		return "本地 Agent 未完成 ACP v1 握手或会话，请检查启动命令是否启用了 ACP"
	default:
		return "本地 Agent 未返回可用回复，请检查 Agent 状态后重试"
	}
}
