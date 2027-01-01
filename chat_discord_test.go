package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

const (
	testDCKey    = "discord-secret-token-xyz123"
	testDCServer = "1000"
	testDCMain   = "1001"
	testDCUser   = "77001"
	testDCStrngr = "88002"
	testDCBotID  = "90001"
	testDCAppID  = "90002"
)

func discordChatSource(t *testing.T, serverURL string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("discord", "discord.lua"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	// Confirm full URLs are written out so smolmesh's internal/chat replacement works.
	if !strings.Contains(src, `"https://discord.com/api/v10"`) {
		t.Fatalf(`discord.lua must contain full "https://discord.com/api/v10"`)
	}
	if !strings.Contains(src, `"https://discord.com/oauth2/authorize`) {
		t.Fatalf(`discord.lua must contain full "https://discord.com/oauth2/authorize..."`)
	}
	host := strings.TrimPrefix(serverURL, "http://")
	out := src
	for _, h := range []string{"discord.com", "*.discord.gg"} {
		out = strings.ReplaceAll(out, "https://"+h, serverURL)
		out = strings.ReplaceAll(out, `"`+h+`"`, `"`+host+`"`)
	}
	out = strings.ReplaceAll(out, serverURL+"/oauth2", "https://discord.com/oauth2")
	return out
}

type dcRecordedReq struct {
	Method      string
	Path        string
	EscapedPath string
	Query       string
	Body        map[string]any
	List        []map[string]any
	Raw         string
}

type discordStandIn struct {
	t   *testing.T
	url string
	mu  sync.Mutex

	appFlags       int64
	heartbeatMs    int
	dropHeartbeats bool
	wsCloseCode    websocket.StatusCode
	wsCloseReason  string
	omitDateHeader bool
	dateHeader     string

	badKey      bool
	echoSecret  bool
	failStatus  map[string]int
	failBody    map[string]map[string]any
	failHeaders map[string]map[string]string
	gone        map[string]bool

	roles         []map[string]any
	onPostRole    func(role map[string]any)
	channels      []map[string]any
	activeThreads []map[string]any
	messages      map[string][]map[string]any // channel -> messages
	byID          map[string]map[string]any   // channel/msg -> message
	commands      []map[string]any

	reqs          []dcRecordedReq
	wsIdentify    []string
	wsHeartbeats  []string
	wsConns       []*websocket.Conn
	wsReadyCh     chan *websocket.Conn
	wsHeartbeatCh chan string
	nextID        int64
}

func newDiscordStandIn(t *testing.T) *discordStandIn {
	t.Helper()
	d := &discordStandIn{
		t:             t,
		appFlags:      1 << 19,
		heartbeatMs:   80,
		failStatus:    map[string]int{},
		failBody:      map[string]map[string]any{},
		failHeaders:   map[string]map[string]string{},
		gone:          map[string]bool{},
		roles:         []map[string]any{},
		channels:      []map[string]any{{"id": testDCMain, "type": 0, "name": "general"}},
		messages:      map[string][]map[string]any{},
		byID:          map[string]map[string]any{},
		wsReadyCh:     make(chan *websocket.Conn, 8),
		wsHeartbeatCh: make(chan string, 32),
	}
	srv := httptest.NewServer(d)
	d.url = srv.URL
	t.Cleanup(func() {
		d.closeAllWS()
		srv.Close()
	})
	return d
}

func (d *discordStandIn) flakeAt(t time.Time) string {
	d.nextID++
	return strconv.FormatInt(((t.UnixMilli()-1420070400000)<<22)+d.nextID, 10)
}

func (d *discordStandIn) closeAllWS() {
	d.mu.Lock()
	conns := slices.Clone(d.wsConns)
	d.wsConns = nil
	d.mu.Unlock()
	for _, c := range conns {
		_ = c.CloseNow()
	}
}

func (d *discordStandIn) sendWS(c *websocket.Conn, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		d.t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := c.Write(ctx, websocket.MessageText, b); err != nil {
		d.t.Errorf("sendWS: %v", err)
	}
}

func (d *discordStandIn) writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	if !d.omitDateHeader {
		if d.dateHeader != "" {
			w.Header().Set("Date", d.dateHeader)
		} else {
			w.Header().Set("Date", time.Now().UTC().Format(http.TimeFormat))
		}
	} else {
		// Suppress Go's automatic Date header by setting it to nil.
		w.Header()["Date"] = nil
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (d *discordStandIn) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/gw/" || r.URL.Path == "/gw" {
		d.serveGateway(w, r)
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()

	path := strings.TrimPrefix(r.URL.Path, "/api/v10")
	escapedPath := strings.TrimPrefix(r.URL.EscapedPath(), "/api/v10")
	raw, _ := io.ReadAll(r.Body)
	rec := dcRecordedReq{Method: r.Method, Path: path, EscapedPath: escapedPath, Query: r.URL.RawQuery, Raw: string(raw)}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &rec.Body)
		_ = json.Unmarshal(raw, &rec.List)
	}
	d.reqs = append(d.reqs, rec)

	if r.Header.Get("Authorization") != "Bot "+testDCKey || d.badKey {
		msg := "401: Unauthorized"
		if d.echoSecret {
			msg = "401: bad key " + strings.TrimPrefix(r.Header.Get("Authorization"), "Bot ")
		}
		d.writeJSON(w, 401, map[string]any{"message": msg})
		return
	}

	key := r.Method + " " + path
	if st, ok := d.failStatus[key]; ok {
		for hk, hv := range d.failHeaders[key] {
			w.Header().Set(hk, hv)
		}
		body := d.failBody[key]
		if body == nil {
			body = map[string]any{"message": http.StatusText(st)}
		}
		d.writeJSON(w, st, body)
		return
	}

	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	at := func(i int) string {
		if i < len(parts) {
			return parts[i]
		}
		return ""
	}

	switch {
	case r.Method == "GET" && path == "/users/@me":
		d.writeJSON(w, 200, map[string]any{"id": testDCBotID, "username": "yardbot"})
	case r.Method == "GET" && path == "/applications/@me":
		d.writeJSON(w, 200, map[string]any{"id": testDCAppID, "flags": d.appFlags})
	case r.Method == "GET" && path == "/gateway/bot":
		d.writeJSON(w, 200, map[string]any{"url": "ws" + strings.TrimPrefix(d.url, "http") + "/gw/"})

	case at(0) == "guilds" && at(2) == "roles" && r.Method == "GET":
		d.writeJSON(w, 200, d.roles)
	case at(0) == "guilds" && at(2) == "roles" && r.Method == "POST":
		role := map[string]any{
			"id":          d.flakeAt(time.Now()),
			"name":        rec.Body["name"],
			"permissions": rec.Body["permissions"],
			"mentionable": rec.Body["mentionable"],
		}
		d.roles = append(d.roles, role)
		hook := d.onPostRole
		if hook != nil {
			d.mu.Unlock()
			hook(role)
			d.mu.Lock()
		}
		d.writeJSON(w, 200, role)
	case at(0) == "guilds" && at(2) == "roles" && r.Method == "DELETE":
		rid := at(3)
		d.roles = slices.DeleteFunc(d.roles, func(x map[string]any) bool { return x["id"] == rid })
		w.WriteHeader(204)

	case at(0) == "guilds" && at(2) == "channels" && r.Method == "GET":
		d.writeJSON(w, 200, d.channels)
	case at(0) == "guilds" && at(2) == "channels" && r.Method == "POST":
		ch := map[string]any{
			"id":                    d.flakeAt(time.Now()),
			"name":                  rec.Body["name"],
			"type":                  rec.Body["type"],
			"topic":                 rec.Body["topic"],
			"permission_overwrites": rec.Body["permission_overwrites"],
		}
		d.channels = append(d.channels, ch)
		d.writeJSON(w, 200, ch)
	case at(0) == "guilds" && at(2) == "threads" && at(3) == "active" && r.Method == "GET":
		d.writeJSON(w, 200, map[string]any{"threads": d.activeThreads})

	case at(0) == "applications" && at(2) == "guilds" && at(4) == "commands" && r.Method == "PUT":
		d.commands = rec.List
		d.writeJSON(w, 200, rec.List)

	case at(0) == "channels" && d.gone[at(1)]:
		d.writeJSON(w, 404, map[string]any{"code": 10003, "message": "Unknown Channel"})
	case at(0) == "channels" && at(2) == "typing" && r.Method == "POST":
		w.WriteHeader(204)
	case at(0) == "channels" && at(2) == "messages" && at(3) == "" && r.Method == "GET":
		ch := at(1)
		after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if limit <= 0 {
			limit = 100
		}
		var matched []map[string]any
		for _, m := range d.messages[ch] {
			mid, _ := strconv.ParseInt(fmt.Sprint(m["id"]), 10, 64)
			if mid > after {
				matched = append(matched, m)
			}
		}
		// Discord returns messages after=<id> oldest-first (ascending) up to limit,
		// then reverse-sorted newest-first in the page.
		slices.SortFunc(matched, func(a, b map[string]any) int {
			ai, _ := strconv.ParseInt(fmt.Sprint(a["id"]), 10, 64)
			bi, _ := strconv.ParseInt(fmt.Sprint(b["id"]), 10, 64)
			switch {
			case ai < bi:
				return -1
			case ai > bi:
				return 1
			default:
				return 0
			}
		})
		if len(matched) > limit {
			matched = matched[:limit]
		}
		d.writeJSON(w, 200, matched)
	case at(0) == "channels" && at(2) == "messages" && at(3) != "" && r.Method == "GET":
		m, ok := d.byID[at(1)+"/"+at(3)]
		if !ok {
			d.writeJSON(w, 404, map[string]any{"code": 10008, "message": "Unknown Message"})
			return
		}
		d.writeJSON(w, 200, m)
	case at(0) == "channels" && at(2) == "messages" && at(3) == "" && r.Method == "POST":
		id := d.flakeAt(time.Now())
		msg := map[string]any{
			"id":        id,
			"channel":   at(1),
			"content":   rec.Body["content"],
			"timestamp": time.Now().UTC().Format(time.RFC3339),
		}
		d.byID[at(1)+"/"+id] = msg
		d.writeJSON(w, 200, map[string]any{"id": id})
	case at(0) == "channels" && at(2) == "messages" && at(3) != "" && r.Method == "PATCH":
		if m, ok := d.byID[at(1)+"/"+at(3)]; ok {
			m["content"] = rec.Body["content"]
			m["edited_timestamp"] = time.Now().UTC().Format(time.RFC3339)
		}
		d.writeJSON(w, 200, map[string]any{"id": at(3)})
	case at(0) == "interactions" && strings.HasSuffix(path, "/callback") && r.Method == "POST":
		id := d.flakeAt(time.Now())
		d.writeJSON(w, 200, map[string]any{"resource": map[string]any{"message": map[string]any{"id": id}}})
	case at(0) == "webhooks" && r.Method == "POST":
		d.writeJSON(w, 200, map[string]any{"id": d.flakeAt(time.Now())})
	default:
		d.t.Errorf("unexpected Discord HTTP request: %s %s", r.Method, path)
		d.writeJSON(w, 404, map[string]any{"message": "not found"})
	}
}

