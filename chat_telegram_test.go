package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

const tgTestKey = "123456:TEST-FAKE-TOKEN-999"

func telegramChatSource(t *testing.T, serverURL string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("telegram", "telegram.lua"))
	if err != nil {
		t.Fatal(err)
	}
	host := strings.TrimPrefix(serverURL, "http://")
	src := strings.ReplaceAll(string(b), "https://api.telegram.org", serverURL)
	src = strings.ReplaceAll(src, `"api.telegram.org"`, `"`+host+`"`)
	return src
}

type tgCall struct {
	Method string
	Body   map[string]any
	Raw    string
}

type tgStandIn struct {
	t  *testing.T
	mu sync.Mutex

	key    string
	calls  []tgCall
	handle func(w http.ResponseWriter, r *http.Request, method string, body map[string]any)
}

func newTGStandIn(t *testing.T, handle func(w http.ResponseWriter, r *http.Request, method string, body map[string]any)) (*tgStandIn, *httptest.Server) {
	t.Helper()
	s := &tgStandIn{t: t, key: tgTestKey, handle: handle}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected Authorization header on Telegram request: %q", r.Header.Get("Authorization"))
		}
		method, ok := strings.CutPrefix(r.URL.Path, "/bot"+s.key+"/")
		if !ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":          false,
				"error_code":  401,
				"description": "Unauthorized",
			})
			return
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body for %s: %v", method, err)
			return
		}
		var body map[string]any
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Errorf("decode JSON body for %s (%q): %v", method, raw, err)
				return
			}
		}
		s.mu.Lock()
		s.calls = append(s.calls, tgCall{Method: method, Body: body, Raw: string(raw)})
		h := s.handle
		s.mu.Unlock()
		h(w, r, method, body)
	}))
	t.Cleanup(srv.Close)
	return s, srv
}

func (s *tgStandIn) takeCalls() []tgCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := slices.Clone(s.calls)
	s.calls = nil
	return out
}

func tgOK(w http.ResponseWriter, result any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
}

