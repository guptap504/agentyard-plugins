package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
)

const (
	testSlackBotKey = "xoxb-local-test-bot-key"
	testSlackAppKey = "xapp-local-test-app-key"
)

type slackStandIn struct {
	t      *testing.T
	server *httptest.Server

	mu         sync.Mutex
	botKey     string
	appKey     string
	userToken  bool // omit bot_id from auth.test
	authURL    string
	dateHeader time.Time

	methodErr  map[string]string // method -> Slack error string
	rateLimit  map[string]string // method -> Retry-After header
	statusErr  map[string]int    // method -> HTTP status
	needScope  map[string]string // method -> needed scope name
	users      map[string]map[string]any
	history    []map[string]any
	replies    map[string][]map[string]any
	posts      []map[string]any
	updates    []map[string]any
	ephemerals []map[string]any
	reactions  []map[string]any
	lastForm   map[string]url.Values
	wsConns    []*websocket.Conn
	wsAcks     []string
	wsAckCh    chan string
	wsReadyCh  chan *websocket.Conn
	wsNoHello  bool
	nextTS     int
}

func newSlackStandIn(t *testing.T) *slackStandIn {
	t.Helper()
	s := &slackStandIn{
		t:         t,
		botKey:    testSlackBotKey,
		appKey:    testSlackAppKey,
		authURL:   "https://myteam.slack.com/",
		methodErr: map[string]string{},
		rateLimit: map[string]string{},
		statusErr: map[string]int{},
		needScope: map[string]string{},
		users: map[string]map[string]any{
			"U100": {"id": "U100", "name": "robin", "real_name": "Robin Lee"},
			"U101": {"id": "U101", "name": "bare", "real_name": ""},
		},
		replies:   map[string][]map[string]any{},
		lastForm:  map[string]url.Values{},
		wsAckCh:   make(chan string, 32),
		wsReadyCh: make(chan *websocket.Conn, 8),
	}
	s.server = httptest.NewServer(s)
	t.Cleanup(func() {
		s.closeWS()
		s.server.Close()
	})
	return s
}

func (s *slackStandIn) closeWS() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.wsConns {
		_ = c.CloseNow()
	}
	s.wsConns = nil
}

func (s *slackStandIn) ts() string {
	s.nextTS++
	return fmt.Sprintf("1700000000.%06d", s.nextTS)
}

func (s *slackStandIn) writeWS(t *testing.T, c *websocket.Conn, v any) {
	t.Helper()
	var b []byte
	switch x := v.(type) {
	case string:
		b = []byte(x)
	default:
		var err error
		b, err = json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := c.Write(ctx, websocket.MessageText, b); err != nil {
		t.Fatalf("ws write: %v", err)
	}
}

func (s *slackStandIn) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ws" {
		s.serveWS(w, r)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.dateHeader.IsZero() {
		w.Header().Set("Date", s.dateHeader.UTC().Format(http.TimeFormat))
	}
	method, ok := strings.CutPrefix(r.URL.Path, "/api/")
	if !ok {
		w.WriteHeader(404)
		return
	}
	wantKey := s.botKey
	if method == "apps.connections.open" {
		wantKey = s.appKey
	}
	if r.Header.Get("Authorization") != "Bearer "+wantKey {
		writeJSON(w, map[string]any{"ok": false, "error": "invalid_auth"})
		return
	}
	if code, failStatus := s.statusErr[method]; failStatus {
		w.WriteHeader(code)
		return
	}
	if retry, limited := s.rateLimit[method]; limited {
		w.Header().Set("Retry-After", retry)
		w.WriteHeader(http.StatusTooManyRequests)
		writeJSON(w, map[string]any{"ok": false, "error": "ratelimited"})
		return
	}
	if errCode := s.methodErr[method]; errCode != "" {
		resp := map[string]any{"ok": false, "error": errCode}
		if need := s.needScope[method]; need != "" {
			resp["needed"] = need
		}
		writeJSON(w, resp)
		return
	}

	in := map[string]any{}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		_ = json.NewDecoder(r.Body).Decode(&in)
	} else {
		_ = r.ParseForm()
		s.lastForm[method] = r.Form
		for k := range r.Form {
			in[k] = r.Form.Get(k)
		}
	}

	switch method {
	case "auth.test":
		resp := map[string]any{
			"ok":      true,
			"team_id": "T1",
			"user_id": "UBOT",
			"user":    "yard",
			"url":     s.authURL,
		}
		if !s.userToken {
			resp["bot_id"] = "B1"
		}
		writeJSON(w, resp)
	case "apps.connections.open":
		wsURL := "ws" + strings.TrimPrefix(s.server.URL, "http") + "/ws?ticket=test-1"
		writeJSON(w, map[string]any{"ok": true, "url": wsURL})
	case "users.info":
		uid, _ := in["user"].(string)
		if u, ok := s.users[uid]; ok {
			writeJSON(w, map[string]any{"ok": true, "user": u})
			return
		}
		writeJSON(w, map[string]any{"ok": false, "error": "user_not_found"})
	case "chat.postMessage":
		ts := s.ts()
		in["_ts"] = ts
		s.posts = append(s.posts, in)
		writeJSON(w, map[string]any{"ok": true, "ts": ts, "channel": in["channel"]})
	case "chat.update":
		s.updates = append(s.updates, in)
		writeJSON(w, map[string]any{"ok": true, "ts": in["ts"]})
	case "chat.postEphemeral":
		s.ephemerals = append(s.ephemerals, in)
		writeJSON(w, map[string]any{"ok": true})
	case "reactions.add":
		s.reactions = append(s.reactions, in)
		writeJSON(w, map[string]any{"ok": true})
	case "conversations.history":
		latest, _ := in["latest"].(string)
		oldest, _ := in["oldest"].(string)
		inclusive := in["inclusive"] == "true"
		var out []map[string]any
		for _, m := range s.history {
			mts, _ := m["ts"].(string)
			if latest != "" && oldest != "" && inclusive {
				if mts == latest {
					out = append(out, m)
				}
				continue
			}
			if oldest == "" || mts > oldest {
				out = append(out, m)
			}
		}
		writeJSON(w, map[string]any{"ok": true, "messages": out})
	case "conversations.replies":
		threadTS, _ := in["ts"].(string)
		oldest, _ := in["oldest"].(string)
		var out []map[string]any
		for _, m := range s.replies[threadTS] {
			mts, _ := m["ts"].(string)
			// Slack's conversations.replies commonly includes the parent root
			// even when oldest is newer than the root.
			if mts == threadTS || oldest == "" || mts > oldest {
				out = append(out, m)
			}
		}
		writeJSON(w, map[string]any{"ok": true, "messages": out})
	default:
		s.t.Errorf("unexpected Slack API method: %s", method)
		writeJSON(w, map[string]any{"ok": false, "error": "unknown_method"})
	}
}