func (d *discordStandIn) serveGateway(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	d.mu.Lock()
	d.wsConns = append(d.wsConns, c)
	hbMs := d.heartbeatMs
	closeCode := d.wsCloseCode
	closeReason := d.wsCloseReason
	d.mu.Unlock()

	ctx := r.Context()
	_ = c.Write(ctx, websocket.MessageText, []byte(fmt.Sprintf(`{"op":10,"d":{"heartbeat_interval":%d}}`, hbMs)))
	for {
		_, b, err := c.Read(ctx)
		if err != nil {
			return
		}
		var env struct {
			Op int             `json:"op"`
			D  json.RawMessage `json:"d"`
		}
		if err := json.Unmarshal(b, &env); err != nil {
			continue
		}
		switch env.Op {
		case 1:
			d.mu.Lock()
			d.wsHeartbeats = append(d.wsHeartbeats, string(b))
			drop := d.dropHeartbeats
			d.mu.Unlock()
			select {
			case d.wsHeartbeatCh <- string(b):
			default:
			}
			if !drop {
				_ = c.Write(ctx, websocket.MessageText, []byte(`{"op":11}`))
			}
		case 2:
			d.mu.Lock()
			d.wsIdentify = append(d.wsIdentify, string(b))
			d.mu.Unlock()
			if closeCode != 0 {
				_ = c.Close(closeCode, closeReason)
				return
			}
			if !strings.Contains(string(env.D), testDCKey) {
				_ = c.Close(4004, "Authentication failed")
				return
			}
			_ = c.Write(ctx, websocket.MessageText, []byte(`{"op":0,"s":1,"t":"READY","d":{"user":{"id":"`+testDCBotID+`"}}}`))
			select {
			case d.wsReadyCh <- c:
			default:
			}
		}
	}
}

func (d *discordStandIn) countReqs(method, path string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for _, r := range d.reqs {
		if r.Method == method && r.Path == path {
			n++
		}
	}
	return n
}

func (d *discordStandIn) lastReq(method, path string) *dcRecordedReq {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := len(d.reqs) - 1; i >= 0; i-- {
		if d.reqs[i].Method == method && d.reqs[i].Path == path {
			cp := d.reqs[i]
			return &cp
		}
	}
	return nil
}

func newTestDiscordBot(t *testing.T, d *discordStandIn, key string) *Bot {
	t.Helper()
	b, err := NewBot(t.Context(), discordChatSource(t, d.url), key, "")
	if err != nil {
		t.Fatalf("NewBot: %v", err)
	}
	b.At(ChatAt{Chat: testDCServer + "/" + testDCMain, User: testDCUser})
	return b
}

