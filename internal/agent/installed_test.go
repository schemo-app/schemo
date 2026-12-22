package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tailscale/hujson"

	"schemo/internal/db/dbtest"
	"schemo/internal/domain"
)

// computer has every known program, and a home folder with the given files and folders, a folder's name
// ending in a slash.
func computer(t *testing.T, files map[string]string) Machine {
	t.Helper()
	home := dbtest.Dir(t)
	for name, text := range files {
		path := filepath.Join(home, filepath.FromSlash(name))
		if strings.HasSuffix(name, "/") {
			if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return Machine{Home: home, Env: func(string) string { return "" }, Binary: `C:\Apps & more\schemo.exe`,
		has: func(program) bool { return true }}
}

func (m Machine) read(t *testing.T, name string) string {
	t.Helper()
	text, err := os.ReadFile(filepath.Join(m.Home, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func TestTurningTheServerOnConnectsTheAgentsThatAreInstalled(t *testing.T) {
	machine := computer(t, map[string]string{
		".claude/": "", ".claude.json": `{"theme":"dark"}`,
		".codex/config.toml": "model = \"o\"\n",
		".cursor/":           "",
	})
	server := startOn(t, newApp(t), on(), newRecorder(), machine)

	var ids []string
	for _, agent := range server.Status().Agents {
		if !agent.Connected || !agent.Installed || agent.Failure != "" {
			t.Errorf("agent = %+v, want it connected", agent)
		}
		ids = append(ids, agent.ID)
	}
	if got := strings.Join(ids, " "); got != "claude codex cursor" {
		t.Fatalf("agents = %q, want the three installed", got)
	}
	var claude struct {
		Theme      string
		MCPServers map[string]struct {
			Command string
			Args    []string
		}
	}
	if err := json.Unmarshal([]byte(machine.read(t, ".claude.json")), &claude); err != nil {
		t.Fatal(err)
	}
	entry := claude.MCPServers["schemo"]
	if claude.Theme != "dark" || entry.Command != machine.Binary || strings.Join(entry.Args, " ") != "mcp claude" {
		t.Errorf("claude config = %+v", claude)
	}
	if text := machine.read(t, ".codex/config.toml"); !strings.HasPrefix(text, "model = \"o\"\n\n[mcp_servers.schemo]\n") {
		t.Errorf("codex config = %s", text)
	}

	held := on()
	held.Skipped = []string{"codex"}
	server.Apply(held)
	if text := machine.read(t, ".codex/config.toml"); strings.Contains(text, "schemo") {
		t.Errorf("a disconnected agent keeps the entry: %s", text)
	}
	if text := machine.read(t, ".cursor/mcp.json"); !strings.Contains(text, "schemo") {
		t.Errorf("another agent lost the entry: %s", text)
	}

	server.Apply(domain.MCPSettings{})
	for _, name := range []string{".claude.json", ".cursor/mcp.json"} {
		if text := machine.read(t, name); strings.Contains(text, "schemo") {
			t.Errorf("%s keeps the entry of a server that is off: %s", name, text)
		}
	}
}

// Uninstalling a program leaves its folder behind, and that folder is not an agent.
func TestAFolderWithoutItsProgramIsNotAnAgent(t *testing.T) {
	machine := computer(t, map[string]string{".claude/": "", ".cursor/": "", ".codex/": ""})
	machine.has = func(wanted program) bool { return wanted.command == "claude" }
	var ids []string
	for _, agent := range machine.installed() {
		ids = append(ids, agent.id)
	}
	if got := strings.Join(ids, " "); got != "claude" {
		t.Errorf("agents = %q, want Claude alone", got)
	}
}

// Claude's desktop app and Claude Code read different files, and one switch covers both.
func TestClaudeIsOneAgentWithBothConfigs(t *testing.T) {
	machine := computer(t, map[string]string{".claude/": ""})
	support := machine.agents()[0].configs[1]
	if err := os.MkdirAll(support.folder, 0o755); err != nil {
		t.Fatal(err)
	}
	found := machine.installed()
	if len(found) != 1 || found[0].name != "Claude" {
		t.Fatalf("agents = %+v, want Claude once", found)
	}
	if err := machine.connect(found[0], true); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(machine.Home, ".claude.json"), support.path} {
		if text, err := os.ReadFile(path); err != nil || !strings.Contains(string(text), "schemo") {
			t.Errorf("%s = %s, %v", path, text, err)
		}
	}
}

// Looking for agents while the server is off is how the window says who would be connected: it must
// not write anything.
func TestAServerThatIsOffOnlyNamesTheAgents(t *testing.T) {
	machine := computer(t, map[string]string{".cursor/mcp.json": `{"mcpServers":{"schemo":{"command":"mine"}}}`})
	server := NewMCP(nil, nil, nil, nil, nil, newRecorder(), testBuild, "", machine)
	status := server.Scan()
	if len(status.Agents) != 1 || status.Agents[0].Name != "Cursor" || status.Agents[0].Connected {
		t.Errorf("agents = %+v, want Cursor, not connected", status.Agents)
	}
	if text := machine.read(t, ".cursor/mcp.json"); !strings.Contains(text, "mine") {
		t.Errorf("the config was edited: %s", text)
	}
}

// A config the app cannot read stays as it is, and the row says why.
func TestABrokenConfigIsLeftAloneAndReported(t *testing.T) {
	const broken = `{"mcpServers": `
	machine := computer(t, map[string]string{".cursor/mcp.json": broken, ".gemini/": ""})
	server := startOn(t, newApp(t), on(), newRecorder(), machine)
	agents := server.Status().Agents
	if len(agents) != 2 || agents[0].Connected || !strings.Contains(agents[0].Failure, "mcp.json") || !agents[1].Connected {
		t.Errorf("agents = %+v, want Cursor failed and Gemini connected", agents)
	}
	if text := machine.read(t, ".cursor/mcp.json"); text != broken {
		t.Errorf("the config was edited: %s", text)
	}
}

// Every known agent gets an entry in its own form, a second pass changes nothing, and taking the entry
// out leaves valid JSON.
func TestEveryAgentIsWrittenOnce(t *testing.T) {
	machine := computer(t, nil)
	for _, agent := range machine.agents() {
		t.Run(agent.id, func(t *testing.T) {
			if err := machine.connect(agent, true); err != nil {
				t.Fatal(err)
			}
			first, err := os.ReadFile(agent.configs[0].path)
			if err != nil || !strings.Contains(string(first), agent.id) || !strings.Contains(string(first), agent.section) {
				t.Fatalf("config = %s, %v", first, err)
			}
			if err := machine.connect(agent, true); err != nil {
				t.Fatal(err)
			}
			if second, _ := os.ReadFile(agent.configs[0].path); string(second) != string(first) {
				t.Errorf("a second pass rewrote the config:\n%s", second)
			}
			if err := machine.connect(agent, false); err != nil {
				t.Fatal(err)
			}
			if left, _ := os.ReadFile(agent.configs[0].path); strings.Contains(string(left), "schemo") {
				t.Errorf("the entry stayed: %s", left)
			}
		})
	}
}

func TestJSONEditsKeepTheRestAsWritten(t *testing.T) {
	entry := map[string]any{"command": "app"}
	for name, test := range map[string]struct{ before, after string }{
		"empty": {"", "{\n  \"s\": {\n    \"schemo\": {\n      \"command\": \"app\"\n    }\n  }\n}\n"},
		"comments, tabs and trailing commas": {
			"{\n\t// look\n\t\"theme\": \"x\", // dark\n\t\"s\": {\n\t\t\"other\": {\"a\": 1.0}, // mine\n\t},\n}\n",
			"{\n\t// look\n\t\"theme\": \"x\", // dark\n\t\"s\": {\n\t\t\"other\": {\"a\": 1.0}, // mine\n" +
				"\t\t\"schemo\": {\n\t\t\t\"command\": \"app\"\n\t\t}\n\t},\n}\n",
		},
		"a remote server under our name": {
			"{\n  \"s\": {\n    \"schemo\": {\"url\": \"http://x\", \"command\": \"app\"},\n    \"b\": {}\n  }\n}",
			"{\n  \"s\": {\n    \"schemo\": {\n      \"command\": \"app\"\n    },\n    \"b\": {}\n  }\n}",
		},
		"settings beside ours": {
			`{"s":{"schemo":{"command":"app","trust":true}}}`, `{"s":{"schemo":{"command":"app","trust":true}}}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := editJSON([]byte(test.before), "s", entry)
			if err != nil || string(got) != test.after {
				t.Fatalf("got %v\n%s\nwant\n%s", err, got, test.after)
			}
			removed, err := editJSON(got, "s", nil)
			if err != nil || strings.Contains(string(removed), "schemo") {
				t.Fatalf("after removal: %v\n%s", err, removed)
			}
			if _, err := hujson.Parse(removed); err != nil {
				t.Fatalf("after removal: %v\n%s", err, removed)
			}
		})
	}
}

// Claude Code prefers an entry added for one folder, so the address the app used to serve would hide
// the new entry. Anything else under the app's name is the person's own.
func TestAnOldAddressDoesNotHideClaudesEntry(t *testing.T) {
	const before = `{
  "projects": {
    "C:/old": {"mcpServers": {"schemo": {"type": "http", "url": "http://127.0.0.1:9300/mcp"}, "other": {"url": "http://127.0.0.1:1/mcp"}}, "n": 1.0},
    "C:/token": {"mcpServers": {"schemo": {"url": "http://localhost:9400/mcp?token=x"}}},
    "C:/mine": {"mcpServers": {"schemo": {"command": "mine"}}},
    "C:/remote": {"mcpServers": {"schemo": {"url": "https://example.com/mcp"}}},
    "C:/none": {}
  }
}
`
	after, err := editClaude([]byte(before), "mcpServers", plainEntry("app", []any{"mcp"}))
	if err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"9300", "9400"} {
		if strings.Contains(string(after), gone) {
			t.Errorf("the address on port %s stayed:\n%s", gone, after)
		}
	}
	for _, kept := range []string{
		`"other": {"url": "http://127.0.0.1:1/mcp"}`, `"n": 1.0`, `{"schemo": {"command": "mine"}}`,
		`{"schemo": {"url": "https://example.com/mcp"}}`, `"C:/none": {}`, `"command": "app"`,
	} {
		if !strings.Contains(string(after), kept) {
			t.Errorf("%s is gone:\n%s", kept, after)
		}
	}
	if _, err := hujson.Parse(after); err != nil {
		t.Fatal(err)
	}
	if off, err := editClaude([]byte(before), "mcpServers", nil); err != nil || string(off) != before {
		t.Errorf("turning the server off edited the folders: %v\n%s", err, off)
	}
}

func TestTOMLEditsKeepTheRestAsWritten(t *testing.T) {
	entry := map[string]any{"command": `C:\app`, "args": []any{"mcp"}}
	const ours = "[mcp_servers.schemo]\nargs = ['mcp']\ncommand = 'C:\\app'\n"
	for name, test := range map[string]struct{ before, after, removed string }{
		"empty": {"", ours, ""},
		"between other tables": {
			"a = 1 # one\n\n[mcp_servers.schemo]\nurl = \"http://x\"\n[mcp_servers.schemo.http_headers]\nA = \"b\"\n\n" +
				"# next\n[mcp_servers.schemo2]\ncommand = \"c\"\n",
			"a = 1 # one\n\n\n# next\n[mcp_servers.schemo2]\ncommand = \"c\"\n\n" + ours,
			"a = 1 # one\n\n\n# next\n[mcp_servers.schemo2]\ncommand = \"c\"\n\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := editTOML([]byte(test.before), "mcp_servers", entry)
			if err != nil || string(got) != test.after {
				t.Fatalf("got %v\n%s\nwant\n%s", err, got, test.after)
			}
			if removed, err := editTOML(got, "mcp_servers", nil); err != nil || string(removed) != test.removed {
				t.Fatalf("removed %v\n%q\nwant\n%q", err, removed, test.removed)
			}
		})
	}
	for _, awkward := range []string{
		"mcp_servers = { schemo = { command = \"x\" } }\n",
		"[mcp_servers]\nschemo.command = \"x\"\n",
		"note = \"\"\"\n[mcp_servers.schemo]\nkept\n\"\"\"\n",
	} {
		if got, err := editTOML([]byte(awkward), "mcp_servers", entry); err == nil {
			t.Errorf("an edit that is not understood went through:\n%s", got)
		}
	}
}

func TestLineEndingsAndMarksSurvive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	if err := os.WriteFile(path, []byte("\xef\xbb\xbf{\r\n  \"a\": 1\r\n}\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := editConfig(path, editJSON, "s", map[string]any{"command": "app"}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	text := string(got)
	if !strings.HasPrefix(text, "\xef\xbb\xbf{\r\n") || strings.Count(text, "\n") != strings.Count(text, "\r\n") {
		t.Errorf("config = %q", text)
	}
}
