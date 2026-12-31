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
	if n != 11 {
		t.Fatalf("published %d plugins, want 11", n)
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
	wantFolders := map[string]string{
		"github":          "",
		"gmail":           "google",
		"google_calendar": "google",
		"google_docs":     "google",
		"google_drive":    "google",
		"google_sheets":   "google",
		"google_slides":   "google",
		"onedrive":        "microsoft",
		"outlook":         "microsoft",
		"sharepoint":      "microsoft",
		"teams":           "microsoft",
	}
	for _, p := range list {
		want, ok := wantFolders[p.Name]
		if !ok {
			t.Fatalf("unexpected plugin %s", p.Name)
		}
		if p.Folder != want {
			t.Errorf("plugin %s folder = %q, want %q", p.Name, p.Folder, want)
		}
		if p.API != 1 {
			t.Errorf("plugin %s api = %d, want 1", p.Name, p.API)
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