func asChatError(t *testing.T, err error) *ChatError {
	t.Helper()
	if err == nil {
		t.Fatal("got nil error, want *ChatError")
	}
	ce, ok := errors.AsType[*ChatError](err)
	if !ok {
		t.Fatalf("got %T (%v), want *ChatError", err, err)
	}
	return ce
}

func TestChatDiscordOpen(t *testing.T) {
	d := newDiscordStandIn(t)
	b := newTestDiscordBot(t, d, testDCKey)

	// Happy path with GATEWAY_MESSAGE_CONTENT_LIMITED (1 << 19).
	got, err := b.Call(t.Context(), "open")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	m, ok := got.(map[string]any)
	if !ok {
		t.Fatalf("open returned %T, want map", got)
	}
	if m["id"] != testDCBotID || m["name"] != "@yardbot" || m["topics"] != true || m["shared"] != true {
		t.Fatalf("unexpected open metadata: %+v", m)
	}
	if m["text"] != int64(1800) || m["rows"] != int64(5) || m["wide"] != int64(5) {
		t.Fatalf("unexpected open limits: %+v", m)
	}
	link := fmt.Sprint(m["link"])
	if !strings.HasPrefix(link, "https://discord.com/oauth2/authorize?client_id="+testDCAppID+"&scope=bot+applications.commands&permissions=") {
		t.Fatalf("unexpected oauth link: %q", link)
	}

	// Happy path with GATEWAY_MESSAGE_CONTENT (1 << 18).
	d.mu.Lock()
	d.appFlags = 1 << 18
	d.mu.Unlock()
	if _, err := b.Call(t.Context(), "open"); err != nil {
		t.Fatalf("open with 1<<18: %v", err)
	}

	// Missing Message Content Intent fails with clear instructions.
	d.mu.Lock()
	d.appFlags = 0
	d.mu.Unlock()
	ce := asChatError(t, func() error { _, err := b.Call(t.Context(), "open"); return err }())
	if !strings.Contains(ce.Text, "Message Content Intent") {
		t.Fatalf("missing intent error = %q", ce.Text)
	}
}