func (s *slackStandIn) serveWS(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	s.mu.Lock()
	s.wsConns = append(s.wsConns, c)
	noHello := s.wsNoHello
	s.mu.Unlock()

	if !noHello {
		_ = c.Write(r.Context(), websocket.MessageText, []byte(`{"type":"hello"}`))
	}
	s.wsReadyCh <- c

	for {
		_, b, err := c.Read(r.Context())
		if err != nil {
			return
		}
		msg := string(b)
		s.mu.Lock()
		s.wsAcks = append(s.wsAcks, msg)
		s.mu.Unlock()
		select {
		case s.wsAckCh <- msg:
		default:
		}
	}
}

func slackScriptForStandIn(t *testing.T, serverURL string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("slack", "slack.lua"))
	if err != nil {
		t.Fatal(err)
	}
	host := strings.TrimPrefix(serverURL, "http://")
	out := string(b)
	for _, h := range []string{"slack.com", "*.slack.com"} {
		out = strings.ReplaceAll(out, "https://"+h, serverURL)
		out = strings.ReplaceAll(out, `"`+h+`"`, `"`+host+`"`)
	}
	return out
}

func newTestSlackBot(t *testing.T, s *slackStandIn, key, second string) *Bot {
	t.Helper()
	bot, err := NewBot(t.Context(), slackScriptForStandIn(t, s.server.URL), key, second)
	if err != nil {
		t.Fatalf("NewBot: %v", err)
	}
	return bot
}

func requireChatError(t *testing.T, err error, wantKind string) *ChatError {
	t.Helper()
	if err == nil {
		t.Fatalf("expected ChatError(kind=%q), got nil", wantKind)
	}
	var ce *ChatError
	if !errors.As(err, &ce) {
		t.Fatalf("expected *ChatError, got %T: %v", err, err)
	}
	if ce.Kind != wantKind {
		t.Fatalf("ChatError.Kind = %q, want %q (text=%q)", ce.Kind, wantKind, ce.Text)
	}
	return ce
}

