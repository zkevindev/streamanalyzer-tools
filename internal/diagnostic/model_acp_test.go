package diagnostic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestACPReportNegotiatesImagesAndKeepsExistingEvidenceContract(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"vision", "text"} {
		t.Run(mode, func(t *testing.T) {
			service, id, report := reportModelFixture(t)
			inputPath := filepath.Join(t.TempDir(), "prompt.json")
			config := ModelConfig{
				Provider: ProviderACP, ACPCommand: executable,
				ACPArgs: strings.Join([]string{"-test.run=^TestACPDiagnosticAgentProcess$", "--", "acp-report-agent", mode, inputPath}, "\n"),
			}
			model, err := config.NewExplainer()
			if err != nil {
				t.Fatal(err)
			}
			service.SetModel(model)
			capabilities, err := config.TestACPConnection(t.Context())
			if err != nil || capabilities.Name != "fixture-agent" || capabilities.Images != (mode == "vision") {
				t.Fatalf("probe did not verify the Agent: %+v, %v", capabilities, err)
			}
			for _, explain := range []func(context.Context, string) (Explanation, error){service.Explain, service.RefreshExplanation} {
				if _, err := explain(t.Context(), id); !errors.Is(err, ErrModelManualOnly) {
					t.Fatalf("normal report route accepted an ACP profile: %v", err)
				}
			}
			if _, err := os.Stat(inputPath); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("probe or ordinary route submitted report data: %v", err)
			}
			report.Manifest.Observation.Origin = "https://offline.example/private-playback-url"
			if err := persistReport(service.runDir(id), report); err != nil {
				t.Fatal(err)
			}
			answer, err := service.ExplainWithLocalAgent(t.Context(), id, true)
			if err != nil || answer.Provider != ProviderACP || answer.Summary == "" || answer.ReportInputEvidence == nil {
				t.Fatalf("manual ACP explanation failed: %+v, %v", answer, err)
			}
			audit := answer.ReportInputEvidence
			if audit.Mode != mode || len(audit.AttemptedImages) != 0 || mode == "text" && audit.FallbackCode != "provider_text_only" || mode == "vision" && len(audit.Images) != MaxModelImages {
				t.Fatalf("ACP image negotiation was not audited accurately: %+v", audit)
			}
			payload, err := os.ReadFile(inputPath)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(payload, []byte("private-playback-url")) || bytes.Contains(payload, []byte("这段历史模型文字不能再作为输入")) {
				t.Fatal("report input leaked raw playback URL or historical model output")
			}
			if got := bytes.Count(payload, []byte(`"type":"image"`)); mode == "text" && got != 0 || mode == "vision" && got != MaxModelImages {
				t.Fatalf("ACP prompt contained %d image blocks", got)
			}
		})
	}
}

func TestACPAutomaticEvidenceAndCaseGates(t *testing.T) {
	var calls atomic.Int32
	model := testExplainer{identity: ModelIdentity{Provider: ProviderACP, Model: "fixture-agent"}, explain: func(context.Context) (string, error) {
		calls.Add(1)
		return "available", nil
	}}
	service, id, _ := automaticServiceFixture(t, model, false)
	service.maybeStartAutomaticInvestigation(id)
	detail := awaitAutomaticService(t, service, id)
	state := detail.Report.AutomaticInvestigation
	if state.State != "partial" || state.ModelState != "not_requested" || state.ReasonCode != "model_manual_only" || detail.Explanation != nil || len(state.Selected) != 1 || state.Selected[0].CaseID == "" {
		t.Fatalf("automatic workflow did not retain media and skip ACP: %+v", state)
	}
	caseID := state.Selected[0].CaseID
	if _, err := service.ExplainStall(t.Context(), id, caseID); !errors.Is(err, ErrModelManualOnly) {
		t.Fatalf("case explanation did not reject ACP: %v", err)
	}
	if _, _, err := service.explainStall(t.Context(), id, caseID); !errors.Is(err, ErrModelManualOnly) || calls.Load() != 0 {
		t.Fatalf("case model acquisition called the local Agent: calls %d, %v", calls.Load(), err)
	}
	var bundle bytes.Buffer
	if err := service.WriteBundle(id, &bundle); err != nil {
		t.Fatal(err)
	}
	if _, err := readBundle(t.TempDir(), bytes.NewReader(bundle.Bytes())); err != nil {
		t.Fatalf("ACP automatic evidence lost bundle compatibility: %v", err)
	}
}

// Executed only when an ACP integration test starts the test binary itself.
func TestACPDiagnosticAgentProcess(t *testing.T) {
	args := flag.Args()
	if len(args) != 3 || args[0] != "acp-report-agent" {
		return
	}
	decoder := json.NewDecoder(os.Stdin)
	encoder := json.NewEncoder(os.Stdout)
	write := func(message map[string]any) {
		message["jsonrpc"] = "2.0"
		if err := encoder.Encode(message); err != nil {
			os.Exit(1)
		}
	}
	for {
		var request struct {
			ID     json.RawMessage
			Method string
			Params json.RawMessage
		}
		if err := decoder.Decode(&request); err != nil {
			os.Exit(0)
		}
		var result any
		switch request.Method {
		case "initialize":
			result = map[string]any{
				"protocolVersion":   1,
				"agentInfo":         map[string]string{"name": "fixture-agent", "version": "1"},
				"agentCapabilities": map[string]any{"promptCapabilities": map[string]bool{"image": args[1] == "vision"}},
				"authMethods":       []any{},
			}
		case "session/new":
			result = map[string]string{"sessionId": "fixture-session"}
		case "session/prompt":
			answer := "OK"
			if !bytes.Contains(request.Params, []byte("connection test")) {
				if err := os.WriteFile(args[2], request.Params, 0o600); err != nil {
					os.Exit(1)
				}
				answer = `{"summary":"已核对整份报告","hypotheses":[]}`
			}
			write(map[string]any{"method": "session/update", "params": map[string]any{
				"sessionId": "fixture-session",
				"update":    map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": answer}},
			}})
			result = map[string]string{"stopReason": "end_turn"}
		default:
			os.Exit(1)
		}
		write(map[string]any{"id": request.ID, "result": result})
	}
}
