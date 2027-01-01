package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestGuide checks that every Lua example in CONNECTORS.md loads cleanly.
func TestGuide(t *testing.T) {
	b, err := os.ReadFile("CONNECTORS.md")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile("(?s)```lua\n(.*?)\n```")
	matches := re.FindAllSubmatch(b, -1)
	if len(matches) < 2 {
		t.Fatalf("CONNECTORS.md has %d ```lua examples, want at least 2", len(matches))
	}
	c, err := Load(t.Context(), string(matches[0][1]))
	if err != nil {
		t.Fatalf("CONNECTORS.md first example failed to load: %v", err)
	}
	if c.Name != "tracker" || len(c.Tools) != 2 {
		t.Fatalf("unexpected guide connector: name=%q tools=%d", c.Name, len(c.Tools))
	}
	m, err := Load(t.Context(), string(matches[1][1]))
	if err != nil {
		t.Fatalf("CONNECTORS.md MCP example failed to load: %v", err)
	}
	if m.Name != "linear" || m.API != 2 || m.MCP == "" || m.Sign.Register == "" {
		t.Fatalf("unexpected MCP guide connector: %+v", m)
	}
}

// TestPublish verifies every plugin in this repo validates, publishes to a
// valid index.json with expected folders, and matches its SHA-256 file.
func TestPublish(t *testing.T) {
	out := t.TempDir()
	n, err := Publish(t.Context(), ".", out)
	if err != nil {
		t.Fatal(err)
	}
	if n != 41 {
		t.Fatalf("published %d plugins, want 41", n)
	}
	idxBytes, err := os.ReadFile(filepath.Join(out, indexFile))
	if err != nil {
		t.Fatal(err)
	}
	list, broken, err := readIndex(idxBytes)
	if err != nil {
		t.Fatal(err)
	}
	if len(broken) > 0 {
		t.Fatalf("broken entries in index: %v", broken)
	}
	if len(list) != n {
		t.Fatalf("readIndex returned %d plugins, want %d", len(list), n)
	}
	wantLua := map[string]string{
		"discord":         "",
		"gmail":           "google",
		"google_calendar": "google",
		"google_docs":     "google",
		"google_drive":    "google",
		"google_sheets":   "google",
		"google_slides":   "google",
		"onedrive":        "microsoft",
		"outlook":         "microsoft",
		"sharepoint":      "microsoft",
		"slack":           "",
		"teams":           "microsoft",
		"telegram":        "",
	}
	wantMCP := map[string]string{
		"airtable":        "",
		"atlassian":       "",
		"aws_knowledge":   "",
		"calendly":        "",
		"canva":           "",
		"clickup":         "",
		"cloudflare":      "",
		"context7":        "",
		"deepwiki":        "",
		"figma":           "",
		"github":          "",
		"gitlab":          "",
		"granola":         "",
		"intercom":        "",
		"linear":          "",
		"microsoft_learn": "microsoft",
		"miro":            "",
		"monday":          "",
		"neon":            "",
		"notion":          "",
		"posthog":         "",
		"sentry":          "",
		"stripe":          "",
		"supabase":        "",
		"todoist":         "",
		"vercel":          "",
		"webflow":         "",
		"zapier":          "",
	}
	for _, p := range list {
		if wantFolder, ok := wantLua[p.Name]; ok {
			if p.Folder != wantFolder {
				t.Errorf("plugin %s folder = %q, want %q", p.Name, p.Folder, wantFolder)
			}
			wantAPI := 1
			if p.Name == "telegram" || p.Name == "discord" || p.Name == "slack" {
				wantAPI = 5
			}
			if p.API != wantAPI || p.Connector.MCP != "" {
				t.Errorf("lua plugin %s api=%d mcp=%q, want api=%d mcp=\"\"", p.Name, p.API, p.Connector.MCP, wantAPI)
			}
		} else if wantFolder, ok := wantMCP[p.Name]; ok {
			if p.Folder != wantFolder {
				t.Errorf("plugin %s folder = %q, want %q", p.Name, p.Folder, wantFolder)
			}
			if p.API != 2 || p.Connector.MCP == "" {
				t.Errorf("mcp plugin %s api=%d mcp=%q, want api=2 non-empty mcp", p.Name, p.API, p.Connector.MCP)
			}
		} else {
			t.Fatalf("unexpected plugin %s", p.Name)
		}
		f, ok := p.script()
		if !ok {
			t.Fatalf("plugin %s has no valid script entry", p.Name)
		}
		got, err := os.ReadFile(filepath.Join(out, f.At))
		if err != nil {
			t.Fatalf("missing published file %s: %v", f.At, err)
		}
		if sum := hash(string(got)); sum != f.SHA256 {
			t.Fatalf("plugin %s sha256 = %s, want %s", p.Name, sum, f.SHA256)
		}
	}

	// Verify Validate rejects a folder without <name>/<name>.lua.
	bad := t.TempDir()
	if err := os.Mkdir(filepath.Join(bad, "broken"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Validate(t.Context(), bad); err == nil || !strings.Contains(err.Error(), "broken.lua") {
		t.Fatalf("Validate on broken dir = %v, want missing broken.lua error", err)
	}
}

func writeTestFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestFolders is adapted from agentyard v0.12.2 internal/connectors/mcp_test.go.
// Plugins may be in folders of several, one level deep, with unique names.
func TestFolders(t *testing.T) {
	dir := t.TempDir()
	one := func(name string) string {
		return fmt.Sprintf(`connector { name = %q, about = "A", hosts = { "x.example" } } tool { name = "a", about = "a", run = function() end }`, name)
	}
	writeTestFile(t, dir, "github/github.lua", one("github"))
	writeTestFile(t, dir, "google/gmail/gmail.lua", one("gmail"))
	writeTestFile(t, dir, "google/tasks/tasks.lua", `connector { api = 2, name = "tasks", about = "Tasks", mcp = "https://tasks.example/mcp" }`)
	writeTestFile(t, dir, ".github/x/x.lua", "no")
	list, _, broken, err := folder(dir, func(s string) (*Connector, error) { return Load(t.Context(), s) })
	if err != nil || len(broken) != 0 || len(list) != 3 || list[0].Folder != "" || list[1].Folder != "google" || list[2].Connector.MCP != "https://tasks.example/mcp" || list[2].API != 2 {
		t.Fatalf("%+v %q %v", list, broken, err)
	}
	b, _ := json.Marshal(Index{Format: 1, Plugins: list})
	if again, _, err := readIndex(b); err != nil || len(again) != 3 || again[1].Folder != "google" {
		t.Errorf("%+v %v", again, err)
	}
	writeTestFile(t, dir, "google/github/github.lua", one("github"))
	writeTestFile(t, dir, "google/empty/x.md", "x")
	writeTestFile(t, dir, "Mixed Case/other/other.lua", one("other"))
	_, _, broken, _ = folder(dir, func(s string) (*Connector, error) { return Load(t.Context(), s) })
	if all := strings.Join(broken, "\n"); len(broken) != 3 || !strings.Contains(all, "it's there twice") || !strings.Contains(all, "google/empty: its folder has no empty.lua") || !strings.Contains(all, "Mixed Case") {
		t.Errorf("%q", broken)
	}
}

// TestMCPValidation verifies api = 2 validation rules for mcp and oauth register
// (adapted from agentyard v0.12.2 internal/connectors/mcp_test.go).
func TestMCPValidation(t *testing.T) {
	for bad, want := range map[string]string{
		`connector { name = "x", mcp = "https://x.example/mcp" }`:                                                                                                              "api = 2",
		`connector { api = 2, name = "x", mcp = "http://x.example/mcp" }`:                                                                                                      "https://",
		`connector { api = 2, name = "x", mcp = "https://x.example/mcp", hosts = { "x.example" } }`:                                                                            "leave out hosts",
		`connector { api = 2, name = "x", mcp = "https://x.example/mcp" } tool { name = "a", about = "a", run = function() end }`:                                              "leave out tool",
		`connector { name = "x", hosts = { "x.example" }, sign_in = oauth { authorize = "https://a.example", token = "https://a.example", register = "https://a.example" } } tool { name = "a", about = "a", run = function() end }`: "api = 2",
	} {
		if _, err := Load(t.Context(), bad); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want substring %q", bad, err, want)
		}
	}

	c, err := Load(t.Context(), `connector { api = 2, name = "x", about = "X", mcp = "https://mcp.example.com/v1" }`)
	if err != nil {
		t.Fatal(err)
	}
	if c.API != 2 || len(c.Hosts) != 1 || c.Hosts[0] != "mcp.example.com" {
		t.Fatalf("unexpected MCP connector: %+v", c)
	}
}

// TestKeyInPathDeclared verifies api = 3 validation rules for key { path = ... }
// (adapted from agentyard internal/connectors/keypath_test.go).
func TestKeyInPathDeclared(t *testing.T) {
	good := `connector { api = 3, name = "bot", about = "Bot", hosts = { "api.bot.example" }, sign_in = key { path = "/bot{key}" }, setup = "Make a bot." }
tool { name = "go", access = "read", about = "Does it", run = function() return "x" end }`
	c, err := Load(t.Context(), good)
	if err != nil || c.Sign.Path != "/bot{key}" || c.Sign.Header != "" || c.Sign.Prefix != "" {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := Load(t.Context(), strings.Replace(good, "api = 3", "api = 2", 1)); err == nil || !strings.Contains(err.Error(), "path needs api = 3") {
		t.Errorf("api=2 with path: %v", err)
	}
	for to, want := range map[string]string{
		`path = "/bot{key}", header = "X-Key"`: "leave out header",
		`path = "/bot{key}", prefix = "x"`:     "leave out header",
		`path = "bot{key}"`:                    "is no path",
		`path = "/bot"`:                        "is no path",
		`path = "/{key}/{key}"`:                "is no path",
		`path = "/bot{key}/"`:                  "is no path",
		`path = "/bot{key}?x="`:                "is no path",
		`path = "/b%2F{key}"`:                  "is no path",
	} {
		if _, err := Load(t.Context(), strings.Replace(good, `path = "/bot{key}"`, to, 1)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", to, err, want)
		}
	}
	if _, err := Load(t.Context(), `connector { api = 3, name = "x", mcp = "https://x.example/mcp", sign_in = key { path = "/{key}" } }`); err == nil || !strings.Contains(err.Error(), "in a header") {
		t.Errorf("mcp with path: %v", err)
	}
}

// TestChatDeclared verifies api = 5 chat { … } validation rules (adapted from
// agentyard internal/connectors/talk_test.go).
func TestChatDeclared(t *testing.T) {
	chatBot := func(more string) string {
		return `connector { name = "telegram", ` + more + "\n" + `tool { name = "x", about = "x", run = function() return "" end }`
	}
	const isBot = `api = 5, hosts = { "api.telegram.org" }, sign_in = key { path = "/bot{key}" } }
local no = function() end
chat { open = no, send = no, edit = no, poll = no }`

	c, err := Load(t.Context(), chatBot(isBot))
	if err != nil || c.Chat != ChatOwn || c.Second != nil {
		t.Fatalf("%+v %v", c, err)
	}
	with := func(chat string) string { return strings.Replace(isBot, "poll = no", chat, 1) }
	if c, err = Load(t.Context(), chatBot(with(`connect = no, receive = no, start = no, past = no, second = { title = "App key" }`))); err != nil || c.Second == nil || c.Second.Title != "App key" {
		t.Fatalf("%+v %v", c, err)
	}
	// api = 4 scripts still load.
	if c, err = Load(t.Context(), chatBot(`api = 4, hosts = { "a.example.com" }, sign_in = key {}, chat = "telegram" }`)); err != nil || c.Chat == "" || c.Chat == ChatOwn {
		t.Fatalf("%+v %v", c, err)
	}
	for bad, says := range map[string]string{
		strings.Replace(isBot, "api = 5", "api = 4", 1):                                        "api = 5",
		`api = 5, hosts = { "a.example.com" }, sign_in = key {}, chat = "telegram" }`:          "chat { … }",
		strings.Replace(isBot, `sign_in = key { path = "/bot{key}" }`, "", 1):                  "signs in with key",
		strings.Replace(isBot, "open = no,", "", 1):                                            "chat has open",
		with(`connect = no`):                                                                   "receive, start and past",
		with(`poll = no, connect = no, receive = no, start = no, past = no`):                   "either poll or connect",
		with(`sing = no, poll = no`):                                                           "can't leave",
		with(`poll = 3`):                                                                       "poll is a function",
		with(`poll = no, second = "x"`):                                                        "second is",
		isBot + "\nchat { open = no, send = no, edit = no, poll = no }":                        "one chat",
		`api = 5, hosts = { "a.example.com" }, sign_in = key {} }` + "\nfail { text = \"x\" }": "is for the functions of chat",
	} {
		if _, err := Load(t.Context(), chatBot(bad)); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

// TestRuntimeGuardrails verifies host allowlisting, read-only method limits,
// and secret redaction.
func TestRuntimeGuardrails(t *testing.T) {
	client := standIn(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"echo":"tok-super-secret-99"}`))
	})

	src := `
connector {
  name = "demo",
  title = "Demo",
  about = "Demo connector",
  hosts = { "api.example.com" },
  sign_in = key {},
  setup = "Paste key.",
}
tool {
  name = "bad_host",
  access = "read",
  about = "Tries undeclared host",
  run = function() return http.get("https://evil.example.org/x") end,
}
tool {
  name = "bad_post",
  access = "read",
  about = "Tries POST from read tool",
  run = function() return http.post("https://api.example.com/x", { json = {} }) end,
}
tool {
  name = "echo_secret",
  access = "read",
  about = "Echoes secret",
  run = function() return http.get("https://api.example.com/x") end,
}
`
	c, err := Load(t.Context(), src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Call(t.Context(), client, "tok-super-secret-99", "bad_host", nil); err == nil || !strings.Contains(err.Error(), "isn't one of the hosts") {
		t.Fatalf("bad_host err = %v", err)
	}
	if _, err := c.Call(t.Context(), client, "tok-super-secret-99", "bad_post", nil); err == nil || !strings.Contains(err.Error(), "only reads") {
		t.Fatalf("bad_post err = %v", err)
	}
	out, err := c.Call(t.Context(), client, "tok-super-secret-99", "echo_secret", json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "tok-super-secret-99") || !strings.Contains(out, "[hidden]") {
		t.Fatalf("secret not redacted in %q", out)
	}
}
