package agent

import (
	"cmp"
	"os"
	"path/filepath"
	"runtime"
	"slices"
)

// Machine is the computer the agents run on: the person's home folder, the variables that move some
// configs out of it, and the programs that are installed.
type Machine struct {
	Home string
	Env  func(string) string
	// Binary is what an agent runs to reach the app.
	Binary string
	// has answers for the programs; nil looks for them.
	has func(program) bool
}

// ThisMachine is the computer the app runs on.
func ThisMachine() (Machine, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Machine{}, err
	}
	binary, err := hostBinary()
	return Machine{Home: home, Env: os.Getenv, Binary: binary}, err
}

// roaming and local are where Windows apps keep their data.
func (m Machine) roaming() string {
	return cmp.Or(m.Env("APPDATA"), filepath.Join(m.Home, "AppData", "Roaming"))
}

func (m Machine) local() string {
	return cmp.Or(m.Env("LOCALAPPDATA"), filepath.Join(m.Home, "AppData", "Local"))
}

// known is an agent the app can connect to by itself.
type known struct {
	id, name string
	configs  []config
	section  string
	edit     editor
	entry    func(command string, args []any) map[string]any
}

// config is a file an agent reads. It is used when one of its programs is installed and has been
// started at least once, which is when the folder appears.
type config struct {
	folder, path string
	programs     []program
}

// in is a config file that stands in the agent's own folder.
func in(folder, file string, programs ...program) config {
	return config{folder: folder, path: filepath.Join(folder, file), programs: programs}
}

// plainEntry is the form most agents share.
func plainEntry(command string, args []any) map[string]any {
	return map[string]any{"command": command, "args": args}
}

// agents is every agent the app knows, in the order the window lists them.
func (m Machine) agents() []known {
	home := func(parts ...string) string { return filepath.Join(append([]string{m.Home}, parts...)...) }
	xdg := cmp.Or(m.Env("XDG_CONFIG_HOME"), home(".config"))
	// support is where desktop apps keep their settings.
	support, zed := xdg, filepath.Join(xdg, "zed")
	switch runtime.GOOS {
	case "windows":
		support = m.roaming()
		zed = filepath.Join(support, "Zed")
	case "darwin":
		support = home("Library", "Application Support")
		zed = home(".config", "zed")
	}
	openCode := in(filepath.Join(xdg, "opencode"), "opencode.json", program{command: "opencode", app: "OpenCode", link: "opencode"})
	if commented := openCode.path + "c"; isFile(commented) {
		openCode.path = commented
	}

	return []known{
		{
			id: "claude", name: "Claude", configs: m.claude(support),
			section: "mcpServers", edit: editClaude, entry: plainEntry,
		},
		{
			id: "codex", name: "Codex",
			configs: []config{in(cmp.Or(m.Env("CODEX_HOME"), home(".codex")), "config.toml",
				program{command: "codex", app: "Codex", store: "OpenAI.Codex_", link: "codex"})},
			section: "mcp_servers", edit: editTOML, entry: plainEntry,
		},
		{
			id: "cursor", name: "Cursor",
			configs: []config{in(home(".cursor"), "mcp.json", program{command: "cursor", app: "Cursor", link: "cursor"})},
			section: "mcpServers", edit: editJSON, entry: plainEntry,
		},
		{
			id: "vscode", name: "VS Code",
			configs: []config{in(filepath.Join(support, "Code", "User"), "mcp.json",
				program{command: "code", app: "Visual Studio Code", link: "vscode"}, program{app: "Microsoft Visual Studio Code"})},
			section: "servers", edit: editJSON,
			entry: func(command string, args []any) map[string]any {
				return map[string]any{"type": "stdio", "command": command, "args": args}
			},
		},
		{
			id: "windsurf", name: "Windsurf",
			configs: []config{in(home(".codeium", "windsurf"), "mcp_config.json",
				program{command: "windsurf", app: "Windsurf", link: "windsurf"})},
			section: "mcpServers", edit: editJSON, entry: plainEntry,
		},
		{
			id: "zed", name: "Zed",
			configs: []config{in(zed, "settings.json", program{command: "zed", app: "Zed", link: "zed"}, program{command: "zeditor"})},
			section: "context_servers", edit: editJSON, entry: plainEntry,
		},
		{
			id: "gemini-cli", name: "Gemini CLI",
			configs: []config{in(home(".gemini"), "settings.json", program{command: "gemini"})},
			section: "mcpServers", edit: editJSON, entry: plainEntry,
		},
		{
			id: "copilot-cli", name: "Copilot CLI",
			configs: []config{in(home(".copilot"), "mcp-config.json", program{command: "copilot"})},
			section: "mcpServers", edit: editJSON,
			entry: func(command string, args []any) map[string]any {
				return map[string]any{"type": "local", "command": command, "args": args, "tools": []any{"*"}}
			},
		},
		{
			id: "opencode", name: "OpenCode", configs: []config{openCode},
			section: "mcp", edit: editJSON,
			entry: func(command string, args []any) map[string]any {
				return map[string]any{"type": "local", "command": append([]any{command}, args...)}
			},
		},
		{
			id: "qwen-code", name: "Qwen Code",
			configs: []config{in(home(".qwen"), "settings.json", program{command: "qwen"})},
			section: "mcpServers", edit: editJSON, entry: plainEntry,
		},
		{
			id: "kiro", name: "Kiro",
			configs: []config{{
				folder: home(".kiro"), path: home(".kiro", "settings", "mcp.json"),
				programs: []program{{command: "kiro", app: "Kiro", link: "kiro"}},
			}},
			section: "mcpServers", edit: editJSON, entry: plainEntry,
		},
	}
}

// claude is one agent with two configs: chats in the desktop app read its own, Claude Code reads the
// other, both in a terminal and inside the desktop app.
func (m Machine) claude(support string) []config {
	const file = "claude_desktop_config.json"
	desktop := program{command: "claude-desktop", app: "Claude", store: "Claude_", link: "claude"}
	code := config{
		folder: filepath.Join(m.Home, ".claude"), path: filepath.Join(m.Home, ".claude.json"),
		programs: []program{{command: "claude"}, desktop},
	}
	if moved := m.Env("CLAUDE_CONFIG_DIR"); moved != "" {
		code = in(moved, ".claude.json", code.programs...)
	}
	configs := []config{code, in(filepath.Join(support, "Claude"), file, desktop)}
	if runtime.GOOS == "windows" {
		// The Store package has a private copy of the roaming folder.
		packaged, _ := filepath.Glob(filepath.Join(m.local(), "Packages", "Claude_*", "LocalCache", "Roaming", "Claude"))
		for _, folder := range packaged {
			configs = append(configs, in(folder, file, desktop))
		}
	}
	return configs
}

// installed is the agents found on the machine, each with the configs it reads there.
func (m Machine) installed() []known {
	has := m.has
	if has == nil {
		has = m.programInstalled
	}
	var out []known
	for _, agent := range m.agents() {
		agent.configs = slices.DeleteFunc(agent.configs, func(config config) bool {
			return !isFolder(config.folder) || !slices.ContainsFunc(config.programs, has)
		})
		if len(agent.configs) > 0 {
			out = append(out, agent)
		}
	}
	return out
}

// connect writes the app into the agent's configs, or takes it out of them.
func (m Machine) connect(agent known, wanted bool) error {
	var entry map[string]any
	if wanted {
		entry = agent.entry(m.Binary, []any{RelayCommand, agent.id})
	}
	for _, config := range agent.configs {
		if err := editConfig(config.path, agent.edit, agent.section, entry); err != nil {
			return err
		}
	}
	return nil
}

func isFolder(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
