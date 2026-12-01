package desktop

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"streamanalyzer/internal/acp"
	"streamanalyzer/internal/diagnostic"
)

type localACPAgent struct {
	Name    string `json:"name"`
	Command string `json:"command"`
	Args    string `json:"args"`
}

type localACPDiscovery struct {
	Agents       []localACPAgent `json:"agents"`
	NeedsAdapter []string        `json:"needs_adapter,omitempty"`
}

func discoverInstalledACPAgents() localACPDiscovery {
	var zedAgentsDir string
	if runtime.GOOS == "darwin" {
		if configDir, err := os.UserConfigDir(); err == nil {
			zedAgentsDir = filepath.Join(configDir, "Zed", "external_agents")
		}
	}
	return discoverACPAgents(acp.ExecutableDirs(), zedAgentsDir)
}

// Discovery only checks launchers already installed on disk. The connection
// test is responsible for checking the selected launcher's protocol and login.
func discoverACPAgents(directories []string, zedAgentsDir string) localACPDiscovery {
	presets := []struct {
		name         string
		launchers    []string
		args         string
		plainName    string
		plainCommand string
	}{
		{name: "Codex", launchers: []string{"codex-acp"}, plainName: "Codex", plainCommand: "codex"},
		{name: "Claude Agent", launchers: []string{"claude-agent-acp", "claude-code-acp"}, plainName: "Claude Code", plainCommand: "claude"},
		{name: "Gemini CLI", launchers: []string{"gemini"}, args: "--acp"},
		{name: "OpenCode", launchers: []string{"opencode"}, args: "acp"},
	}
	result := localACPDiscovery{Agents: make([]localACPAgent, 0, len(presets))}
	for _, preset := range presets {
		command := findLocalExecutable(directories, preset.launchers, true)
		if command == "" && preset.plainCommand != "" && filepath.IsAbs(zedAgentsDir) {
			for _, launcher := range preset.launchers {
				bins := acp.VersionedBinDirs(filepath.Join(zedAgentsDir, launcher), filepath.Join("node_modules", ".bin"))
				command = findLocalExecutable(bins, []string{launcher}, true)
				if command != "" {
					break
				}
			}
		}
		if command != "" {
			result.Agents = append(result.Agents, localACPAgent{Name: preset.name, Command: command, Args: preset.args})
		} else if preset.plainCommand != "" && findLocalExecutable(directories, []string{preset.plainCommand}, false) != "" {
			result.NeedsAdapter = append(result.NeedsAdapter, preset.plainName)
		}
	}
	return result
}

func findLocalExecutable(directories, names []string, nativeOnly bool) string {
	for _, dir := range directories {
		if !filepath.IsAbs(dir) {
			continue
		}
		for _, name := range names {
			if nativeOnly && runtime.GOOS == "windows" {
				name += ".exe"
			}
			if command, err := exec.LookPath(filepath.Join(dir, name)); err == nil && filepath.IsAbs(command) {
				return command
			}
		}
	}
	return ""
}

func (result localACPDiscovery) defaultAgent() (localACPAgent, error) {
	switch len(result.Agents) {
	case 0:
		if len(result.NeedsAdapter) > 0 {
			return localACPAgent{}, fmt.Errorf("%w: 找到了 %s，请先安装对应的 ACP 适配器，或选择其他启动程序", diagnostic.ErrInvalid, strings.Join(result.NeedsAdapter, "、"))
		}
		return localACPAgent{}, fmt.Errorf("%w: 未找到可用的 ACP Agent，请安装兼容的 Agent 或选择启动程序", diagnostic.ErrInvalid)
	case 1:
		return result.Agents[0], nil
	default:
		return localACPAgent{}, fmt.Errorf("%w: 检测到多个 ACP Agent，请先选择要使用的 Agent", diagnostic.ErrInvalid)
	}
}