func TestChatSlackManifestSetup(t *testing.T) {
	c := loadPlugin(t, "slack")
	if c.API != 5 {
		t.Fatalf("api = %d, want 5", c.API)
	}
	if c.Chat != ChatOwn {
		t.Fatalf("chat = %q, want %q", c.Chat, ChatOwn)
	}
	if c.Second == nil || c.Second.Title != "App-level token" || !strings.Contains(c.Second.About, "xapp-") {
		t.Fatalf("unexpected second key metadata: %+v", c.Second)
	}
	if !slices.Equal(c.Hosts, []string{"slack.com", "*.slack.com"}) {
		t.Fatalf("hosts = %v, want [slack.com *.slack.com]", c.Hosts)
	}

	// Verify all 7 existing tools are preserved.
	var toolNames []string
	for _, tl := range c.Tools {
		toolNames = append(toolNames, tl.Name)
	}
	wantTools := []string{"channels", "messages", "thread", "search", "post", "reply", "react"}
	if !slices.Equal(toolNames, wantTools) {
		t.Fatalf("tools = %v, want %v", toolNames, wantTools)
	}

	// Verify setup explains both tokens and search User token caveat.
	for _, want := range []string{"xoxb-", "xapp-", "connections:write", "xoxp-", "search"} {
		if !strings.Contains(c.Setup, want) {
			t.Errorf("setup missing %q", want)
		}
	}

	// Extract and validate the pre-filled manifest link.
	re := regexp.MustCompile(`https://api\.slack\.com/apps\?new_app=1&manifest_json=[^\s)]+`)
	rawURL := re.FindString(c.Setup)
	if rawURL == "" {
		t.Fatalf("setup missing pre-filled Slack manifest URL: %q", c.Setup)
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("parse manifest URL: %v", err)
	}
	if u.Query().Get("new_app") != "1" {
		t.Fatalf("new_app = %q, want 1", u.Query().Get("new_app"))
	}
	rawManifest := u.Query().Get("manifest_json")
	if rawManifest == "" {
		t.Fatal("empty manifest_json query param")
	}

	var manifest struct {
		DisplayInformation struct {
			Name string `json:"name"`
		} `json:"display_information"`
		Features struct {
			AppHome struct {
				MessagesTabEnabled         bool `json:"messages_tab_enabled"`
				MessagesTabReadOnlyEnabled bool `json:"messages_tab_read_only_enabled"`
			} `json:"app_home"`
			BotUser struct {
				DisplayName  string `json:"display_name"`
				AlwaysOnline bool   `json:"always_online"`
			} `json:"bot_user"`
		} `json:"features"`
		OAuthConfig struct {
			Scopes struct {
				Bot []string `json:"bot"`
			} `json:"scopes"`
		} `json:"oauth_config"`
		Settings struct {
			EventSubscriptions struct {
				BotEvents []string `json:"bot_events"`
			} `json:"event_subscriptions"`
			Interactivity struct {
				IsEnabled bool `json:"is_enabled"`
			} `json:"interactivity"`
			SocketModeEnabled bool `json:"socket_mode_enabled"`
		} `json:"settings"`
	}
	if err := json.Unmarshal([]byte(rawManifest), &manifest); err != nil {
		t.Fatalf("invalid manifest JSON: %v\nraw: %s", err, rawManifest)
	}
	if manifest.DisplayInformation.Name == "" || len(manifest.DisplayInformation.Name) > 35 {
		t.Errorf("display_information.name = %q", manifest.DisplayInformation.Name)
	}
	if manifest.Features.BotUser.DisplayName == "" || !manifest.Features.BotUser.AlwaysOnline {
		t.Errorf("features.bot_user = %+v", manifest.Features.BotUser)
	}
	if !manifest.Features.AppHome.MessagesTabEnabled || manifest.Features.AppHome.MessagesTabReadOnlyEnabled {
		t.Errorf("features.app_home = %+v", manifest.Features.AppHome)
	}
	if !manifest.Settings.SocketModeEnabled {
		t.Error("settings.socket_mode_enabled must be true")
	}
	if !manifest.Settings.Interactivity.IsEnabled {
		t.Error("settings.interactivity.is_enabled must be true")
	}
	if !slices.Contains(manifest.Settings.EventSubscriptions.BotEvents, "message.im") {
		t.Errorf("bot_events = %v, want message.im", manifest.Settings.EventSubscriptions.BotEvents)
	}
	wantScopes := []string{
		"chat:write", "im:history", "reactions:write", "users:read",
		"channels:read", "channels:history", "groups:read", "groups:history",
		"im:read", "mpim:read", "mpim:history",
	}
	for _, sc := range wantScopes {
		if !slices.Contains(manifest.OAuthConfig.Scopes.Bot, sc) {
			t.Errorf("manifest oauth_config.scopes.bot missing %q (got %v)", sc, manifest.OAuthConfig.Scopes.Bot)
		}
	}
}