func TestChatDiscordGatewayAndEvents(t *testing.T) {
	d := newDiscordStandIn(t)
	d.roles = []map[string]any{
		{"id": "555", "name": "web/report", "permissions": "0", "mentionable": true},
		{"id": "556", "name": "api", "permissions": "0", "mentionable": true},
	}
	b := newTestDiscordBot(t, d, testDCKey)
	if _, err := b.Call(t.Context(), "open"); err != nil {
		t.Fatalf("open: %v", err)
	}
	// Populate cached agents for autocomplete.
	if _, err := b.Call(t.Context(), "offer", map[string]any{
		"commands": []any{map[string]any{"name": "status", "about": "Show status", "takes": ""}},
		"agents":   []any{map[string]any{"name": "web/report", "command": "web_report"}, map[string]any{"name": "api", "command": "api"}},
		"gone":     []any{},
	}); err != nil {
		t.Fatalf("offer: %v", err)
	}

	heard := make(chan map[string]any, 16)
	ended := make(chan error, 1)
	stop, err := b.Connect(t.Context(), func(v any) {
		if m, ok := v.(map[string]any); ok {
			heard <- m
		}
	}, func(err error) {
		ended <- err
	})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer stop()

	var ws *websocket.Conn
	select {
	case ws = <-d.wsReadyCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for gateway READY")
	}

	// Verify IDENTIFY carried substituted secret key and intents 33281.
	d.mu.Lock()
	if len(d.wsIdentify) != 1 || !strings.Contains(d.wsIdentify[0], testDCKey) || !strings.Contains(d.wsIdentify[0], `"intents":33281`) {
		t.Fatalf("unexpected IDENTIFY: %v", d.wsIdentify)
	}
	d.mu.Unlock()

	// Wait for at least one periodic heartbeat (op:1) with sequence number 1.
	select {
	case hb := <-d.wsHeartbeatCh:
		if !strings.Contains(hb, `"op":1`) || !strings.Contains(hb, `"d":1`) {
			t.Fatalf("unexpected heartbeat: %s", hb)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for heartbeat")
	}

	// Server-initiated immediate heartbeat request (op:1).
	d.sendWS(ws, map[string]any{"op": 1, "d": nil})
	select {
	case hb := <-d.wsHeartbeatCh:
		if !strings.Contains(hb, `"op":1`) {
			t.Fatalf("unexpected server-requested heartbeat: %s", hb)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for response to op:1")
	}

	nextHeard := func(label string) map[string]any {
		t.Helper()
		select {
		case m := <-heard:
			return m
		case err := <-ended:
			t.Fatalf("connection ended while waiting for %s: %v", label, err)
			return nil
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for %s", label)
			return nil
		}
	}

	// 1. MESSAGE_CREATE in main channel with role mention, bot mention, reply ref, attachment.
	d.sendWS(ws, map[string]any{
		"op": 0, "s": 2, "t": "MESSAGE_CREATE",
		"d": map[string]any{
			"id": "2001", "channel_id": testDCMain, "guild_id": testDCServer, "type": 19,
			"content":           "<@" + testDCBotID + "> <@&555> check <@!" + testDCBotID + "> logs",
			"author":            map[string]any{"id": testDCUser, "username": "robin", "global_name": "Robin"},
			"attachments":       []any{map[string]any{"filename": "log.txt"}},
			"message_reference": map[string]any{"channel_id": testDCMain, "message_id": "1999"},
		},
	})
	m := nextHeard("main MESSAGE_CREATE")
	if m["who"] != testDCUser || m["name"] != "Robin (@robin)" || m["chat"] != testDCServer+"/"+testDCMain || m["thread"] != nil {
		t.Fatalf("unexpected main message place/author: %+v", m)
	}
	if m["text"] != "@web/report check  logs" || m["to"] != testDCMain+"/1999" || m["other"] != true || m["at"] != "2001" {
		t.Fatalf("unexpected main message fields: %+v", m)
	}

	// 2. MESSAGE_CREATE in an agent topic channel -> thread set.
	d.sendWS(ws, map[string]any{
		"op": 0, "s": 3, "t": "MESSAGE_CREATE",
		"d": map[string]any{
			"id": "2002", "channel_id": "1099", "guild_id": testDCServer, "type": 0,
			"content": "status?",
			"author":  map[string]any{"id": testDCUser, "username": "robin", "global_name": "robin"},
		},
	})
	m = nextHeard("topic MESSAGE_CREATE")
	if m["chat"] != testDCServer+"/"+testDCMain || m["thread"] != "1099" || m["name"] != "@robin" {
		t.Fatalf("unexpected topic message: %+v", m)
	}

	// 3. Ignored messages: bot, webhook, DM (no guild_id), system type 7.
	for _, ig := range []map[string]any{
		{"id": "2003", "channel_id": testDCMain, "guild_id": testDCServer, "type": 0, "content": "bot", "author": map[string]any{"id": "1", "username": "b", "bot": true}},
		{"id": "2004", "channel_id": testDCMain, "guild_id": testDCServer, "type": 0, "content": "hook", "webhook_id": "wh1", "author": map[string]any{"id": "2", "username": "w"}},
		{"id": "2005", "channel_id": testDCMain, "type": 0, "content": "dm", "author": map[string]any{"id": testDCUser, "username": "robin"}},
		{"id": "2006", "channel_id": testDCMain, "guild_id": testDCServer, "type": 7, "content": "joined", "author": map[string]any{"id": testDCUser, "username": "robin"}},
	} {
		d.sendWS(ws, map[string]any{"op": 0, "s": 4, "t": "MESSAGE_CREATE", "d": ig})
	}

	// 4. INTERACTION_CREATE type 3 (button press).
	d.sendWS(ws, map[string]any{
		"op": 0, "s": 5, "t": "INTERACTION_CREATE",
		"d": map[string]any{
			"id": "3001", "token": "btn/tok", "type": 3, "guild_id": testDCServer, "channel_id": testDCMain,
			"member":  map[string]any{"user": map[string]any{"id": testDCUser, "username": "robin"}},
			"message": map[string]any{"id": "2001"},
			"data":    map[string]any{"custom_id": "approve:1"},
		},
	})
	m = nextHeard("button press")
	if m["press"] != "btn/tok" || m["text"] != "approve:1" || m["message"] != testDCMain+"/2001" {
		t.Fatalf("unexpected button press: %+v", m)
	}
	cb := d.lastReq("POST", "/interactions/3001/btn/tok/callback")
	if cb == nil || cb.Body["type"] != float64(6) || cb.EscapedPath != "/interactions/3001/btn%2Ftok/callback" {
		t.Fatalf("expected type 6 callback with escaped token for button press, got %+v", cb)
	}

	// 5. INTERACTION_CREATE type 4 (autocomplete).
	d.sendWS(ws, map[string]any{
		"op": 0, "s": 6, "t": "INTERACTION_CREATE",
		"d": map[string]any{
			"id": "3002", "token": "ac-tok", "type": 4, "guild_id": testDCServer, "channel_id": testDCMain,
			"member": map[string]any{"user": map[string]any{"id": testDCUser, "username": "robin"}},
			"data": map[string]any{
				"name":    "ask",
				"options": []any{map[string]any{"name": "agent", "value": "REP", "focused": true}},
			},
		},
	})
	// Wait briefly for autocomplete callback to arrive (it does not call hear).
	deadline := time.Now().Add(2 * time.Second)
	var acReq *dcRecordedReq
	for time.Now().Before(deadline) {
		if acReq = d.lastReq("POST", "/interactions/3002/ac-tok/callback"); acReq != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if acReq == nil || acReq.Body["type"] != float64(8) || !strings.Contains(acReq.Raw, `"name":"web/report"`) || strings.Contains(acReq.Raw, `"api"`) {
		t.Fatalf("unexpected autocomplete callback: %+v", acReq)
	}

	// 6. INTERACTION_CREATE type 2 (/ask slash command).
	d.sendWS(ws, map[string]any{
		"op": 0, "s": 7, "t": "INTERACTION_CREATE",
		"d": map[string]any{
			"id": "3003", "token": "ask-tok", "type": 2, "guild_id": testDCServer, "channel_id": testDCMain,
			"member": map[string]any{"user": map[string]any{"id": testDCUser, "username": "robin", "global_name": "Robin"}},
			"data": map[string]any{
				"name": "ask",
				"options": []any{
					map[string]any{"name": "agent", "value": "api"},
					map[string]any{"name": "message", "value": "run tests"},
				},
			},
		},
	})
	m = nextHeard("/ask command")
	if m["text"] != "@api run tests" || !strings.HasPrefix(fmt.Sprint(m["message"]), testDCMain+"/") {
		t.Fatalf("unexpected /ask heard: %+v", m)
	}
	askCb := d.lastReq("POST", "/interactions/3003/ask-tok/callback")
	if askCb == nil || askCb.Body["type"] != float64(4) || !strings.Contains(askCb.Raw, `"flags":4`) || !strings.Contains(askCb.Raw, `@api run tests`) {
		t.Fatalf("unexpected /ask callback: %+v", askCb)
	}

	// 7. INTERACTION_CREATE type 2 (/status with no options -> no trailing space).
	d.sendWS(ws, map[string]any{
		"op": 0, "s": 8, "t": "INTERACTION_CREATE",
		"d": map[string]any{
			"id": "3004", "token": "st-tok", "type": 2, "guild_id": testDCServer, "channel_id": testDCMain,
			"member": map[string]any{"user": map[string]any{"id": testDCUser, "username": "robin"}},
			"data":   map[string]any{"name": "status"},
		},
	})
	m = nextHeard("/status command")
	if m["text"] != "/status" {
		t.Fatalf("/status text = %q, want %q", m["text"], "/status")
	}

	// Verify none of the ignored messages leaked into heard.
	select {
	case extra := <-heard:
		t.Fatalf("unexpected extra heard message: %+v", extra)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestChatDiscordMessagesTopicsOfferMarked(t *testing.T) {
	d := newDiscordStandIn(t)
	d.channels = []map[string]any{
		{"id": testDCMain, "type": 0, "name": "general"},
		{"id": "1050", "type": 0, "name": "web", "topic": "What you write here goes to web in agentyard."},
	}
	d.roles = []map[string]any{
		{"id": "r1", "name": "keepme", "permissions": "0", "mentionable": true},
		{"id": "r2", "name": "old_agent", "permissions": "0", "mentionable": true},
		{"id": "r3", "name": "admin_role", "permissions": "8", "mentionable": true},
		{"id": "r4", "name": "managed_role", "permissions": "0", "mentionable": true, "managed": true},
	}
	b := newTestDiscordBot(t, d, testDCKey)
	if _, err := b.Call(t.Context(), "open"); err != nil {
		t.Fatalf("open: %v", err)
	}

	// 1. send to main channel (including nil buttons & empty thread string).
	id1, err := b.Call(t.Context(), "send", map[string]any{
		"text": "Hello https://example.com", "thread": "",
	})
	if err != nil {
		t.Fatalf("send main: %v", err)
	}
	if !strings.HasPrefix(fmt.Sprint(id1), testDCMain+"/") {
		t.Fatalf("send main id = %v", id1)
	}
	req := d.lastReq("POST", "/channels/"+testDCMain+"/messages")
	if req == nil || req.Body["flags"] != float64(4) || !strings.Contains(req.Raw, `"parse":[]`) || !strings.Contains(req.Raw, `"components":[]`) {
		t.Fatalf("send main payload: %+v", req)
	}

	// 2. send to thread with quiet, calls, reply reference, buttons (including an empty row ignored).
	id2, err := b.Call(t.Context(), "send", map[string]any{
		"text":   "Approve?",
		"thread": "1050",
		"to":     "1050/888",
		"quiet":  true,
		"calls":  true,
		"buttons": []any{
			[]any{
				map[string]any{"text": "Approve", "press": "yes"},
				map[string]any{"text": "Deny", "press": "no"},
			},
			[]any{},
		},
	})
	if err != nil {
		t.Fatalf("send thread: %v", err)
	}
	req = d.lastReq("POST", "/channels/1050/messages")
	if req == nil || req.Body["flags"] != float64(4100) || req.Body["content"] != "<@"+testDCUser+"> Approve?" {
		t.Fatalf("send thread payload: %+v", req)
	}
	if !strings.Contains(req.Raw, `"users":["`+testDCUser+`"]`) || !strings.Contains(req.Raw, `"message_id":"888"`) || !strings.Contains(req.Raw, `"custom_id":"yes"`) {
		t.Fatalf("send thread missing calls/ref/buttons: %s", req.Raw)
	}
	if comps, ok := req.Body["components"].([]any); !ok || len(comps) != 1 {
		t.Fatalf("expected 1 non-empty action row, got %+v", req.Body["components"])
	}

	// 3. edit removes flags and updates text + buttons.
	if _, err := b.Call(t.Context(), "edit", id2, map[string]any{
		"text":    "Approved.",
		"buttons": []any{},
	}); err != nil {
		t.Fatalf("edit: %v", err)
	}
	_, msg2, _ := strings.Cut(fmt.Sprint(id2), "/")
	editReq := d.lastReq("PATCH", "/channels/1050/messages/"+msg2)
	if editReq == nil || editReq.Body["content"] != "Approved." {
		t.Fatalf("edit payload: %+v", editReq)
	}
	if _, hasFlags := editReq.Body["flags"]; hasFlags {
		t.Fatalf("edit must omit flags, got %+v", editReq.Body["flags"])
	}

	// 4. topic: reuses existing channel for "web", creates private channel for "Web/Report #2!!", falls back to "agent" for "---".
	reused, err := b.Call(t.Context(), "topic", "web")
	if err != nil || reused != "1050" {
		t.Fatalf("topic reuse = %v, %v; want 1050", reused, err)
	}
	created, err := b.Call(t.Context(), "topic", "Web/Report #2!!")
	if err != nil || fmt.Sprint(created) == "" {
		t.Fatalf("topic create = %v, %v", created, err)
	}
	chReq := d.lastReq("POST", "/guilds/"+testDCServer+"/channels")
	if chReq == nil || chReq.Body["name"] != "web-report-2" || chReq.Body["type"] != float64(0) {
		t.Fatalf("topic create payload: %+v", chReq)
	}
	if !strings.Contains(chReq.Raw, `"deny":"1024"`) || !strings.Contains(chReq.Raw, `"id":"`+testDCUser+`"`) || !strings.Contains(chReq.Raw, `"id":"`+testDCBotID+`"`) {
		t.Fatalf("topic overwrites missing expected entries: %s", chReq.Raw)
	}
	if _, err := b.Call(t.Context(), "topic", "---"); err != nil {
		t.Fatalf("topic fallback: %v", err)
	}
	if fb := d.lastReq("POST", "/guilds/"+testDCServer+"/channels"); fb == nil || fb.Body["name"] != "agent" {
		t.Fatalf("topic fallback name = %+v, want agent", fb)
	}

	// 5. busy: main channel when thread == "", specific thread otherwise.
	if _, err := b.Call(t.Context(), "busy", ""); err != nil {
		t.Fatalf("busy main: %v", err)
	}
	if d.countReqs("POST", "/channels/"+testDCMain+"/typing") != 1 {
		t.Fatalf("expected typing on main channel")
	}
	if _, err := b.Call(t.Context(), "busy", "1050"); err != nil {
		t.Fatalf("busy thread: %v", err)
	}
	if d.countReqs("POST", "/channels/1050/typing") != 1 {
		t.Fatalf("expected typing on thread 1050")
	}

	// 6. pressed: empty text does nothing; non-empty posts ephemeral webhook followup with escaped token.
	beforeWebhooks := d.countReqs("POST", "/webhooks/"+testDCAppID+"/tok/1")
	if _, err := b.Call(t.Context(), "pressed", "tok/1", ""); err != nil {
		t.Fatalf("pressed empty: %v", err)
	}
	if d.countReqs("POST", "/webhooks/"+testDCAppID+"/tok/1") != beforeWebhooks {
		t.Fatalf("pressed with empty text should not call webhook")
	}
	if _, err := b.Call(t.Context(), "pressed", "tok/1", "That's over."); err != nil {
		t.Fatalf("pressed text: %v", err)
	}
	wh := d.lastReq("POST", "/webhooks/"+testDCAppID+"/tok/1")
	if wh == nil || wh.Body["content"] != "That's over." || wh.Body["flags"] != float64(64) || wh.EscapedPath != "/webhooks/"+testDCAppID+"/tok%2F1" {
		t.Fatalf("pressed webhook payload: %+v", wh)
	}

	// 7. offer: commands + roles create/delete preserving admin/managed roles.
	if _, err := b.Call(t.Context(), "offer", map[string]any{
		"commands": []any{
			map[string]any{"name": "status", "about": "Show status", "takes": ""},
			map[string]any{"name": "screen", "about": "Show screen", "takes": "agent"},
			map[string]any{"name": "quiet", "about": "Mute", "takes": "time"},
		},
		"agents": []any{
			map[string]any{"name": "keepme", "command": "keepme"},
			map[string]any{"name": "new_agent", "command": "new_agent"},
		},
		"gone": []any{"old_agent", "admin_role", "managed_role"},
	}); err != nil {
		t.Fatalf("offer: %v", err)
	}
	d.mu.Lock()
	var cmdNames, roleNames []string
	for _, c := range d.commands {
		cmdNames = append(cmdNames, fmt.Sprint(c["name"]))
	}
	for _, r := range d.roles {
		roleNames = append(roleNames, fmt.Sprint(r["name"]))
	}
	d.mu.Unlock()
	if !slices.Contains(cmdNames, "ask") || !slices.Contains(cmdNames, "status") || !slices.Contains(cmdNames, "screen") || !slices.Contains(cmdNames, "quiet") {
		t.Fatalf("commands = %v", cmdNames)
	}
	if !slices.Contains(roleNames, "new_agent") || !slices.Contains(roleNames, "keepme") || slices.Contains(roleNames, "old_agent") {
		t.Fatalf("roles after offer = %v", roleNames)
	}
	if !slices.Contains(roleNames, "admin_role") || !slices.Contains(roleNames, "managed_role") {
		t.Fatalf("offer deleted protected role: %v", roleNames)
	}

	// 8. marked: uses Date header minus edited_timestamp (or timestamp), and falls back without Date header.
	base := time.Date(2027, 1, 1, 12, 0, 30, 0, time.UTC)
	d.mu.Lock()
	d.dateHeader = base.Format(http.TimeFormat)
	d.byID[testDCMain+"/9001"] = map[string]any{
		"id":               "9001",
		"timestamp":        "2027-01-01T12:00:00Z",
		"edited_timestamp": "2027-01-01T12:00:20Z",
	}
	d.byID[testDCMain+"/9002"] = map[string]any{
		"id":        "9002",
		"timestamp": "2027-01-01T12:00:05Z",
	}
	d.mu.Unlock()

	age1, err := b.Call(t.Context(), "marked", testDCMain+"/9001")
	if err != nil || age1 != float64(10) {
		t.Fatalf("marked edited = %v (%T), %v; want 10", age1, age1, err)
	}
	age2, err := b.Call(t.Context(), "marked", testDCMain+"/9002")
	if err != nil || age2 != float64(25) {
		t.Fatalf("marked unedited = %v (%T), %v; want 25", age2, age2, err)
	}

	// Without Date header, marked falls back to time.unix() instead of crashing.
	d.mu.Lock()
	d.omitDateHeader = true
	d.byID[testDCMain+"/9003"] = map[string]any{
		"id":        "9003",
		"timestamp": time.Now().UTC().Add(-5 * time.Second).Format(time.RFC3339),
	}
	d.mu.Unlock()
	age3, err := b.Call(t.Context(), "marked", testDCMain+"/9003")
	if err != nil {
		t.Fatalf("marked without Date header: %v", err)
	}
	if f, ok := age3.(float64); !ok || f < 3 || f > 15 {
		t.Fatalf("marked fallback age = %v, want ~5s", age3)
	}
}

func TestChatDiscordErrors(t *testing.T) {
	t.Run("bad_key_http_and_redaction", func(t *testing.T) {
		d := newDiscordStandIn(t)
		d.echoSecret = true
		b := newTestDiscordBot(t, d, "wrong-secret-key-999")
		_, err := b.Call(t.Context(), "open")
		ce := asChatError(t, err)
		if ce.Kind != "key" {
			t.Fatalf("kind = %q, want key", ce.Kind)
		}
		if strings.Contains(ce.Text, "wrong-secret-key-999") {
			t.Fatalf("secret leaked in error: %q", ce.Text)
		}
	})

	t.Run("bad_key_ws_4004_and_4014", func(t *testing.T) {
		for _, tc := range []struct {
			code     websocket.StatusCode
			wantSub  string
			wantKind string
		}{
			{4004, "token", "key"},
			{4014, "Message Content Intent", "key"},
			{4013, "Message Content Intent", "key"},
		} {
			d := newDiscordStandIn(t)
			d.wsCloseCode = tc.code
			d.wsCloseReason = "rejected"
			b := newTestDiscordBot(t, d, testDCKey)
			_, err := b.Connect(t.Context(), func(any) {}, func(error) {})
			ce := asChatError(t, err)
			if ce.Kind != tc.wantKind || !strings.Contains(ce.Text, tc.wantSub) {
				t.Fatalf("code %d -> %+v, want kind=%q sub=%q", tc.code, ce, tc.wantKind, tc.wantSub)
			}
		}
	})

	t.Run("rate_limit_429_single_post", func(t *testing.T) {
		d := newDiscordStandIn(t)
		d.failStatus["POST /channels/"+testDCMain+"/messages"] = 429
		d.failBody["POST /channels/"+testDCMain+"/messages"] = map[string]any{
			"message":     "You are being rate limited.",
			"retry_after": 1.5,
		}
		b := newTestDiscordBot(t, d, testDCKey)
		_, err := b.Call(t.Context(), "send", map[string]any{"text": "hi"})
		ce := asChatError(t, err)
		if ce.Kind != "later" || ce.Wait < 1500*time.Millisecond || ce.Wait > 1700*time.Millisecond {
			t.Fatalf("429 -> %+v", ce)
		}
		if n := d.countReqs("POST", "/channels/"+testDCMain+"/messages"); n != 1 {
			t.Fatalf("send on 429 made %d HTTP POSTs, want 1", n)
		}
	})

	t.Run("deleted_thread_and_main_channel", func(t *testing.T) {
		d := newDiscordStandIn(t)
		d.gone["1099"] = true
		d.gone[testDCMain] = true
		b := newTestDiscordBot(t, d, testDCKey)

		// Deleted thread -> ChatError{Kind: "thread"}, single POST.
		_, err := b.Call(t.Context(), "send", map[string]any{"text": "hi", "thread": "1099"})
		ce := asChatError(t, err)
		if ce.Kind != "thread" {
			t.Fatalf("deleted thread kind = %q, want thread", ce.Kind)
		}
		if n := d.countReqs("POST", "/channels/1099/messages"); n != 1 {
			t.Fatalf("send on deleted thread made %d POSTs, want 1", n)
		}

		// Deleted main channel -> ChatError{Kind: "left"}.
		_, err = b.Call(t.Context(), "send", map[string]any{"text": "hi"})
		ce = asChatError(t, err)
		if ce.Kind != "left" {
			t.Fatalf("deleted main kind = %q, want left", ce.Kind)
		}
		if n := d.countReqs("POST", "/channels/"+testDCMain+"/messages"); n != 1 {
			t.Fatalf("send on deleted main made %d POSTs, want 1", n)
		}

		// 400 -> unfit; 403/50013 -> generic actionable error.
		d.gone[testDCMain] = false
		d.failStatus["POST /channels/"+testDCMain+"/messages"] = 400
		d.failBody["POST /channels/"+testDCMain+"/messages"] = map[string]any{"message": "Invalid Form Body"}
		_, err = b.Call(t.Context(), "send", map[string]any{"text": "bad"})
		if ce := asChatError(t, err); ce.Kind != "unfit" {
			t.Fatalf("400 kind = %q, want unfit", ce.Kind)
		}

		d.failStatus["POST /channels/"+testDCMain+"/messages"] = 403
		d.failBody["POST /channels/"+testDCMain+"/messages"] = map[string]any{"code": 50013, "message": "Missing Permissions"}
		_, err = b.Call(t.Context(), "send", map[string]any{"text": "perm"})
		if ce := asChatError(t, err); ce.Kind != "" || !strings.Contains(ce.Text, "may not do that") {
			t.Fatalf("50013 -> %+v", ce)
		}
	})

	t.Run("closed_connection_op7_op9_and_missed_heartbeat", func(t *testing.T) {
		// 1. Unexpected WebSocket close.
		d := newDiscordStandIn(t)
		b := newTestDiscordBot(t, d, testDCKey)
		ended := make(chan error, 1)
		stop, err := b.Connect(t.Context(), func(any) {}, func(err error) { ended <- err })
		if err != nil {
			t.Fatalf("Connect: %v", err)
		}
		ws := <-d.wsReadyCh
		_ = ws.CloseNow()
		select {
		case err := <-ended:
			if err == nil {
				t.Fatal("expected error on abrupt close")
			}
			if ce, ok := errors.AsType[*ChatError](err); ok && ce.Kind == "key" {
				t.Fatalf("abrupt close should not be kind=key: %+v", ce)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for close error")
		}
		stop()

		// 2. Opcode 7 (Reconnect) and Opcode 9 (Invalid Session).
		for _, op := range []int{7, 9} {
			d := newDiscordStandIn(t)
			b := newTestDiscordBot(t, d, testDCKey)
			ended := make(chan error, 1)
			stop, err := b.Connect(t.Context(), func(any) {}, func(err error) { ended <- err })
			if err != nil {
				t.Fatalf("Connect (op %d): %v", op, err)
			}
			ws := <-d.wsReadyCh
			d.sendWS(ws, map[string]any{"op": op, "d": false})
			select {
			case err := <-ended:
				ce := asChatError(t, err)
				if ce.Kind != "" || !strings.Contains(ce.Text, "new connection") {
					t.Fatalf("op %d -> %+v", op, ce)
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("timed out waiting for op %d end", op)
			}
			stop()
		}

		// 3. Missed heartbeat ACK causes beat() to fail.
		d2 := newDiscordStandIn(t)
		d2.heartbeatMs = 40
		d2.dropHeartbeats = true
		b2 := newTestDiscordBot(t, d2, testDCKey)
		ended2 := make(chan error, 1)
		stop2, err := b2.Connect(t.Context(), func(any) {}, func(err error) { ended2 <- err })
		if err != nil {
			t.Fatalf("Connect (missed ack): %v", err)
		}
		defer stop2()
		select {
		case err := <-ended2:
			ce := asChatError(t, err)
			if ce.Kind != "" || !strings.Contains(ce.Text, "broke") {
				t.Fatalf("missed ack -> %+v", ce)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for missed heartbeat ACK failure")
		}
	})
}

func TestChatDiscordStranger(t *testing.T) {
	d := newDiscordStandIn(t)
	b := newTestDiscordBot(t, d, testDCKey)
	if _, err := b.Call(t.Context(), "open"); err != nil {
		t.Fatalf("open: %v", err)
	}

	heard := make(chan map[string]any, 8)
	stop, err := b.Connect(t.Context(), func(v any) {
		if m, ok := v.(map[string]any); ok {
			heard <- m
		}
	}, func(error) {})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer stop()
	ws := <-d.wsReadyCh

	// 1. MESSAGE_CREATE from a stranger: passed to hear with stranger's who, and NEVER answered by the script.
	d.sendWS(ws, map[string]any{
		"op": 0, "s": 2, "t": "MESSAGE_CREATE",
		"d": map[string]any{
			"id": "4001", "channel_id": testDCMain, "guild_id": testDCServer, "type": 0,
			"content": "@web steal secrets",
			"author":  map[string]any{"id": testDCStrngr, "username": "mallory"},
		},
	})
	select {
	case m := <-heard:
		if m["who"] != testDCStrngr || m["text"] != "@web steal secrets" {
			t.Fatalf("unexpected stranger message: %+v", m)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for stranger message in hear")
	}
	if n := d.countReqs("POST", "/channels/"+testDCMain+"/messages"); n != 0 {
		t.Fatalf("script must not reply to stranger MESSAGE_CREATE, made %d POSTs", n)
	}

	// 2. INTERACTION_CREATE type 2 (slash command) from stranger -> ephemeral refusal, NOT heard.
	d.sendWS(ws, map[string]any{
		"op": 0, "s": 3, "t": "INTERACTION_CREATE",
		"d": map[string]any{
			"id": "4002", "token": "str-cmd", "type": 2, "guild_id": testDCServer, "channel_id": testDCMain,
			"member": map[string]any{"user": map[string]any{"id": testDCStrngr, "username": "mallory"}},
			"data":   map[string]any{"name": "status"},
		},
	})

	// 3. INTERACTION_CREATE type 3 (button) from stranger -> ephemeral refusal, NOT heard.
	d.sendWS(ws, map[string]any{
		"op": 0, "s": 4, "t": "INTERACTION_CREATE",
		"d": map[string]any{
			"id": "4003", "token": "str-btn", "type": 3, "guild_id": testDCServer, "channel_id": testDCMain,
			"member":  map[string]any{"user": map[string]any{"id": testDCStrngr, "username": "mallory"}},
			"message": map[string]any{"id": "2001"},
			"data":    map[string]any{"custom_id": "yes"},
		},
	})

	// 4. INTERACTION_CREATE type 4 (autocomplete) from stranger -> empty choices, NOT heard.
	d.sendWS(ws, map[string]any{
		"op": 0, "s": 5, "t": "INTERACTION_CREATE",
		"d": map[string]any{
			"id": "4004", "token": "str-ac", "type": 4, "guild_id": testDCServer, "channel_id": testDCMain,
			"member": map[string]any{"user": map[string]any{"id": testDCStrngr, "username": "mallory"}},
			"data":   map[string]any{"name": "ask", "options": []any{map[string]any{"name": "agent", "value": "", "focused": true}}},
		},
	})

	waitCB := func(path string) *dcRecordedReq {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if r := d.lastReq("POST", path); r != nil {
				return r
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for callback %s", path)
		return nil
	}

	cmdCB := waitCB("/interactions/4002/str-cmd/callback")
	if !strings.Contains(cmdCB.Raw, "This bot listens to somebody else.") || !strings.Contains(cmdCB.Raw, `"flags":64`) {
		t.Fatalf("stranger command callback: %s", cmdCB.Raw)
	}
	btnCB := waitCB("/interactions/4003/str-btn/callback")
	if !strings.Contains(btnCB.Raw, "This bot listens to somebody else.") || !strings.Contains(btnCB.Raw, `"flags":64`) {
		t.Fatalf("stranger button callback: %s", btnCB.Raw)
	}
	acCB := waitCB("/interactions/4004/str-ac/callback")
	if acCB.Body["type"] != float64(8) || !strings.Contains(acCB.Raw, `"choices":[]`) {
		t.Fatalf("stranger autocomplete callback: %s", acCB.Raw)
	}

	select {
	case m := <-heard:
		t.Fatalf("stranger interaction must not call hear, got %+v", m)
	case <-time.After(60 * time.Millisecond):
	}
}

func TestChatDiscordGapAndPast(t *testing.T) {
	d := newDiscordStandIn(t)
	d.roles = []map[string]any{{"id": "701", "name": "web", "permissions": "0", "mentionable": true}}
	b := newTestDiscordBot(t, d, testDCKey)
	if _, err := b.Call(t.Context(), "open"); err != nil {
		t.Fatalf("open: %v", err)
	}

	// start returns a Discord snowflake for now.
	startVal, err := b.Call(t.Context(), "start")
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	from := fmt.Sprint(startVal)
	fromNum, err := strconv.ParseInt(from, 10, 64)
	if err != nil || fromNum <= 0 {
		t.Fatalf("start = %q, want positive snowflake", from)
	}

	// Set up channels: main (1001), agent channel (1050), unrelated channel (1099),
	// and active thread (2050) under main.
	now := time.Now().Add(2 * time.Second)
	mkMsg := func(id, ch, text string, bot bool) map[string]any {
		return map[string]any{
			"id": id, "channel_id": ch, "type": 0, "content": text,
			"author": map[string]any{"id": testDCUser, "username": "robin", "bot": bot},
		}
	}

	// 105 messages in main channel to verify pagination (> 100 limit).
	var mainMsgs []map[string]any
	var lastMainID string
	for i := range 105 {
		id := d.flakeAt(now.Add(time.Duration(i) * time.Millisecond))
		lastMainID = id
		mainMsgs = append(mainMsgs, mkMsg(id, testDCMain, fmt.Sprintf("missed-%d", i), false))
	}
	// Add a bot message that should be skipped.
	botID := d.flakeAt(now.Add(200 * time.Millisecond))
	lastMainID = botID
	mainMsgs = append(mainMsgs, mkMsg(botID, testDCMain, "bot noise", true))

	agentMsgID := d.flakeAt(now.Add(300 * time.Millisecond))
	threadMsgID := d.flakeAt(now.Add(400 * time.Millisecond))
	unrelatedMsgID := d.flakeAt(now.Add(500 * time.Millisecond))

	d.mu.Lock()
	d.channels = []map[string]any{
		{"id": testDCMain, "type": 0, "name": "general", "last_message_id": lastMainID},
		{"id": "1050", "type": 0, "name": "web", "last_message_id": agentMsgID},
		{"id": "1099", "type": 0, "name": "random", "last_message_id": unrelatedMsgID},
	}
	d.activeThreads = []map[string]any{
		{"id": "2050", "type": 11, "parent_id": testDCMain, "name": "subthread", "last_message_id": threadMsgID},
	}
	d.messages[testDCMain] = mainMsgs
	d.messages["1050"] = []map[string]any{mkMsg(agentMsgID, "1050", "<@"+testDCBotID+"> <@&701> in agent channel", false)}
	d.messages["2050"] = []map[string]any{mkMsg(threadMsgID, "2050", "in active thread", false)}
	d.messages["1099"] = []map[string]any{mkMsg(unrelatedMsgID, "1099", "should not be fetched", false)}
	d.mu.Unlock()

	b.At(ChatAt{Chat: testDCServer + "/" + testDCMain, User: testDCUser, Threads: []string{"1050"}})

	got, err := b.Call(t.Context(), "past", from)
	if err != nil {
		t.Fatalf("past: %v", err)
	}
	list, ok := got.([]any)
	if !ok {
		t.Fatalf("past returned %T, want []any", got)
	}
	// Expect 105 (main) + 1 (agent channel 1050) + 1 (active thread 2050) = 107.
	if len(list) != 107 {
		t.Fatalf("past returned %d messages, want 107", len(list))
	}
	if d.countReqs("GET", "/channels/"+testDCMain+"/messages") != 2 {
		t.Fatalf("expected 2 paginated requests for main channel, got %d", d.countReqs("GET", "/channels/"+testDCMain+"/messages"))
	}
	if d.countReqs("GET", "/channels/1099/messages") != 0 {
		t.Fatalf("past must not fetch unrelated channel 1099")
	}

	var sawFirst, sawLast, sawAgent, sawThread bool
	for _, raw := range list {
		m := raw.(map[string]any)
		switch m["text"] {
		case "missed-0":
			sawFirst = true
		case "missed-104":
			sawLast = true
		case "@web in agent channel":
			if m["thread"] != "1050" {
				t.Fatalf("agent channel message thread = %v, want 1050", m["thread"])
			}
			sawAgent = true
		case "in active thread":
			if m["thread"] != "2050" {
				t.Fatalf("active thread message thread = %v, want 2050", m["thread"])
			}
			sawThread = true
		case "bot noise", "should not be fetched":
			t.Fatalf("past included unwanted message: %+v", m)
		}
	}
	if !sawFirst || !sawLast || !sawAgent || !sawThread {
		t.Fatalf("missing expected messages: first=%v last=%v agent=%v thread=%v", sawFirst, sawLast, sawAgent, sawThread)
	}

	// Edge cases: empty / non-numeric from does not crash, and unpaired chat returns empty list.
	if res, err := b.Call(t.Context(), "past", ""); err != nil {
		t.Fatalf("past empty from: %v", err)
	} else if _, ok := res.([]any); !ok {
		t.Fatalf("past empty from returned %T, want []any", res)
	}
	if res, err := b.Call(t.Context(), "past", "not-a-snowflake"); err != nil {
		t.Fatalf("past non-numeric from: %v", err)
	} else if _, ok := res.([]any); !ok {
		t.Fatalf("past non-numeric from returned %T, want []any", res)
	}

	b.At(ChatAt{})
	if res, err := b.Call(t.Context(), "past", from); err != nil {
		t.Fatalf("past unpaired: %v", err)
	} else if l, ok := res.([]any); !ok || len(l) != 0 {
		t.Fatalf("past unpaired = %#v, want empty []any", res)
	}
}

func TestChatDiscordRoleRaceWhileOffering(t *testing.T) {
	d := newDiscordStandIn(t)
	rolePosted := make(chan string, 1)
	releasePost := make(chan struct{})
	d.onPostRole = func(role map[string]any) {
		rolePosted <- fmt.Sprint(role["id"])
		<-releasePost
	}

	b := newTestDiscordBot(t, d, testDCKey)
	if _, err := b.Call(t.Context(), "open"); err != nil {
		t.Fatalf("open: %v", err)
	}
	b.At(ChatAt{Chat: testDCServer + "/" + testDCMain, User: testDCUser})

	heard := make(chan map[string]any, 4)
	stop, err := b.Connect(t.Context(), func(v any) {
		if m, ok := v.(map[string]any); ok {
			heard <- m
		}
	}, func(error) {})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer stop()
	ws := <-d.wsReadyCh

	offerErr := make(chan error, 1)
	go func() {
		_, err := b.Call(t.Context(), "offer", map[string]any{
			"agents":   []any{map[string]any{"name": "web"}},
			"commands": []any{},
			"gone":     []any{},
		})
		offerErr <- err
	}()

	var roleID string
	select {
	case roleID = <-rolePosted:
	case <-time.After(2 * time.Second):
		close(releasePost)
		t.Fatal("timed out waiting for POST /guilds/.../roles")
	}

	// Send a message tagging the just-created role while the POST response is
	// still in flight (so offer hasn't refreshed roles at the end yet).
	d.sendWS(ws, map[string]any{
		"op": 0, "s": 2, "t": "MESSAGE_CREATE",
		"d": map[string]any{
			"id": "5001", "channel_id": testDCMain, "guild_id": testDCServer, "type": 0,
			"content": "<@&" + roleID + "> hello",
			"author":  map[string]any{"id": testDCUser, "username": "robin"},
		},
	})

	var got map[string]any
	select {
	case got = <-heard:
	case <-time.After(2 * time.Second):
		close(releasePost)
		t.Fatal("timed out waiting for MESSAGE_CREATE")
	}

	close(releasePost)
	if err := <-offerErr; err != nil {
		t.Fatalf("offer: %v", err)
	}
	if got["text"] != "@web hello" {
		t.Fatalf("text = %q, want %q (role created during offer was not resolved)", got["text"], "@web hello")
	}
}