func tgErr(w http.ResponseWriter, code int, desc string, params map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	resp := map[string]any{"ok": false, "error_code": code, "description": desc}
	if params != nil {
		resp["parameters"] = params
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func newTGBot(t *testing.T, serverURL, key string) *Bot {
	t.Helper()
	b, err := NewBot(t.Context(), telegramChatSource(t, serverURL), key, "")
	if err != nil {
		t.Fatalf("NewBot: %v", err)
	}
	return b
}

func TestChatTelegramOpen(t *testing.T) {
	var me map[string]any
	_, srv := newTGStandIn(t, func(w http.ResponseWriter, _ *http.Request, method string, _ map[string]any) {
		if method != "getMe" {
			tgErr(w, 404, "Not Found", nil)
			return
		}
		tgOK(w, me)
	})
	bot := newTGBot(t, srv.URL, tgTestKey)

	for _, fn := range []string{"open", "poll", "send", "edit", "topic", "busy", "pressed", "offer"} {
		if !bot.Has(fn) {
			t.Errorf("bot.Has(%q) = false, want true", fn)
		}
	}

	// Topics enabled and users disallowed from creating topics -> no note.
	me = map[string]any{
		"id":                            int64(5678901234567),
		"is_bot":                        true,
		"first_name":                    "YardBot",
		"username":                      "yard_bot",
		"has_topics_enabled":            true,
		"allows_users_to_create_topics": false,
	}
	got, err := bot.Call(t.Context(), "open")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	m := got.(map[string]any)
	if m["id"] != "5678901234567" || m["name"] != "@yard_bot" || m["link"] != "https://t.me/yard_bot?start={code}" {
		t.Fatalf("open identity = %#v", m)
	}
	if m["topics"] != true || m["note"] != nil || m["toasts"] != true || m["text"] != int64(3600) {
		t.Fatalf("open flags = %#v", m)
	}
	style := m["style"].(map[string]any)
	if style["html"] != true {
		t.Fatalf("open style = %#v", style)
	}

	// Topics disabled -> note instructs enabling Threaded Mode and Disallow users.
	me = map[string]any{
		"id":                 99,
		"is_bot":             true,
		"username":           "yard_bot",
		"has_topics_enabled": false,
	}
	got, err = bot.Call(t.Context(), "open")
	if err != nil {
		t.Fatalf("open (no topics): %v", err)
	}
	m = got.(map[string]any)
	if m["topics"] != false || !strings.Contains(fmt.Sprint(m["note"]), "Threaded Mode") {
		t.Fatalf("open (no topics) = %#v", m)
	}

	// Topics enabled but users can create topics -> note instructs disabling user topic creation.
	me = map[string]any{
		"id":                            99,
		"is_bot":                        true,
		"username":                      "yard_bot",
		"has_topics_enabled":            true,
		"allows_users_to_create_topics": true,
	}
	got, err = bot.Call(t.Context(), "open")
	if err != nil {
		t.Fatalf("open (loose topics): %v", err)
	}
	m = got.(map[string]any)
	if m["topics"] != true || !strings.Contains(fmt.Sprint(m["note"]), "Disallow users to create new threads") || strings.Contains(fmt.Sprint(m["note"]), "Threaded Mode") {
		t.Fatalf("open (loose topics) = %#v", m)
	}

	// Missing username does not crash open.
	me = map[string]any{
		"id":                 99,
		"is_bot":             true,
		"first_name":         "Unnamed",
		"has_topics_enabled": true,
	}
	got, err = bot.Call(t.Context(), "open")
	if err != nil {
		t.Fatalf("open (no username): %v", err)
	}
	m = got.(map[string]any)
	if m["name"] != "Unnamed" || m["link"] != nil {
		t.Fatalf("open (no username) = %#v", m)
	}
}

func TestChatTelegramPoll(t *testing.T) {
	updates := []any{
		// Private text message with reply in a topic
		map[string]any{
			"update_id": 100,
			"message": map[string]any{
				"message_id":        10,
				"message_thread_id": 501,
				"from":              map[string]any{"id": int64(5000000001), "first_name": "Ann", "last_name": "Lee", "username": "ann"},
				"chat":              map[string]any{"id": int64(5000000001), "type": "private"},
				"text":              "@web fix it",
				"reply_to_message":  map[string]any{"message_id": 9},
			},
		},
		// Topic message whose reply_to_message is forum_topic_created -> should NOT set `to`
		map[string]any{
			"update_id": 101,
			"message": map[string]any{
				"message_id":        11,
				"message_thread_id": 501,
				"from":              map[string]any{"id": 77, "first_name": "Bob"},
				"chat":              map[string]any{"id": 77, "type": "private"},
				"text":              "in topic",
				"reply_to_message":  map[string]any{"message_id": 501, "forum_topic_created": map[string]any{"name": "web"}},
			},
		},
		// Photo with caption -> text=caption, other=true
		map[string]any{
			"update_id": 102,
			"message": map[string]any{
				"message_id": 12,
				"from":       map[string]any{"id": 77, "first_name": "Bob"},
				"chat":       map[string]any{"id": 77, "type": "private"},
				"caption":    "screenshot",
				"photo":      []any{map[string]any{"file_id": "abc"}},
			},
		},
		// Photo without caption -> text="", other=true
		map[string]any{
			"update_id": 103,
			"message": map[string]any{
				"message_id": 13,
				"from":       map[string]any{"id": 77, "first_name": "Bob"},
				"chat":       map[string]any{"id": 77, "type": "private"},
				"photo":      []any{map[string]any{"file_id": "def"}},
			},
		},
		// Callback query button press
		map[string]any{
			"update_id": 104,
			"callback_query": map[string]any{
				"id":   "cb-1",
				"from": map[string]any{"id": 77, "first_name": "Bob", "username": "bob"},
				"data": "key:1",
				"message": map[string]any{
					"message_id":        42,
					"message_thread_id": 501,
					"chat":              map[string]any{"id": 77, "type": "private"},
				},
			},
		},
		// Bot message -> ignored
		map[string]any{
			"update_id": 105,
			"message": map[string]any{
				"message_id": 14,
				"from":       map[string]any{"id": 999, "is_bot": true, "first_name": "OtherBot"},
				"chat":       map[string]any{"id": 999, "type": "private"},
				"text":       "from bot",
			},
		},
		// Topic service messages & pinned message -> ignored
		map[string]any{
			"update_id": 106,
			"message": map[string]any{
				"message_id":          15,
				"from":                map[string]any{"id": 77, "first_name": "Bob"},
				"chat":                map[string]any{"id": 77, "type": "private"},
				"forum_topic_created": map[string]any{"name": "web"},
			},
		},
		map[string]any{
			"update_id": 107,
			"message": map[string]any{
				"message_id":         16,
				"from":               map[string]any{"id": 77, "first_name": "Bob"},
				"chat":               map[string]any{"id": 77, "type": "private"},
				"forum_topic_edited": map[string]any{"name": "web2"},
			},
		},
		map[string]any{
			"update_id": 108,
			"message": map[string]any{
				"message_id":         17,
				"from":               map[string]any{"id": 77, "first_name": "Bob"},
				"chat":               map[string]any{"id": 77, "type": "private"},
				"forum_topic_closed": map[string]any{},
			},
		},
		map[string]any{
			"update_id": 109,
			"message": map[string]any{
				"message_id":           18,
				"from":                 map[string]any{"id": 77, "first_name": "Bob"},
				"chat":                 map[string]any{"id": 77, "type": "private"},
				"forum_topic_reopened": map[string]any{},
			},
		},
		map[string]any{
			"update_id": 110,
			"message": map[string]any{
				"message_id":     19,
				"from":           map[string]any{"id": 77, "first_name": "Bob"},
				"chat":           map[string]any{"id": 77, "type": "private"},
				"pinned_message": map[string]any{"message_id": 10},
			},
		},
		// Group chat message -> `chat` left unset
		map[string]any{
			"update_id": 111,
			"message": map[string]any{
				"message_id": 20,
				"from":       map[string]any{"id": 77, "first_name": "Bob"},
				"chat":       map[string]any{"id": -1001234567890, "type": "supergroup"},
				"text":       "in group",
			},
		},
	}

	var gotReq map[string]any
	_, srv := newTGStandIn(t, func(w http.ResponseWriter, _ *http.Request, method string, body map[string]any) {
		if method != "getUpdates" {
			tgErr(w, 404, "Not Found", nil)
			return
		}
		gotReq = body
		tgOK(w, updates)
	})

	bot := newTGBot(t, srv.URL, tgTestKey)
	got, err := bot.Call(t.Context(), "poll", "", int64(25))
	if err != nil {
		t.Fatalf("poll: %v", err)
	}
	if gotReq["offset"] != float64(0) || gotReq["timeout"] != float64(25) {
		t.Fatalf("getUpdates request = %#v", gotReq)
	}
	res := got.(map[string]any)
	if res["next"] != "112" {
		t.Fatalf("next = %v, want 112", res["next"])
	}
	msgs := res["messages"].([]any)
	if len(msgs) != 6 {
		t.Fatalf("got %d messages, want 6: %#v", len(msgs), msgs)
	}

	m0 := msgs[0].(map[string]any)
	if m0["who"] != "5000000001" || m0["name"] != "Ann Lee (@ann)" || m0["chat"] != "5000000001" || m0["thread"] != "501" || m0["message"] != "10" || m0["to"] != "9" || m0["text"] != "@web fix it" || m0["other"] != false {
		t.Fatalf("m0 = %#v", m0)
	}
	m1 := msgs[1].(map[string]any)
	if m1["to"] != nil || m1["text"] != "in topic" || m1["name"] != "Bob" {
		t.Fatalf("m1 (reply to forum_topic_created) = %#v", m1)
	}
	m2 := msgs[2].(map[string]any)
	if m2["text"] != "screenshot" || m2["other"] != true {
		t.Fatalf("m2 (caption) = %#v", m2)
	}
	m3 := msgs[3].(map[string]any)
	if m3["text"] != "" || m3["other"] != true {
		t.Fatalf("m3 (photo no caption) = %#v", m3)
	}
	m4 := msgs[4].(map[string]any)
	if m4["press"] != "cb-1" || m4["text"] != "key:1" || m4["message"] != "42" || m4["thread"] != "501" || m4["chat"] != "77" || m4["name"] != "Bob (@bob)" {
		t.Fatalf("m4 (callback_query) = %#v", m4)
	}
	m5 := msgs[5].(map[string]any)
	if m5["chat"] != nil || m5["who"] != "77" || m5["text"] != "in group" {
		t.Fatalf("m5 (group chat) = %#v", m5)
	}

	// Empty poll returns empty slice and preserves no next when offset was 0.
	updates = []any{}
	got, err = bot.Call(t.Context(), "poll", "", int64(5))
	if err != nil {
		t.Fatalf("empty poll: %v", err)
	}
	res = got.(map[string]any)
	if empty, ok := res["messages"].([]any); !ok || len(empty) != 0 {
		t.Fatalf("empty poll messages = %#v, want empty []any", res["messages"])
	}
	if res["next"] != nil {
		t.Fatalf("empty poll next = %#v, want nil", res["next"])
	}
}

func TestChatTelegramSendEditTopicBusyPressedOffer(t *testing.T) {
	failNextParse := false
	notModified := false
	st, srv := newTGStandIn(t, func(w http.ResponseWriter, _ *http.Request, method string, body map[string]any) {
		switch method {
		case "sendMessage":
			if failNextParse && body["parse_mode"] == "HTML" {
				failNextParse = false
				tgErr(w, 400, "Bad Request: can't parse entities: Unsupported start tag", nil)
				return
			}
			tgOK(w, map[string]any{"message_id": 700})
		case "editMessageText":
			if notModified {
				notModified = false
				tgErr(w, 400, "Bad Request: message is not modified: specified new message content and reply markup are exactly the same", nil)
				return
			}
			if failNextParse && body["parse_mode"] == "HTML" {
				failNextParse = false
				tgErr(w, 400, "Bad Request: can't parse entities", nil)
				return
			}
			tgOK(w, map[string]any{"message_id": 700})
		case "createForumTopic":
			tgOK(w, map[string]any{"message_thread_id": 808})
		case "sendChatAction", "answerCallbackQuery", "setMyCommands":
			tgOK(w, true)
		default:
			tgErr(w, 404, "Not Found", nil)
		}
	})

	bot := newTGBot(t, srv.URL, tgTestKey)
	bot.At(ChatAt{Chat: "5000000001", User: "5000000001", Threads: []string{"808"}})

	// 1. send: styled HTML, buttons, thread, reply_to, quiet, link preview disabled.
	id, err := bot.Call(t.Context(), "send", map[string]any{
		"text":   "<b>Done</b>",
		"plain":  "Done",
		"thread": "808",
		"to":     "10",
		"quiet":  true,
		"buttons": []any{
			[]any{
				map[string]any{"text": "Approve", "press": "yes"},
				map[string]any{"text": "Deny", "press": "no"},
			},
		},
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if id != "700" {
		t.Fatalf("send id = %v, want 700", id)
	}
	calls := st.takeCalls()
	if len(calls) != 1 || calls[0].Method != "sendMessage" {
		t.Fatalf("send calls = %+v", calls)
	}
	b := calls[0].Body
	if b["chat_id"] != float64(5000000001) || b["text"] != "<b>Done</b>" || b["parse_mode"] != "HTML" || b["disable_notification"] != true || b["message_thread_id"] != float64(808) {
		t.Fatalf("sendMessage body = %#v", b)
	}
	lpo := b["link_preview_options"].(map[string]any)
	if lpo["is_disabled"] != true {
		t.Fatalf("link_preview_options = %#v", lpo)
	}
	rp := b["reply_parameters"].(map[string]any)
	if rp["message_id"] != float64(10) || rp["allow_sending_without_reply"] != true {
		t.Fatalf("reply_parameters = %#v", rp)
	}
	rm := b["reply_markup"].(map[string]any)
	kb := rm["inline_keyboard"].([]any)
	row0 := kb[0].([]any)
	if len(row0) != 2 || row0[0].(map[string]any)["callback_data"] != "yes" {
		t.Fatalf("inline_keyboard = %#v", kb)
	}

	// 2. send: plain fallback on HTML parse error, plus omitted buttons (nil).
	failNextParse = true
	id, err = bot.Call(t.Context(), "send", map[string]any{
		"text":  "<bad>markup",
		"plain": "plain fallback",
	})
	if err != nil || id != "700" {
		t.Fatalf("send fallback: id=%v err=%v", id, err)
	}
	calls = st.takeCalls()
	if len(calls) != 2 {
		t.Fatalf("expected 2 attempts for parse fallback, got %d", len(calls))
	}
	if calls[0].Body["parse_mode"] != "HTML" || calls[1].Body["parse_mode"] != nil || calls[1].Body["text"] != "plain fallback" {
		t.Fatalf("fallback bodies = %#v / %#v", calls[0].Body, calls[1].Body)
	}

	// 3. send: force_reply via `answer` with multibyte UTF-8 truncation.
	longUTF8 := strings.Repeat("é", 80)
	if _, err := bot.Call(t.Context(), "send", map[string]any{
		"text":   "Reply to agent",
		"plain":  "Reply to agent",
		"answer": longUTF8,
	}); err != nil {
		t.Fatalf("send answer: %v", err)
	}
	calls = st.takeCalls()
	rm = calls[0].Body["reply_markup"].(map[string]any)
	placeholder := rm["input_field_placeholder"].(string)
	if rm["force_reply"] != true || !utf8.ValidString(placeholder) || utf8.RuneCountInString(placeholder) != 60 {
		t.Fatalf("force_reply markup = %#v (valid=%v runes=%d)", rm, utf8.ValidString(placeholder), utf8.RuneCountInString(placeholder))
	}

	// 4. edit: normal edit clearing buttons.
	if _, err := bot.Call(t.Context(), "edit", "700", map[string]any{
		"text":    "<b>Approved.</b>",
		"plain":   "Approved.",
		"buttons": []any{},
	}); err != nil {
		t.Fatalf("edit: %v", err)
	}
	calls = st.takeCalls()
	if len(calls) != 1 || calls[0].Method != "editMessageText" || calls[0].Body["message_id"] != float64(700) {
		t.Fatalf("edit call = %#v", calls)
	}
	if !strings.Contains(calls[0].Raw, `"inline_keyboard":[]`) {
		t.Fatalf("edit should clear keyboard with empty array, raw = %s", calls[0].Raw)
	}

	// 5. edit: "message is not modified" ignored cleanly.
	notModified = true
	if _, err := bot.Call(t.Context(), "edit", "700", map[string]any{
		"text":  "same",
		"plain": "same",
	}); err != nil {
		t.Fatalf("edit not modified should succeed, got: %v", err)
	}
	st.takeCalls()

	// 6. edit: parse error falls back to plain.
	failNextParse = true
	if _, err := bot.Call(t.Context(), "edit", "700", map[string]any{
		"text":  "<bad>",
		"plain": "plain edit",
	}); err != nil {
		t.Fatalf("edit parse fallback: %v", err)
	}
	calls = st.takeCalls()
	if len(calls) != 2 || calls[1].Body["text"] != "plain edit" || calls[1].Body["parse_mode"] != nil {
		t.Fatalf("edit parse fallback calls = %+v", calls)
	}

	// 7. topic: creates forum topic with UTF-8-safe 128-rune limit.
	longTopic := strings.Repeat("π", 150)
	tid, err := bot.Call(t.Context(), "topic", longTopic)
	if err != nil || tid != "808" {
		t.Fatalf("topic: tid=%v err=%v", tid, err)
	}
	calls = st.takeCalls()
	tname := calls[0].Body["name"].(string)
	if !utf8.ValidString(tname) || utf8.RuneCountInString(tname) != 128 {
		t.Fatalf("topic name valid=%v runes=%d", utf8.ValidString(tname), utf8.RuneCountInString(tname))
	}

	// 8. busy: with thread and without thread.
	if _, err := bot.Call(t.Context(), "busy", "808"); err != nil {
		t.Fatalf("busy with thread: %v", err)
	}
	if _, err := bot.Call(t.Context(), "busy", ""); err != nil {
		t.Fatalf("busy empty thread: %v", err)
	}
	calls = st.takeCalls()
	if calls[0].Body["action"] != "typing" || calls[0].Body["message_thread_id"] != float64(808) {
		t.Fatalf("busy(808) = %#v", calls[0].Body)
	}
	if calls[1].Body["action"] != "typing" || calls[1].Body["message_thread_id"] != nil {
		t.Fatalf("busy('') = %#v", calls[1].Body)
	}

	// 9. pressed: answers callback query, UTF-8 safe up to 190 runes, and empty text.
	if _, err := bot.Call(t.Context(), "pressed", "cb-1", strings.Repeat("✓", 210)); err != nil {
		t.Fatalf("pressed: %v", err)
	}
	if _, err := bot.Call(t.Context(), "pressed", "cb-2", ""); err != nil {
		t.Fatalf("pressed empty: %v", err)
	}
	calls = st.takeCalls()
	ptext := calls[0].Body["text"].(string)
	if calls[0].Body["callback_query_id"] != "cb-1" || !utf8.ValidString(ptext) || utf8.RuneCountInString(ptext) != 190 {
		t.Fatalf("pressed(cb-1) = %#v", calls[0].Body)
	}
	if calls[1].Body["callback_query_id"] != "cb-2" || calls[1].Body["text"] != "" {
		t.Fatalf("pressed(cb-2) = %#v", calls[1].Body)
	}

	// 10. offer: agents + commands, and empty offer sends JSON array `[]`.
	if _, err := bot.Call(t.Context(), "offer", map[string]any{
		"agents":   []any{map[string]any{"name": "web", "command": "web"}},
		"commands": []any{map[string]any{"name": "status", "about": "Show agent status"}},
		"gone":     []any{},
	}); err != nil {
		t.Fatalf("offer: %v", err)
	}
	if _, err := bot.Call(t.Context(), "offer", map[string]any{
		"agents":   []any{},
		"commands": []any{},
		"gone":     []any{},
	}); err != nil {
		t.Fatalf("offer empty: %v", err)
	}
	calls = st.takeCalls()
	cmds := calls[0].Body["commands"].([]any)
	scope := calls[0].Body["scope"].(map[string]any)
	if len(cmds) != 2 || cmds[0].(map[string]any)["command"] != "web" || cmds[1].(map[string]any)["command"] != "status" || scope["type"] != "chat" || scope["chat_id"] != float64(5000000001) {
		t.Fatalf("offer body = %#v", calls[0].Body)
	}
	if !strings.Contains(calls[1].Raw, `"commands":[]`) {
		t.Fatalf("empty offer must send commands:[], raw = %s", calls[1].Raw)
	}
}

func TestChatTelegramErrors(t *testing.T) {
	var mode string
	_, srv := newTGStandIn(t, func(w http.ResponseWriter, _ *http.Request, _ string, _ map[string]any) {
		switch mode {
		case "404":
			tgErr(w, 404, "Not Found "+tgTestKey, nil)
		case "429":
			tgErr(w, 429, "Too Many Requests: retry after 7", map[string]any{"retry_after": 7})
		case "429_default":
			tgErr(w, 429, "Too Many Requests", nil)
		case "429_zero":
			tgErr(w, 429, "Too Many Requests", map[string]any{"retry_after": 0})
		case "thread_not_found":
			tgErr(w, 400, "Bad Request: message thread not found", nil)
		case "topic_not_found":
			tgErr(w, 400, "Bad Request: TOPIC_DELETED / topic not found", nil)
		case "403":
			tgErr(w, 403, "Forbidden: bot was blocked by the user", nil)
		case "409_conflict":
			tgErr(w, 409, "Conflict: terminated by other getUpdates request", nil)
		case "409_webhook":
			tgErr(w, 409, "Conflict: can't use getUpdates method while webhook is active", nil)
		case "400_unfit":
			tgErr(w, 400, "Bad Request: message is too long", nil)
		case "502_html":
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(502)
			_, _ = w.Write([]byte("<html>Bad Gateway</html>"))
		case "drop":
			hj, ok := w.(http.Hijacker)
			if !ok {
				t.Error("ResponseWriter does not support Hijacker")
				return
			}
			conn, _, err := hj.Hijack()
			if err == nil {
				_ = conn.Close()
			}
		default:
			tgOK(w, map[string]any{"id": 1, "username": "yard_bot"})
		}
	})

	// 1. Bad key (401 from wrong key path -> ChatError{Kind: "key"}).
	badBot := newTGBot(t, srv.URL, "999999:WRONG-KEY-SECRET")
	_, err := badBot.Call(t.Context(), "open")
	var ce *ChatError
	if !errors.As(err, &ce) || ce.Kind != "key" {
		t.Fatalf("401 bad key: got %T %v, want *ChatError{Kind: key}", err, err)
	}
	if strings.Contains(err.Error(), "WRONG-KEY-SECRET") {
		t.Fatalf("401 error leaked key: %q", err.Error())
	}

	bot := newTGBot(t, srv.URL, tgTestKey)
	bot.At(ChatAt{Chat: "77", User: "77"})

	// 2. Bad key (404 -> ChatError{Kind: "key"}, secret redacted).
	mode = "404"
	_, err = bot.Call(t.Context(), "open")
	if !errors.As(err, &ce) || ce.Kind != "key" {
		t.Fatalf("404 bad key: got %T %v, want *ChatError{Kind: key}", err, err)
	}
	if strings.Contains(err.Error(), tgTestKey) {
		t.Fatalf("404 error leaked key: %q", err.Error())
	}

	// 3. 429 rate limit -> ChatError{Kind: "later"} with Wait.
	mode = "429"
	_, err = bot.Call(t.Context(), "send", map[string]any{"text": "hi", "plain": "hi"})
	if !errors.As(err, &ce) || ce.Kind != "later" || ce.Wait != 7*time.Second {
		t.Fatalf("429: got %#v (%v), want Kind=later Wait=7s", ce, err)
	}
	mode = "429_default"
	_, err = bot.Call(t.Context(), "send", map[string]any{"text": "hi", "plain": "hi"})
	if !errors.As(err, &ce) || ce.Kind != "later" || ce.Wait != time.Second {
		t.Fatalf("429 default wait: got %#v (%v), want Kind=later Wait=1s", ce, err)
	}
	mode = "429_zero"
	_, err = bot.Call(t.Context(), "send", map[string]any{"text": "hi", "plain": "hi"})
	if !errors.As(err, &ce) || ce.Kind != "later" || ce.Wait != 0 {
		t.Fatalf("429 zero wait: got %#v (%v), want Kind=later Wait=0", ce, err)
	}

	// 4. Deleted thread / topic (400 thread not found / topic not found -> ChatError{Kind: "thread"}).
	for _, m := range []string{"thread_not_found", "topic_not_found"} {
		mode = m
		_, err = bot.Call(t.Context(), "send", map[string]any{"text": "hi", "plain": "hi", "thread": "501"})
		if !errors.As(err, &ce) || ce.Kind != "thread" {
			t.Fatalf("%s: got %#v (%v), want Kind=thread", m, ce, err)
		}
	}

	// 5. 403 blocked / stopped -> ChatError{Kind: "left"}.
	mode = "403"
	_, err = bot.Call(t.Context(), "send", map[string]any{"text": "hi", "plain": "hi"})
	if !errors.As(err, &ce) || ce.Kind != "left" || !strings.Contains(ce.Text, "Start") {
		t.Fatalf("403: got %#v (%v), want Kind=left", ce, err)
	}

	// 6. 409 conflict -> ChatError{Kind: "taken"}.
	mode = "409_conflict"
	_, err = bot.Call(t.Context(), "poll", "", int64(5))
	if !errors.As(err, &ce) || ce.Kind != "taken" {
		t.Fatalf("409 conflict: got %#v (%v), want Kind=taken", ce, err)
	}

	// 7. 409 webhook -> ChatError{Kind: ""} explaining webhook.
	mode = "409_webhook"
	_, err = bot.Call(t.Context(), "poll", "", int64(5))
	if !errors.As(err, &ce) || ce.Kind != "" || !strings.Contains(strings.ToLower(ce.Text), "webhook") {
		t.Fatalf("409 webhook: got %#v (%v), want Kind='' with webhook text", ce, err)
	}

	// 8. 400 other -> ChatError{Kind: "unfit"}.
	mode = "400_unfit"
	_, err = bot.Call(t.Context(), "send", map[string]any{"text": "hi", "plain": "hi"})
	if !errors.As(err, &ce) || ce.Kind != "unfit" {
		t.Fatalf("400 unfit: got %#v (%v), want Kind=unfit", ce, err)
	}

	// 9. Non-JSON 502 response -> ChatError{Kind: ""}.
	mode = "502_html"
	_, err = bot.Call(t.Context(), "poll", "", int64(5))
	if !errors.As(err, &ce) || ce.Kind != "" {
		t.Fatalf("502 html: got %#v (%v), want Kind=''", ce, err)
	}

	// 10. Server closes the HTTP connection mid-request -> non-nil error without leaking key.
	mode = "drop"
	_, err = bot.Call(t.Context(), "poll", "", int64(5))
	if err == nil {
		t.Fatal("mid-request connection close succeeded, want error")
	}
	if strings.Contains(err.Error(), tgTestKey) {
		t.Fatalf("connection drop error leaked key: %q", err.Error())
	}
}

func TestChatTelegramStrangerAndAllowedChats(t *testing.T) {
	st, srv := newTGStandIn(t, func(w http.ResponseWriter, _ *http.Request, method string, _ map[string]any) {
		switch method {
		case "getUpdates":
			tgOK(w, []any{
				map[string]any{
					"update_id": 200,
					"message": map[string]any{
						"message_id": 1,
						"from":       map[string]any{"id": 888, "first_name": "Stranger", "username": "stranger"},
						"chat":       map[string]any{"id": 888, "type": "private"},
						"text":       "@web steal secrets",
					},
				},
				map[string]any{
					"update_id": 201,
					"message": map[string]any{
						"message_id": 2,
						"from":       map[string]any{"id": 999, "is_bot": true, "first_name": "SpamBot"},
						"chat":       map[string]any{"id": 999, "type": "private"},
						"text":       "bot spam",
					},
				},
			})
		default:
			t.Errorf("poll must not call %s on its own", method)
			tgErr(w, 500, "unexpected call", nil)
		}
	})

	// Restrict allowed_chats in the source and verify chat { … } does NOT filter by it.
	src := strings.Replace(telegramChatSource(t, srv.URL), "local allowed_chats = {}", `local allowed_chats = { "77" }`, 1)
	bot, err := NewBot(t.Context(), src, tgTestKey, "")
	if err != nil {
		t.Fatalf("NewBot: %v", err)
	}
	bot.At(ChatAt{Chat: "77", User: "77"})

	got, err := bot.Call(t.Context(), "poll", "", int64(5))
	if err != nil {
		t.Fatalf("poll: %v", err)
	}
	res := got.(map[string]any)
	msgs := res["messages"].([]any)
	if len(msgs) != 1 {
		t.Fatalf("got %d messages, want 1 (stranger returned, bot ignored): %#v", len(msgs), msgs)
	}
	m := msgs[0].(map[string]any)
	if m["who"] != "888" || m["name"] != "Stranger (@stranger)" || m["chat"] != "888" || m["text"] != "@web steal secrets" {
		t.Fatalf("stranger message = %#v", m)
	}
	// Must only have called getUpdates — never replied to the stranger itself.
	calls := st.takeCalls()
	if len(calls) != 1 || calls[0].Method != "getUpdates" {
		t.Fatalf("unexpected calls during stranger poll: %+v", calls)
	}
}

func TestChatTelegramMissedGapRecovery(t *testing.T) {
	// Simulate a queue of updates accumulated during a gap, delivered in small
	// batches as `poll` advances `next` across calls.
	var mu sync.Mutex
	queue := []map[string]any{
		{"update_id": 500, "message": map[string]any{"message_id": 1, "from": map[string]any{"id": 77, "first_name": "P"}, "chat": map[string]any{"id": 77, "type": "private"}, "text": "msg-1"}},
		{"update_id": 501, "message": map[string]any{"message_id": 2, "from": map[string]any{"id": 77, "first_name": "P"}, "chat": map[string]any{"id": 77, "type": "private"}, "text": "msg-2"}},
		{"update_id": 502, "message": map[string]any{"message_id": 3, "from": map[string]any{"id": 77, "first_name": "P"}, "chat": map[string]any{"id": 77, "type": "private"}, "text": "msg-3"}},
		{"update_id": 505, "message": map[string]any{"message_id": 4, "from": map[string]any{"id": 77, "first_name": "P"}, "chat": map[string]any{"id": 77, "type": "private"}, "text": "msg-4"}},
		{"update_id": 506, "message": map[string]any{"message_id": 5, "from": map[string]any{"id": 77, "first_name": "P"}, "chat": map[string]any{"id": 77, "type": "private"}, "text": "msg-5"}},
	}
	var seenOffsets []int
	_, srv := newTGStandIn(t, func(w http.ResponseWriter, _ *http.Request, method string, body map[string]any) {
		if method != "getUpdates" {
			tgErr(w, 404, "Not Found", nil)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		off := int(body["offset"].(float64))
		seenOffsets = append(seenOffsets, off)
		// Drop acknowledged updates (< offset), then return at most 2 at a time.
		queue = slices.DeleteFunc(queue, func(u map[string]any) bool { return u["update_id"].(int) < off })
		n := min(2, len(queue))
		batch := make([]any, n)
		for i := range n {
			batch[i] = queue[i]
		}
		tgOK(w, batch)
	})

	bot := newTGBot(t, srv.URL, tgTestKey)
	from := "500"
	var gotTexts []string
	for range 4 {
		res, err := bot.Call(t.Context(), "poll", from, int64(1))
		if err != nil {
			t.Fatalf("poll(from=%s): %v", from, err)
		}
		m := res.(map[string]any)
		for _, item := range m["messages"].([]any) {
			gotTexts = append(gotTexts, item.(map[string]any)["text"].(string))
		}
		if next, ok := m["next"].(string); ok && next != "" {
			from = next
		}
	}

	wantTexts := []string{"msg-1", "msg-2", "msg-3", "msg-4", "msg-5"}
	if !slices.Equal(gotTexts, wantTexts) {
		t.Fatalf("recovered texts = %q, want %q", gotTexts, wantTexts)
	}
	wantOffsets := []int{500, 502, 506, 507}
	if !slices.Equal(seenOffsets, wantOffsets) {
		t.Fatalf("poll offsets = %v, want %v", seenOffsets, wantOffsets)
	}
	if from != "507" {
		t.Fatalf("final next = %q, want 507", from)
	}
}