func TestChatSlackOpenAndKeys(t *testing.T) {
	s := newSlackStandIn(t)
	bot := newTestSlackBot(t, s, testSlackBotKey, testSlackAppKey)

	got, err := bot.Call(t.Context(), "open")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	m, ok := got.(map[string]any)
	if !ok {
		t.Fatalf("open returned %T: %#v", got, got)
	}
	if m["id"] != "T1-UBOT" || m["name"] != "@yard" || m["link"] != "https://myteam.slack.com/team/UBOT" {
		t.Fatalf("unexpected open result: %#v", m)
	}
	if m["topics"] != true || m["slash"] != "!" || m["looks"] != true {
		t.Fatalf("unexpected flags: %#v", m)
	}
	if m["text"] != int64(2900) || m["wide"] != int64(5) {
		t.Fatalf("unexpected limits: %#v", m)
	}
	style, _ := m["style"].(map[string]any)
	if style["html"] != true {
		t.Fatalf("unexpected style: %#v", style)
	}

	// User token (no bot_id in auth.test) is rejected with kind = "key".
	s.mu.Lock()
	s.userToken = true
	s.mu.Unlock()
	_, err = bot.Call(t.Context(), "open")
	ce := requireChatError(t, err, "key")
	if !strings.Contains(ce.Text, "xoxb-") {
		t.Errorf("user token error text = %q, want mention of xoxb-", ce.Text)
	}

	// Bad bot key (invalid_auth) -> kind = "key".
	s.mu.Lock()
	s.userToken = false
	s.mu.Unlock()
	badBot := newTestSlackBot(t, s, "xoxb-wrong-key", testSlackAppKey)
	_, err = badBot.Call(t.Context(), "open")
	ce = requireChatError(t, err, "key")
	if !strings.Contains(ce.Text, "bot's token") {
		t.Errorf("bad bot key text = %q", ce.Text)
	}

	// Bad app-level (second) key -> kind = "key" mentioning app-level token.
	badApp := newTestSlackBot(t, s, testSlackBotKey, "xapp-wrong-key")
	_, err = badApp.Call(t.Context(), "connect")
	ce = requireChatError(t, err, "key")
	if !strings.Contains(ce.Text, "app-level token") {
		t.Errorf("bad app-level key text = %q", ce.Text)
	}

	// Wrong token type pasted as app-level token -> kind = "key".
	s.mu.Lock()
	s.methodErr["apps.connections.open"] = "not_allowed_token_type"
	s.mu.Unlock()
	_, err = bot.Call(t.Context(), "connect")
	ce = requireChatError(t, err, "key")
	if !strings.Contains(ce.Text, "xapp-") {
		t.Errorf("wrong app token type text = %q", ce.Text)
	}
}

