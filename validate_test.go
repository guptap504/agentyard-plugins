package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestGuide checks that the first Lua example in CONNECTORS.md loads cleanly.
func TestGuide(t *testing.T) {
	b, err := os.ReadFile("CONNECTORS.md")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile("(?s)```lua\n(.*?)\n```")
	m := re.FindSubmatch(b)
	if m == nil {
		t.Fatal("CONNECTORS.md has no ```lua example")
	}
	c, err := Load(t.Context(), string(m[1]))
	if err != nil {
		t.Fatalf("CONNECTORS.md example failed to load: %v", err)
	}
	if c.Name != "tracker" || len(c.Tools) != 2 {
		t.Fatalf("unexpected guide connector: name=%q tools=%d", c.Name, len(c.Tools))
	}
}

// TestPublish verifies every plugin in this repo validates, publishes to a
// valid index.json, and matches its SHA-256 content-addressed file.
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
	for _, p := range list {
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