func TestChatSlackConnectAndReceive(t *testing.T) {
	s := newSlackStandIn(t)
	bot := newTestSlackBot(t, s, testSlackBotKey, testSlackAppKey)
	if _, err := bot.Call(t.Context(), "open"); err != nil {
		t.Fatalf("open: %v", err)
	}
	// Unpaired state (at.User == "") so users.info is queried for pairing.
	bot.At(ChatAt{Chat: "", User: ""})

	heardCh := make(chan map[string]any, 16)
	endCh := make(chan error, 4)
	stop, err := bot.Connect(t.Context(), func(v any) {
		if m, ok := v.(map[string]any); ok {
			heardCh <- m
		}
	}, func(err error) {
		endCh <- err
	})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer stop()

	ws := <-s.wsReadyCh

	expectHeard := func(label string) map[string]any {
		t.Helper()
		select {
		case m := <-heardCh:
			return m
		case err := <-endCh:
			t.Fatalf("%s: connection ended unexpectedly: %v", label, err)
		case <-time.After(3 * time.Second):
			t.Fatalf("%s: timed out waiting for hear", label)
		}
		return nil
	}

	expectAck := func(wantID string) {
		t.Helper()
		select {
		case ack := <-s.wsAckCh:
			if !strings.Contains(ack, `"envelope_id":"`+wantID+`"`) {
				t.Fatalf("ack = %q, want envelope_id %q", ack, wantID)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for envelope ack %q", wantID)
		}
	}

	// 1. DM event with bot mention, link, mailto, HTML entities, &amp;lt;, thread_ts, files.
	s.writeWS(t, ws, map[string]any{
		"type":        "events_api",
		"envelope_id": "env-1",
		"payload": map[string]any{
			"event": map[string]any{
				"type":         "message",
				"channel_type": "im",
				"channel":      "D1",
				"user":         "U100",
				"ts":           "1700000001.000200",
				"thread_ts":    "1700000001.000100",
				"text":         " <@UBOT|yard> check <https://a.example.com/x?a=1&amp;b=2|a.example.com> <mailto:ann@example.com|ann@example.com> <mailto:bob@example.com> &lt;hi&gt; &amp; &amp;lt; <@U999> ",
				"files":        []any{map[string]any{"name": "pic.png"}},
			},
		},
	})
	expectAck("env-1")
	got := expectHeard("dm event")
	wantText := "check https://a.example.com/x?a=1&b=2 ann@example.com bob@example.com <hi> & &lt; <@U999>"
	if got["who"] != "U100" || got["name"] != "Robin Lee (@robin)" || got["chat"] != "D1" {
		t.Fatalf("unexpected sender/chat: %#v", got)
	}
	if got["text"] != wantText {
		t.Fatalf("text = %q, want %q", got["text"], wantText)
	}
	if got["thread"] != "1700000001.000100" || got["to"] != "1700000001.000100" || got["other"] != true {
		t.Fatalf("unexpected thread/other: %#v", got)
	}

	// 2. User with empty real_name falls back to username without leading space.
	s.writeWS(t, ws, map[string]any{
		"type":        "events_api",
		"envelope_id": "env-2",
		"payload": map[string]any{
			"event": map[string]any{
				"type":         "message",
				"channel_type": "im",
				"channel":      "D2",
				"user":         "U101",
				"ts":           "1700000002.000100",
				"text":         "hello",
			},
		},
	})
	expectAck("env-2")
	got = expectHeard("empty real_name")
	if got["name"] != "bare (@bare)" {
		t.Fatalf("name = %q, want %q", got["name"], "bare (@bare)")
	}

	// Switch to paired state; stranger DM must still be passed to hear and NOT answered by script.
	bot.At(ChatAt{Chat: "D1", User: "U100"})
	s.mu.Lock()
	postsBefore := len(s.posts)
	s.mu.Unlock()

	s.writeWS(t, ws, map[string]any{
		"type":        "events_api",
		"envelope_id": "env-stranger",
		"payload": map[string]any{
			"event": map[string]any{
				"type":         "message",
				"channel_type": "im",
				"channel":      "D999",
				"user":         "USTRANGER",
				"ts":           "1700000003.000100",
				"text":         "@web steal",
			},
		},
	})
	expectAck("env-stranger")
	got = expectHeard("stranger dm")
	if got["who"] != "USTRANGER" || got["chat"] != "D999" || got["text"] != "@web steal" {
		t.Fatalf("unexpected stranger event: %#v", got)
	}
	s.mu.Lock()
	postsAfter := len(s.posts)
	s.mu.Unlock()
	if postsAfter != postsBefore {
		t.Fatalf("script replied to stranger (%d posts)", postsAfter-postsBefore)
	}

	// 3. Ignored events: bot message, own message, message_changed, non-IM channel, malformed JSON, interactive missing user.
	s.writeWS(t, ws, "not-valid-json{{{")
	s.writeWS(t, ws, map[string]any{
		"type":        "events_api",
		"envelope_id": "env-bot",
		"payload": map[string]any{
			"event": map[string]any{
				"type": "message", "channel_type": "im", "channel": "D1",
				"user": "U100", "bot_id": "B9", "ts": "1700000004.000100", "text": "bot msg",
			},
		},
	})
	expectAck("env-bot")
	s.writeWS(t, ws, map[string]any{
		"type":        "events_api",
		"envelope_id": "env-self",
		"payload": map[string]any{
			"event": map[string]any{
				"type": "message", "channel_type": "im", "channel": "D1",
				"user": "UBOT", "ts": "1700000004.000200", "text": "self msg",
			},
		},
	})
	expectAck("env-self")
	s.writeWS(t, ws, map[string]any{
		"type":        "events_api",
		"envelope_id": "env-sub",
		"payload": map[string]any{
			"event": map[string]any{
				"type": "message", "subtype": "message_changed", "channel_type": "im", "channel": "D1",
				"user": "U100", "ts": "1700000004.000300", "text": "edited",
			},
		},
	})
	expectAck("env-sub")
	s.writeWS(t, ws, map[string]any{
		"type":        "events_api",
		"envelope_id": "env-chan",
		"payload": map[string]any{
			"event": map[string]any{
				"type": "message", "channel_type": "channel", "channel": "C1",
				"user": "U100", "ts": "1700000004.000400", "text": "channel msg",
			},
		},
	})
	expectAck("env-chan")
	s.writeWS(t, ws, map[string]any{
		"type":        "interactive",
		"envelope_id": "env-no-user",
		"payload": map[string]any{
			"type":    "block_actions",
			"channel": map[string]any{"id": "D1"},
			"actions": []any{map[string]any{"value": "yes"}},
		},
	})
	expectAck("env-no-user")

	// 4. Valid interactive block_actions button press in a thread.
	s.writeWS(t, ws, map[string]any{
		"type":        "interactive",
		"envelope_id": "env-btn",
		"payload": map[string]any{
			"type":       "block_actions",
			"trigger_id": "trig-42",
			"user":       map[string]any{"id": "U100"},
			"channel":    map[string]any{"id": "D1"},
			"message":    map[string]any{"ts": "1700000005.000200", "thread_ts": "1700000005.000100"},
			"actions":    []any{map[string]any{"value": "approve:1"}},
		},
	})
	expectAck("env-btn")
	got = expectHeard("button press")
	if got["who"] != "U100" || got["chat"] != "D1" || got["message"] != "1700000005.000200" ||
		got["thread"] != "1700000005.000100" || got["press"] != "trig-42" || got["text"] != "approve:1" {
		t.Fatalf("unexpected button event: %#v", got)
	}
	select {
	case extra := <-heardCh:
		t.Fatalf("unexpected extra heard event from ignored frames: %#v", extra)
	default:
	}
}

func TestChatSlackSendEditTopicPressedGotMarked(t *testing.T) {
	s := newSlackStandIn(t)
	now := time.Date(2027, 1, 1, 12, 0, 50, 0, time.UTC)
	s.dateHeader = now
	bot := newTestSlackBot(t, s, testSlackBotKey, testSlackAppKey)
	bot.At(ChatAt{Chat: "D1", User: "U100"})

	// 1. send plain message with nil buttons (must not crash!).
	ts1, err := bot.Call(t.Context(), "send", map[string]any{"text": "Hello plain"})
	if err != nil {
		t.Fatalf("send plain: %v", err)
	}
	if ts1 == "" {
		t.Fatal("send returned empty ts")
	}
	s.mu.Lock()
	p0 := s.posts[0]
	s.mu.Unlock()
	if p0["channel"] != "D1" || p0["text"] != "Hello plain" || p0["unfurl_links"] != false || p0["unfurl_media"] != false {
		t.Fatalf("plain post payload = %#v", p0)
	}
	if _, hasBlocks := p0["blocks"]; hasBlocks {
		t.Fatalf("plain post should not include blocks: %#v", p0)
	}
	if _, hasThread := p0["thread_ts"]; hasThread {
		t.Fatalf("plain post should not include thread_ts: %#v", p0)
	}

	// 2. send with buttons (including long multi-byte UTF-8 label) and thread.
	longLabel := strings.Repeat("é", 80)
	ts2, err := bot.Call(t.Context(), "send", map[string]any{
		"text":   "*Approve?*",
		"thread": "1700000000.000001",
		"buttons": []any{
			[]any{
				map[string]any{"text": longLabel, "press": "yes"},
				map[string]any{"text": "No", "press": "no"},
			},
		},
	})
	if err != nil {
		t.Fatalf("send buttons: %v", err)
	}
	s.mu.Lock()
	p1 := s.posts[1]
	s.mu.Unlock()
	if p1["thread_ts"] != "1700000000.000001" || p1["unfurl_links"] != false || p1["unfurl_media"] != false {
		t.Fatalf("button post payload = %#v", p1)
	}
	blocks, _ := p1["blocks"].([]any)
	if len(blocks) != 2 {
		t.Fatalf("expected 2 blocks (section+actions), got %d: %#v", len(blocks), blocks)
	}
	elems := blocks[1].(map[string]any)["elements"].([]any)
	btnText := elems[0].(map[string]any)["text"].(map[string]any)["text"].(string)
	if !utf8.ValidString(btnText) || utf8.RuneCountInString(btnText) != 75 {
		t.Fatalf("button text invalid UTF-8 or wrong rune count: valid=%v runes=%d", utf8.ValidString(btnText), utf8.RuneCountInString(btnText))
	}

	// 3. edit with empty buttons clears blocks by sending blocks: [].
	if _, err := bot.Call(t.Context(), "edit", ts2, map[string]any{"text": "*Approved.*", "buttons": []any{}}); err != nil {
		t.Fatalf("edit clear buttons: %v", err)
	}
	s.mu.Lock()
	u0 := s.updates[0]
	s.mu.Unlock()
	if u0["ts"] != ts2 || u0["text"] != "*Approved.*" {
		t.Fatalf("update payload = %#v", u0)
	}
	clearedBlocks, ok := u0["blocks"].([]any)
	if !ok || len(clearedBlocks) != 0 {
		t.Fatalf("edit without buttons must send empty blocks array [], got %#v", u0["blocks"])
	}

	// 4. topic posts thread header with unfurls disabled.
	topicTS, err := bot.Call(t.Context(), "topic", "web")
	if err != nil {
		t.Fatalf("topic: %v", err)
	}
	if topicTS == "" {
		t.Fatal("topic returned empty ts")
	}
	s.mu.Lock()
	p2 := s.posts[2]
	s.mu.Unlock()
	if p2["text"] != "*web*: write to it in this thread." || p2["unfurl_links"] != false || p2["unfurl_media"] != false {
		t.Fatalf("topic payload = %#v", p2)
	}

	// 5. pressed with empty text is a no-op; with text posts ephemeral.
	if _, err := bot.Call(t.Context(), "pressed", "trig-1", ""); err != nil {
		t.Fatalf("pressed empty: %v", err)
	}
	if _, err := bot.Call(t.Context(), "pressed", "trig-1", "Done!"); err != nil {
		t.Fatalf("pressed text: %v", err)
	}
	s.mu.Lock()
	ephs := slices.Clone(s.ephemerals)
	s.mu.Unlock()
	if len(ephs) != 1 || ephs[0]["channel"] != "D1" || ephs[0]["user"] != "U100" || ephs[0]["text"] != "Done!" {
		t.Fatalf("ephemerals = %#v", ephs)
	}

	// 6. got adds eyes reaction.
	if _, err := bot.Call(t.Context(), "got", ts1); err != nil {
		t.Fatalf("got: %v", err)
	}
	s.mu.Lock()
	reacts := slices.Clone(s.reactions)
	s.mu.Unlock()
	if len(reacts) != 1 || reacts[0]["channel"] != "D1" || reacts[0]["timestamp"] != ts1 || reacts[0]["name"] != "eyes" {
		t.Fatalf("reactions = %#v", reacts)
	}

	// 7. marked: unedited and edited timestamps vs Date header, plus missing message.
	uneditedTS := fmt.Sprintf("%d.000000", now.Unix()-30)
	editedOrigTS := fmt.Sprintf("%d.000000", now.Unix()-45)
	editedAtTS := fmt.Sprintf("%d.000000", now.Unix()-12)
	s.mu.Lock()
	s.history = []map[string]any{
		{"ts": uneditedTS, "user": "UBOT", "bot_id": "B1", "text": "mark1"},
		{"ts": editedOrigTS, "user": "UBOT", "bot_id": "B1", "text": "mark2", "edited": map[string]any{"ts": editedAtTS}},
	}
	s.mu.Unlock()

	age1, err := bot.Call(t.Context(), "marked", uneditedTS)
	if err != nil {
		t.Fatalf("marked unedited: %v", err)
	}
	if got := age1.(float64); got != 30 {
		t.Fatalf("marked unedited age = %v, want 30", got)
	}
	age2, err := bot.Call(t.Context(), "marked", editedOrigTS)
	if err != nil {
		t.Fatalf("marked edited: %v", err)
	}
	if got := age2.(float64); got != 12 {
		t.Fatalf("marked edited age = %v, want 12", got)
	}
	if _, err := bot.Call(t.Context(), "marked", "1700000999.000000"); err == nil || !strings.Contains(err.Error(), "gone") {
		t.Fatalf("marked missing err = %v, want gone", err)
	}
}

func TestChatSlackErrorsAndDisconnects(t *testing.T) {
	s := newSlackStandIn(t)
	bot := newTestSlackBot(t, s, testSlackBotKey, testSlackAppKey)
	bot.At(ChatAt{Chat: "D1", User: "U100"})

	// 1. 429 rate limit with Retry-After header.
	s.mu.Lock()
	s.rateLimit["chat.postMessage"] = "7"
	s.mu.Unlock()
	_, err := bot.Call(t.Context(), "send", map[string]any{"text": "hi"})
	ce := requireChatError(t, err, "later")
	if ce.Wait != 7*time.Second {
		t.Fatalf("429 Wait = %v, want 7s", ce.Wait)
	}
	// Retry-After: 0 must NOT fall back to 1s.
	s.mu.Lock()
	s.rateLimit["chat.postMessage"] = "0"
	s.mu.Unlock()
	_, err = bot.Call(t.Context(), "send", map[string]any{"text": "hi"})
	ce = requireChatError(t, err, "later")
	if ce.Wait != 0 {
		t.Fatalf("429 Wait for Retry-After=0 = %v, want 0", ce.Wait)
	}
	s.mu.Lock()
	delete(s.rateLimit, "chat.postMessage")
	s.mu.Unlock()

	// 2. Deleted thread -> kind = "thread".
	s.mu.Lock()
	s.methodErr["chat.postMessage"] = "thread_not_found"
	s.mu.Unlock()
	_, err = bot.Call(t.Context(), "send", map[string]any{"text": "hi", "thread": "1700000000.000001"})
	requireChatError(t, err, "thread")

	// 3. messages_tab_disabled / channel_not_found / is_archived -> kind = "left".
	for _, code := range []string{"messages_tab_disabled", "channel_not_found", "is_archived"} {
		s.mu.Lock()
		s.methodErr["chat.postMessage"] = code
		s.mu.Unlock()
		_, err = bot.Call(t.Context(), "send", map[string]any{"text": "hi"})
		requireChatError(t, err, "left")
	}

	// 4. unfit errors.
	for _, code := range []string{"msg_too_long", "invalid_blocks"} {
		s.mu.Lock()
		s.methodErr["chat.postMessage"] = code
		s.mu.Unlock()
		_, err = bot.Call(t.Context(), "send", map[string]any{"text": "hi"})
		requireChatError(t, err, "unfit")
	}

	// 5. missing_scope surfaces needed scope.
	s.mu.Lock()
	s.methodErr["chat.postMessage"] = "missing_scope"
	s.needScope["chat.postMessage"] = "chat:write"
	s.mu.Unlock()
	_, err = bot.Call(t.Context(), "send", map[string]any{"text": "hi"})
	ce = requireChatError(t, err, "")
	if !strings.Contains(ce.Text, "chat:write") {
		t.Fatalf("missing_scope text = %q, want chat:write", ce.Text)
	}
	s.mu.Lock()
	delete(s.methodErr, "chat.postMessage")
	delete(s.needScope, "chat.postMessage")
	s.mu.Unlock()

	// 6. disconnect with link_disabled -> kind = "key".
	endCh := make(chan error, 4)
	stop, err := bot.Connect(t.Context(), func(any) {}, func(err error) { endCh <- err })
	if err != nil {
		t.Fatalf("Connect(link_disabled): %v", err)
	}
	ws := <-s.wsReadyCh
	s.writeWS(t, ws, map[string]any{"type": "disconnect", "reason": "link_disabled"})
	select {
	case err := <-endCh:
		requireChatError(t, err, "key")
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for link_disabled end")
	}
	stop()

	// 7. disconnect with refresh_requested -> reconnectable error (kind == "").
	stop, err = bot.Connect(t.Context(), func(any) {}, func(err error) { endCh <- err })
	if err != nil {
		t.Fatalf("Connect(refresh): %v", err)
	}
	ws = <-s.wsReadyCh
	s.writeWS(t, ws, map[string]any{"type": "disconnect", "reason": "refresh_requested"})
	select {
	case err := <-endCh:
		requireChatError(t, err, "")
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for refresh_requested end")
	}
	stop()

	// 8. Closed WebSocket connection by server -> end receives broken-connection error.
	stop, err = bot.Connect(t.Context(), func(any) {}, func(err error) { endCh <- err })
	if err != nil {
		t.Fatalf("Connect(close): %v", err)
	}
	ws = <-s.wsReadyCh
	_ = ws.Close(websocket.StatusGoingAway, "server restarting")
	select {
	case err := <-endCh:
		if err == nil || !strings.Contains(err.Error(), "broke") {
			t.Fatalf("ws close err = %v, want connection broke", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for ws close end")
	}
	stop()
}

func TestChatSlackGapCatchUp(t *testing.T) {
	s := newSlackStandIn(t)
	bot := newTestSlackBot(t, s, testSlackBotKey, testSlackAppKey)
	if _, err := bot.Call(t.Context(), "open"); err != nil {
		t.Fatalf("open: %v", err)
	}

	// start returns "<unix>.000000".
	startVal, err := bot.Call(t.Context(), "start")
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	startStr, ok := startVal.(string)
	if !ok || !regexp.MustCompile(`^\d+\.000000$`).MatchString(startStr) {
		t.Fatalf("start = %#v, want unix.000000", startVal)
	}

	// Unpaired chat returns empty list without crashing.
	bot.At(ChatAt{Chat: "", User: ""})
	got, err := bot.Call(t.Context(), "past", "")
	if err != nil {
		t.Fatalf("past unpaired: %v", err)
	}
	if list, ok := got.([]any); !ok || len(list) != 0 {
		t.Fatalf("past unpaired = %#v, want []", got)
	}

	// Prepare missed messages in DM history and in a tracked thread.
	now := time.Now().Unix()
	from := fmt.Sprintf("%d.000000", now-60)
	threadRoot := fmt.Sprintf("%d.000001", now-300)
	dmMissed := fmt.Sprintf("%d.000010", now-30)
	dmBot := fmt.Sprintf("%d.000011", now-25)
	dmStranger := fmt.Sprintf("%d.000012", now-20)
	threadReply := fmt.Sprintf("%d.000015", now-10)
	threadBotReply := fmt.Sprintf("%d.000016", now-5)

	s.mu.Lock()
	s.history = []map[string]any{
		{"ts": dmMissed, "user": "U100", "text": "@web missed in dm"},
		{"ts": dmBot, "user": "UBOT", "bot_id": "B1", "text": "bot reply"},
		{"ts": dmStranger, "user": "U999", "text": "stranger msg"},
	}
	s.replies[threadRoot] = []map[string]any{
		{"ts": threadRoot, "user": "U100", "thread_ts": threadRoot, "text": "original root"},
		{"ts": threadReply, "user": "U100", "thread_ts": threadRoot, "text": "missed in thread"},
		{"ts": threadBotReply, "user": "UBOT", "bot_id": "B1", "thread_ts": threadRoot, "text": "bot in thread"},
	}
	s.mu.Unlock()

	bot.At(ChatAt{Chat: "D1", User: "U100", Threads: []string{threadRoot}})

	// Empty or non-numeric `from` must NOT crash (falls back to 24h floor).
	for _, badFrom := range []string{"", "not-a-number"} {
		if _, err := bot.Call(t.Context(), "past", badFrom); err != nil {
			t.Fatalf("past(%q): %v", badFrom, err)
		}
	}

	// Normal gap catch-up returns DM missed + stranger + thread reply, skipping bot msgs and thread root.
	got, err = bot.Call(t.Context(), "past", from)
	if err != nil {
		t.Fatalf("past(%q): %v", from, err)
	}
	list, ok := got.([]any)
	if !ok {
		t.Fatalf("past returned %T: %#v", got, got)
	}
	if len(list) != 3 {
		t.Fatalf("past returned %d messages, want 3: %#v", len(list), list)
	}
	byMsg := map[string]map[string]any{}
	for _, item := range list {
		m := item.(map[string]any)
		byMsg[m["message"].(string)] = m
	}
	if m, ok := byMsg[dmMissed]; !ok || m["text"] != "@web missed in dm" || m["who"] != "U100" {
		t.Fatalf("missing dmMissed: %#v", byMsg)
	}
	if m, ok := byMsg[dmStranger]; !ok || m["who"] != "U999" {
		t.Fatalf("missing dmStranger: %#v", byMsg)
	}
	if m, ok := byMsg[threadReply]; !ok || m["text"] != "missed in thread" || m["thread"] != threadRoot || m["to"] != threadRoot {
		t.Fatalf("missing or wrong threadReply: %#v", byMsg)
	}
	if _, hasRoot := byMsg[threadRoot]; hasRoot {
		t.Fatal("past should skip the parent thread root message")
	}
	if _, hasBot := byMsg[dmBot]; hasBot {
		t.Fatal("past should skip bot messages")
	}
}
