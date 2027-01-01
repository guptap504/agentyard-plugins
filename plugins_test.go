package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type tripper func(*http.Request) (*http.Response, error)

func (f tripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func loadPlugin(t *testing.T, dir string) *Connector {
	t.Helper()
	name := filepath.Base(dir)
	b, err := os.ReadFile(filepath.Join(dir, name+".lua"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := Load(t.Context(), string(b))
	if err != nil {
		t.Fatalf("Load(%s): %v", dir, err)
	}
	return c
}

func standIn(t *testing.T, h http.HandlerFunc) *http.Client {
	t.Helper()
	return &http.Client{Transport: tripper(func(r *http.Request) (*http.Response, error) {
		clone := r.Clone(r.Context())
		clone.Header.Set("X-Host", r.URL.Host)
		if clone.Body == nil {
			clone.Body = http.NoBody
		}
		rec := httptest.NewRecorder()
		h(rec, clone)
		res := rec.Result()
		res.Request = r
		return res, nil
	})}
}

func callJSON(t *testing.T, c *Connector, client *http.Client, token, tool string, input any) string {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	out, err := c.Call(t.Context(), client, token, tool, raw)
	if err != nil {
		t.Fatalf("%s.%s(%s): %v", c.Name, tool, raw, err)
	}
	return out
}

func callErr(t *testing.T, c *Connector, client *http.Client, token, tool string, input any) string {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	out, err := c.Call(t.Context(), client, token, tool, raw)
	if err == nil {
		t.Fatalf("%s.%s(%s) succeeded with %q, want error", c.Name, tool, raw, out)
	}
	return err.Error()
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func readJSONBody(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	b, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("bad JSON body %q: %v", b, err)
	}
	return m
}

func TestGitHub(t *testing.T) {
	c := loadPlugin(t, "github")
	if c.API != 2 || c.MCP != "https://api.githubcopilot.com/mcp/" {
		t.Fatalf("unexpected github connector: api=%d mcp=%q", c.API, c.MCP)
	}
	if c.Sign.Kind != SignOAuth || c.Sign.Authorize != "https://github.com/login/oauth/authorize" || c.Sign.Token != "https://github.com/login/oauth/access_token" {
		t.Fatalf("unexpected github sign_in: %+v", c.Sign)
	}
	if !strings.Contains(c.Setup, "http://127.0.0.1") {
		t.Fatalf("github setup missing loopback callback URL: %q", c.Setup)
	}
}

func TestGmail(t *testing.T) {
	c := loadPlugin(t, "google/gmail")
	var lastRaw string
	client := standIn(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Host") != "gmail.googleapis.com" || r.Header.Get("Authorization") != "Bearer gm-tok" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/gmail/v1/users/me/messages":
			writeJSON(w, map[string]any{"resultSizeEstimate": 0})
		case r.Method == "GET" && r.URL.Path == "/gmail/v1/users/me/messages/m1":
			writeJSON(w, map[string]any{
				"id": "m1", "threadId": "t1",
				"payload": map[string]any{
					"headers": []any{
						map[string]any{"name": "From", "value": "ann@example.com"},
						map[string]any{"name": "Subject", "value": "Invoice"},
						map[string]any{"name": "Message-ID", "value": "<id1@example.com>"},
					},
					"parts": []any{
						map[string]any{"mimeType": "text/html", "body": map[string]any{
							"data": base64.RawURLEncoding.EncodeToString([]byte("<p>Hello <b>world</b></p>")),
						}},
						map[string]any{"filename": "inv.pdf", "mimeType": "application/pdf", "body": map[string]any{"size": 123}},
					},
				},
			})
		case r.Method == "POST" && r.URL.Path == "/gmail/v1/users/me/drafts":
			m := readJSONBody(t, r)
			msg := m["message"].(map[string]any)
			if msg["threadId"] != "t1" {
				t.Errorf("threadId = %v, want t1", msg["threadId"])
			}
			b, _ := base64.RawURLEncoding.DecodeString(msg["raw"].(string))
			lastRaw = string(b)
			writeJSON(w, map[string]any{"id": "d1"})
		case r.Method == "POST" && r.URL.Path == "/gmail/v1/users/me/messages/send":
			m := readJSONBody(t, r)
			b, _ := base64.RawURLEncoding.DecodeString(m["raw"].(string))
			lastRaw = string(b)
			writeJSON(w, map[string]any{"id": "s1"})
		default:
			w.WriteHeader(404)
		}
	})

	if out := callJSON(t, c, client, "gm-tok", "search", map[string]any{"query": "none"}); out != "[]" {
		t.Fatalf("empty search = %s, want []", out)
	}
	out := callJSON(t, c, client, "gm-tok", "read", map[string]any{"id": "m1"})
	if !strings.Contains(out, `"text":"Hello world"`) || !strings.Contains(out, `"name":"inv.pdf"`) {
		t.Fatalf("read = %s", out)
	}
	callJSON(t, c, client, "gm-tok", "draft", map[string]any{
		"to": []string{"ann@example.com"}, "text": "Thanks", "answers": "m1",
	})
	if !strings.Contains(lastRaw, "In-Reply-To: <id1@example.com>") || !strings.Contains(lastRaw, "Subject: Re: Invoice") {
		t.Fatalf("reply draft raw = %s", lastRaw)
	}
	callJSON(t, c, client, "gm-tok", "send", map[string]any{
		"to": []string{"Ann <ann@example.com>"}, "bcc": []string{"b@example.com"},
		"subject": "Grüße über sehr lange Betreffzeile mit Umlauten äöüß", "text": "Body",
	})
	if !strings.Contains(lastRaw, "=?UTF-8?B?") || !strings.Contains(lastRaw, "Bcc: b@example.com") {
		t.Fatalf("send raw = %s", lastRaw)
	}
	callErr(t, c, client, "gm-tok", "send", map[string]any{"to": []string{}, "text": "Hi"})
}

func TestGoogleDrive(t *testing.T) {
	c := loadPlugin(t, "google/google_drive")
	var mutated bool
	longText := "\xef\xbb\xbf" + strings.Repeat("é", 25000) // 50,000 UTF-8 bytes + BOM
	client := standIn(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Host") != "www.googleapis.com" || r.Header.Get("Authorization") != "Bearer gd-tok" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files":
			q := r.URL.Query().Get("q")
			if !strings.Contains(q, "trashed = false") || !strings.Contains(q, "(fullText contains 'a' or name contains 'b')") {
				t.Errorf("unexpected q = %q", q)
			}
			if r.URL.Query().Get("orderBy") != "" {
				t.Errorf("orderBy should be omitted for fullText, got %q", r.URL.Query().Get("orderBy"))
			}
			writeJSON(w, map[string]any{"files": []any{}})
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files/sc1":
			writeJSON(w, map[string]any{"id": "sc1", "shortcutDetails": map[string]any{"targetId": "doc1"}})
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files/doc1":
			writeJSON(w, map[string]any{"id": "doc1", "name": "Spec", "mimeType": "application/vnd.google-apps.document", "parents": []string{"p1"}})
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files/doc1/export":
			w.Header().Set("Content-Type", "text/markdown")
			_, _ = w.Write([]byte(longText))
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files/pdf1":
			writeJSON(w, map[string]any{"id": "pdf1", "name": "A.pdf", "mimeType": "application/pdf", "webViewLink": "https://drive.google.com/file/d/pdf1"})
		case r.Method == "PATCH" && r.URL.Path == "/drive/v3/files/doc1":
			mutated = true
			if r.URL.Query().Get("addParents") != "p2" || r.URL.Query().Get("removeParents") != "p1" {
				t.Errorf("move query = %v", r.URL.Query())
			}
			writeJSON(w, map[string]any{"id": "doc1", "name": "Spec2", "webViewLink": "https://drive.google.com/file/d/doc1"})
		default:
			w.WriteHeader(404)
		}
	})

	callJSON(t, c, client, "gd-tok", "search", map[string]any{"query": "fullText contains 'a' or name contains 'b'"})
	out := callJSON(t, c, client, "gd-tok", "read", map[string]any{"file": "sc1"})
	var got struct {
		Text string `json:"text"`
		Next int    `json:"next"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(got.Text, "\xef\xbb\xbf") || got.Next == 0 || len(got.Text)%2 != 0 {
		t.Fatalf("bad chunking: len=%d next=%d", len(got.Text), got.Next)
	}
	if msg := callErr(t, c, client, "gd-tok", "read", map[string]any{"file": "pdf1"}); !strings.Contains(msg, "drive.google.com") {
		t.Fatalf("pdf msg = %q", msg)
	}
	callErr(t, c, client, "gd-tok", "move", map[string]any{"file": "doc1", "name": "Wrong", "new_name": "Spec2"})
	if mutated {
		t.Fatal("move mutated despite wrong name")
	}
	callJSON(t, c, client, "gd-tok", "move", map[string]any{"file": "doc1", "name": "Spec", "new_name": "Spec2", "folder": "p2"})
	if !mutated {
		t.Fatal("move did not PATCH")
	}
	callErr(t, c, client, "gd-tok", "share", map[string]any{"file": "doc1", "name": "Spec", "email": "ann@example.com", "role": "owner"})
}

func TestGoogleCalendar(t *testing.T) {
	c := loadPlugin(t, "google/google_calendar")
	var mutated bool
	client := standIn(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Host") != "www.googleapis.com" || r.Header.Get("Authorization") != "Bearer gc-tok" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/calendar/v3/calendars/primary":
			writeJSON(w, map[string]any{"timeZone": "Europe/Berlin"})
		case r.Method == "POST" && r.URL.Path == "/calendar/v3/calendars/primary/events":
			m := readJSONBody(t, r)
			end := m["end"].(map[string]any)["date"]
			if end != "2028-03-01" {
				t.Errorf("leap day exclusive end = %v, want 2028-03-01", end)
			}
			writeJSON(w, map[string]any{
				"id": "e1", "summary": "Leap",
				"start": map[string]any{"date": "2028-02-29"}, "end": map[string]any{"date": "2028-03-01"},
			})
		case r.Method == "GET" && r.URL.Path == "/calendar/v3/calendars/primary/events/e1":
			writeJSON(w, map[string]any{
				"id": "e1", "summary": "Standup",
				"start": map[string]any{"dateTime": "2027-01-05T09:00:00Z"},
				"end":   map[string]any{"dateTime": "2027-01-05T09:30:00Z"},
				"attendees": []any{
					map[string]any{"email": "Ann@Example.com", "responseStatus": "accepted"},
					map[string]any{"email": "me@example.com", "self": true, "responseStatus": "needsAction"},
				},
			})
		case r.Method == "PATCH" && r.URL.Path == "/calendar/v3/calendars/primary/events/e1":
			mutated = true
			if r.URL.Query().Get("sendUpdates") != "all" {
				t.Errorf("sendUpdates = %q", r.URL.Query().Get("sendUpdates"))
			}
			writeJSON(w, map[string]any{
				"id": "e1", "summary": "Standup",
				"start": map[string]any{"dateTime": "2027-01-05T09:00:00Z"},
				"end":   map[string]any{"dateTime": "2027-01-05T09:30:00Z"},
			})
		case r.Method == "POST" && r.URL.Path == "/calendar/v3/freeBusy":
			writeJSON(w, map[string]any{"calendars": map[string]any{"primary": map[string]any{"busy": []any{}}}})
		default:
			w.WriteHeader(404)
		}
	})

	callErr(t, c, client, "gc-tok", "events", map[string]any{"from": "2027-01-05T09:00"})
	out := callJSON(t, c, client, "gc-tok", "create", map[string]any{"title": "Leap", "start": "2028-02-29", "end": "2028-02-29"})
	if !strings.Contains(out, `"end":"2028-02-29"`) {
		t.Fatalf("create = %s", out)
	}
	callErr(t, c, client, "gc-tok", "change", map[string]any{"id": "e1", "title": "Wrong", "where": "Room 1"})
	if mutated {
		t.Fatal("change mutated despite wrong title")
	}
	callJSON(t, c, client, "gc-tok", "change", map[string]any{
		"id": "e1", "title": "Standup", "remove_guests": []string{"ann@example.com"}, "add_guests": []string{"bob@example.com"},
	})
	callJSON(t, c, client, "gc-tok", "answer", map[string]any{"id": "e1", "title": "Standup", "answer": "yes"})
	callJSON(t, c, client, "gc-tok", "busy", map[string]any{"people": []string{"ann@example.com"}, "from": "2027-01-05", "to": "2027-01-05"})
}

func TestGoogleSheets(t *testing.T) {
	c := loadPlugin(t, "google/google_sheets")
	var calls int
	client := standIn(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("X-Host") != "sheets.googleapis.com" || r.Header.Get("Authorization") != "Bearer gs-tok" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/v4/spreadsheets/s1":
			writeJSON(w, map[string]any{
				"spreadsheetId": "s1", "spreadsheetUrl": "https://docs.google.com/spreadsheets/d/s1",
				"properties": map[string]any{"title": "Budget"},
				"sheets":     []any{map[string]any{"properties": map[string]any{"sheetId": 0, "title": "Ann's"}}},
			})
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/v4/spreadsheets/s1/values/"):
			if !strings.Contains(r.URL.RawPath+r.URL.Path, "Ann''s") {
				t.Errorf("tab quote missing in %s", r.URL.Path)
			}
			writeJSON(w, map[string]any{"range": "'Ann''s'!A1:B1", "values": []any{[]any{"Item", "=1+1"}}})
		case r.Method == "PUT" && strings.HasPrefix(r.URL.Path, "/v4/spreadsheets/s1/values/"):
			if r.URL.Query().Get("valueInputOption") != "USER_ENTERED" {
				t.Errorf("valueInputOption = %q", r.URL.Query().Get("valueInputOption"))
			}
			writeJSON(w, map[string]any{"updatedRange": "'Ann''s'!A2:B2", "updatedCells": 2})
		default:
			w.WriteHeader(404)
		}
	})

	before := calls
	for _, bad := range []string{"null", "[]", "[null]", "[[null]]", `{"a":1}`, "not json"} {
		callErr(t, c, client, "gs-tok", "write", map[string]any{"spreadsheet": "s1", "title": "Budget", "cells": "A1", "rows": bad})
	}
	if calls != before {
		t.Fatalf("bad rows made %d HTTP calls, want 0", calls-before)
	}
	out := callJSON(t, c, client, "gs-tok", "read", map[string]any{"spreadsheet": "https://docs.google.com/spreadsheets/d/s1/edit", "tab": "Ann's", "formulas": true})
	if !strings.Contains(out, `"=1+1"`) {
		t.Fatalf("read = %s", out)
	}
	callJSON(t, c, client, "gs-tok", "write", map[string]any{"spreadsheet": "s1", "title": "Budget", "cells": "A2", "rows": `[["Pen", 2]]`})
}

func TestGoogleDocs(t *testing.T) {
	c := loadPlugin(t, "google/google_docs")
	var mutated bool
	client := standIn(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Host") != "docs.googleapis.com" || r.Header.Get("Authorization") != "Bearer gdoc-tok" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/v1/documents/d1":
			writeJSON(w, map[string]any{
				"documentId": "d1", "title": "Plan", "revisionId": "rev-1",
				"tabs": []any{map[string]any{
					"tabProperties": map[string]any{"tabId": "t1", "title": "Main"},
					"documentTab": map[string]any{
						"body": map[string]any{"content": []any{
							map[string]any{"startIndex": 1, "endIndex": 12, "paragraph": map[string]any{
								"paragraphStyle": map[string]any{"namedStyleType": "HEADING_1"},
								"elements":       []any{map[string]any{"textRun": map[string]any{"content": "Overview\n"}}},
							}},
						}},
					},
				}},
			})
		case r.Method == "POST" && r.URL.Path == "/v1/documents/d1:batchUpdate":
			mutated = true
			m := readJSONBody(t, r)
			wc := m["writeControl"].(map[string]any)
			if wc["requiredRevisionId"] != "rev-1" {
				t.Errorf("requiredRevisionId = %v", wc["requiredRevisionId"])
			}
			writeJSON(w, map[string]any{"replies": []any{map[string]any{"replaceAllText": map[string]any{"occurrencesChanged": 0}}}})
		default:
			w.WriteHeader(404)
		}
	})

	out := callJSON(t, c, client, "gdoc-tok", "read", map[string]any{"document": "https://docs.google.com/document/d/d1/edit"})
	if !strings.Contains(out, `# Overview`) {
		t.Fatalf("read = %s", out)
	}
	callErr(t, c, client, "gdoc-tok", "append", map[string]any{"document": "d1", "title": "Wrong", "text": "Hi"})
	if mutated {
		t.Fatal("append mutated despite wrong title")
	}
	callJSON(t, c, client, "gdoc-tok", "append", map[string]any{"document": "d1", "title": "Plan", "text": "🎉 **bold**\n- item"})
	callErr(t, c, client, "gdoc-tok", "insert", map[string]any{"document": "d1", "title": "Plan", "after": "Missing", "text": "Hi"})
	callErr(t, c, client, "gdoc-tok", "replace_text", map[string]any{"document": "d1", "title": "Plan", "find": "Nothing", "with": "X"})
}

func TestGoogleSlides(t *testing.T) {
	c := loadPlugin(t, "google/google_slides")
	var mutated bool
	client := standIn(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Host") != "slides.googleapis.com" || r.Header.Get("Authorization") != "Bearer gsl-tok" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/v1/presentations/p1":
			writeJSON(w, map[string]any{
				"presentationId": "p1", "title": "Deck", "revisionId": "r1",
				"slides": []any{
					map[string]any{
						"objectId": "s1",
						"pageElements": []any{
							map[string]any{"objectId": "t1", "shape": map[string]any{
								"placeholder": map[string]any{"type": "TITLE"},
								"text":        map[string]any{"textElements": []any{map[string]any{"textRun": map[string]any{"content": "Intro\n"}}}},
							}},
							map[string]any{"objectId": "b1", "shape": map[string]any{
								"placeholder": map[string]any{"type": "BODY"},
								"text":        map[string]any{"textElements": []any{}},
							}},
						},
						"slideProperties": map[string]any{"notesPage": map[string]any{
							"notesProperties": map[string]any{"speakerNotesObjectId": "n1"},
							"pageElements":    []any{map[string]any{"objectId": "n1", "shape": map[string]any{"text": map[string]any{"textElements": []any{map[string]any{"textRun": map[string]any{"content": "Say hi\n"}}}}}}},
						}},
					},
				},
			})
		case r.Method == "POST" && r.URL.Path == "/v1/presentations/p1:batchUpdate":
			mutated = true
			m := readJSONBody(t, r)
			reqs := m["requests"].([]any)
			for _, req := range reqs {
				if _, hasDel := req.(map[string]any)["deleteText"]; hasDel {
					t.Errorf("should not deleteText on empty placeholder")
				}
			}
			writeJSON(w, map[string]any{})
		default:
			w.WriteHeader(404)
		}
	})

	out := callJSON(t, c, client, "gsl-tok", "read", map[string]any{"presentation": "p1"})
	if !strings.Contains(out, `"heading":"Intro"`) || !strings.Contains(out, `"notes":"Say hi"`) {
		t.Fatalf("read = %s", out)
	}
	callErr(t, c, client, "gsl-tok", "change_slide", map[string]any{"presentation": "p1", "title": "Deck", "slide": 1, "heading": "Wrong", "text": "Hi"})
	if mutated {
		t.Fatal("change_slide mutated despite wrong heading")
	}
	callJSON(t, c, client, "gsl-tok", "change_slide", map[string]any{"presentation": "p1", "title": "Deck", "slide": 1, "heading": "Intro", "text": "- bullet"})
	if !mutated {
		t.Fatal("change_slide did not batchUpdate")
	}
}

func TestOutlook(t *testing.T) {
	c := loadPlugin(t, "microsoft/outlook")
	var mutated bool
	client := standIn(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Host") != "graph.microsoft.com" || r.Header.Get("Authorization") != "Bearer ms-tok" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/v1.0/me/mailboxSettings/timeZone":
			writeJSON(w, map[string]any{"value": "Europe/Berlin"})
		case r.Method == "GET" && r.URL.Path == "/v1.0/me/mailFolders/inbox/messages":
			if r.URL.Query().Get("$search") == "" || r.URL.Query().Get("$orderby") != "" {
				t.Errorf("search_mail query = %v", r.URL.Query())
			}
			writeJSON(w, map[string]any{"value": []any{map[string]any{
				"id": "m1", "subject": "Q1", "bodyPreview": "Preview", "isRead": false,
				"from": map[string]any{"emailAddress": map[string]any{"name": "Ann", "address": "ann@example.com"}},
			}}})
		case r.Method == "GET" && r.URL.Path == "/v1.0/me/messages/m1":
			writeJSON(w, map[string]any{
				"id": "m1", "subject": "Q1",
				"body":        map[string]any{"contentType": "html", "content": "<p>Hello <b>Outlook</b></p>"},
				"attachments": []any{map[string]any{"name": "deck.pptx", "contentType": "application/vnd.ms-powerpoint", "size": 99}},
			})
		case r.Method == "POST" && r.URL.Path == "/v1.0/me/messages/m1/createReply":
			m := readJSONBody(t, r)
			if m["comment"] != "Line 1<br>a &lt; b" {
				t.Errorf("reply comment = %v", m["comment"])
			}
			writeJSON(w, map[string]any{"id": "d1", "webLink": "https://outlook.office.com/d1"})
		case r.Method == "POST" && r.URL.Path == "/v1.0/me/sendMail":
			w.WriteHeader(202)
		case r.Method == "POST" && r.URL.Path == "/v1.0/me/calendar/getSchedule":
			m := readJSONBody(t, r)
			st := m["startTime"].(map[string]any)
			if st["dateTime"] != "2027-01-05T03:30:00" || st["timeZone"] != "UTC" {
				t.Errorf("getSchedule startTime = %v, want bare UTC 2027-01-05T03:30:00", st)
			}
			writeJSON(w, map[string]any{"value": []any{map[string]any{
				"scheduleId": "ann@example.com",
				"scheduleItems": []any{map[string]any{
					"status": "busy",
					"start":  map[string]any{"dateTime": "2027-01-05T10:00:00.0000000"},
					"end":    map[string]any{"dateTime": "2027-01-05T11:00:00.0000000"},
				}},
			}}})
		case r.Method == "POST" && r.URL.Path == "/v1.0/me/events":
			m := readJSONBody(t, r)
			st := m["start"].(map[string]any)
			en := m["end"].(map[string]any)
			if m["isAllDay"] == true {
				if st["dateTime"] != "2028-02-29T00:00:00" || en["dateTime"] != "2028-03-01T00:00:00" {
					t.Errorf("all-day span = %v .. %v", st, en)
				}
			} else if st["dateTime"] != "2027-01-05T08:00:00" || st["timeZone"] != "UTC" {
				t.Errorf("timed start = %v", st)
			}
			writeJSON(w, map[string]any{"id": "ev1", "subject": m["subject"], "start": st, "end": en, "isAllDay": m["isAllDay"]})
		case r.Method == "GET" && r.URL.Path == "/v1.0/me/events/ev1":
			writeJSON(w, map[string]any{
				"id": "ev1", "subject": "Sync", "isOrganizer": false,
				"start": map[string]any{"dateTime": "2027-01-05T09:00:00"},
				"end":   map[string]any{"dateTime": "2027-01-05T10:00:00"},
			})
		case r.Method == "PATCH" && r.URL.Path == "/v1.0/me/events/ev1":
			mutated = true
			writeJSON(w, map[string]any{"id": "ev1", "subject": "Sync 2", "start": map[string]any{"dateTime": "2027-01-05T09:00:00"}, "end": map[string]any{"dateTime": "2027-01-05T10:00:00"}})
		case r.Method == "POST" && r.URL.Path == "/v1.0/me/events/ev1/accept":
			w.WriteHeader(202)
		case r.Method == "DELETE" && r.URL.Path == "/v1.0/me/events/ev1":
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	})

	out := callJSON(t, c, client, "ms-tok", "search_mail", map[string]any{"folder": "inbox", "query": "Q1"})
	if !strings.Contains(out, `"subject":"Q1"`) {
		t.Fatalf("search_mail = %s", out)
	}
	out = callJSON(t, c, client, "ms-tok", "read_mail", map[string]any{"id": "m1"})
	if !strings.Contains(out, `"text":"Hello Outlook"`) || !strings.Contains(out, `"name":"deck.pptx"`) {
		t.Fatalf("read_mail = %s", out)
	}
	callJSON(t, c, client, "ms-tok", "draft", map[string]any{"answers": "m1", "text": "Line 1\na < b"})
	callJSON(t, c, client, "ms-tok", "send", map[string]any{"to": []string{"ann@example.com"}, "subject": "Hi", "text": "Hello"})
	callErr(t, c, client, "ms-tok", "send", map[string]any{"text": "No recipients"})

	out = callJSON(t, c, client, "ms-tok", "busy", map[string]any{
		"people": []string{"ann@example.com"}, "from": "2027-01-05T09:00:00+05:30", "to": "2027-01-05T17:00:00+05:30",
	})
	if !strings.Contains(out, `"status":"busy"`) {
		t.Fatalf("busy = %s", out)
	}
	callJSON(t, c, client, "ms-tok", "create_event", map[string]any{"title": "Leap", "start": "2028-02-29", "end": "2028-02-29"})
	callJSON(t, c, client, "ms-tok", "create_event", map[string]any{"title": "Call", "start": "2027-01-05T09:00:00+01:00", "end": "2027-01-05T10:00:00+01:00", "meet": true})
	callErr(t, c, client, "ms-tok", "change_event", map[string]any{"id": "ev1", "title": "Wrong", "new_title": "Sync 2"})
	if mutated {
		t.Fatal("change_event mutated despite wrong title")
	}
	callJSON(t, c, client, "ms-tok", "change_event", map[string]any{"id": "ev1", "title": "Sync", "new_title": "Sync 2"})
	callJSON(t, c, client, "ms-tok", "answer_event", map[string]any{"id": "ev1", "title": "Sync", "answer": "yes"})
	callJSON(t, c, client, "ms-tok", "delete_event", map[string]any{"id": "ev1", "title": "Sync"})
}

func TestTeams(t *testing.T) {
	c := loadPlugin(t, "microsoft/teams")
	var posted bool
	client := standIn(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Host") != "graph.microsoft.com" || r.Header.Get("Authorization") != "Bearer tm-tok" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/v1.0/me/joinedTeams":
			writeJSON(w, map[string]any{"value": []any{map[string]any{"id": "t1", "displayName": "Engineering"}}})
		case r.Method == "GET" && r.URL.Path == "/v1.0/teams/t1":
			writeJSON(w, map[string]any{"id": "t1", "displayName": "Engineering"})
		case r.Method == "GET" && r.URL.Path == "/v1.0/teams/t1/channels/c1":
			writeJSON(w, map[string]any{"id": "c1", "displayName": "General"})
		case r.Method == "GET" && r.URL.Path == "/v1.0/teams/t1/channels/c1/messages":
			writeJSON(w, map[string]any{"value": []any{
				map[string]any{"id": "sys1", "messageType": "systemEventMessage", "body": map[string]any{"contentType": "html", "content": "<systemEventMessage/>"}},
				map[string]any{"id": "msg1", "messageType": "message", "from": map[string]any{"user": map[string]any{"displayName": "Ann"}}, "body": map[string]any{"contentType": "html", "content": "<p>Ship it</p>"}},
			}})
		case r.Method == "POST" && r.URL.Path == "/v1.0/teams/t1/channels/c1/messages":
			posted = true
			writeJSON(w, map[string]any{"id": "msg2", "webUrl": "https://teams.microsoft.com/msg2"})
		case r.Method == "GET" && r.URL.Path == "/v1.0/me/chats/ch1":
			writeJSON(w, map[string]any{"id": "ch1", "chatType": "oneOnOne", "members": []any{
				map[string]any{"displayName": "Bob"}, map[string]any{"displayName": "Ann"},
			}})
		case r.Method == "POST" && r.URL.Path == "/v1.0/me/chats/ch1/messages":
			posted = true
			writeJSON(w, map[string]any{"id": "cm1"})
		case r.Method == "POST" && r.URL.Path == "/v1.0/search/query":
			writeJSON(w, map[string]any{"value": []any{map[string]any{"hitsContainers": []any{map[string]any{
				"total": 1, "moreResultsAvailable": false,
				"hits": []any{map[string]any{"hitId": "h1", "summary": "<c0>deploy</c0> ready", "resource": map[string]any{"id": "msg1"}}},
			}}}}})
		default:
			w.WriteHeader(404)
		}
	})

	out := callJSON(t, c, client, "tm-tok", "channel_messages", map[string]any{"team": "t1", "channel": "c1"})
	if strings.Contains(out, "sys1") || !strings.Contains(out, `"text":"Ship it"`) {
		t.Fatalf("channel_messages = %s", out)
	}
	callErr(t, c, client, "tm-tok", "post_channel", map[string]any{"team": "t1", "team_name": "Wrong", "channel": "c1", "channel_name": "General", "text": "Hi"})
	callErr(t, c, client, "tm-tok", "send_chat", map[string]any{"chat": "ch1", "name": "Bob, Ann", "text": "Hi"})
	if posted {
		t.Fatal("posted despite wrong team or chat name")
	}
	callJSON(t, c, client, "tm-tok", "post_channel", map[string]any{"team": "t1", "team_name": "Engineering", "channel": "c1", "channel_name": "General", "text": "Hi"})
	callJSON(t, c, client, "tm-tok", "send_chat", map[string]any{"chat": "ch1", "name": "Ann, Bob", "text": "Hi"})
	out = callJSON(t, c, client, "tm-tok", "search", map[string]any{"query": "deploy"})
	if !strings.Contains(out, `"summary":"deploy ready"`) {
		t.Fatalf("search = %s", out)
	}
}

func TestOneDrive(t *testing.T) {
	c := loadPlugin(t, "microsoft/onedrive")
	var putCount int
	client := standIn(t, func(w http.ResponseWriter, r *http.Request) {
		host := r.Header.Get("X-Host")
		if host == "contoso-my.sharepoint.com" {
			// Cross-host redirect MUST NOT carry the Graph Authorization header.
			if r.Header.Get("Authorization") != "" {
				t.Errorf("Authorization leaked on cross-host redirect: %q", r.Header.Get("Authorization"))
				w.WriteHeader(401)
				return
			}
			w.Header().Set("Content-Type", "text/markdown")
			_, _ = w.Write([]byte("\xef\xbb\xbf# Notes"))
			return
		}
		if host != "graph.microsoft.com" || r.Header.Get("Authorization") != "Bearer od-tok" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/v1.0/me/drive/items/f1":
			writeJSON(w, map[string]any{
				"id": "f1", "name": "notes.md", "size": 10, "eTag": `"etag-1"`,
				"file": map[string]any{"mimeType": "text/markdown"}, "webUrl": "https://contoso-my.sharepoint.com/f1",
			})
		case r.Method == "GET" && r.URL.Path == "/v1.0/me/drive/items/f1/content":
			http.Redirect(w, r, "https://contoso-my.sharepoint.com/download?tempauth=abc", http.StatusFound)
		case r.Method == "GET" && r.URL.Path == "/v1.0/me/drive/root:/exists.md:":
			writeJSON(w, map[string]any{"id": "ex1"})
		case r.Method == "GET" && r.URL.Path == "/v1.0/me/drive/root:/err500.md:":
			w.WriteHeader(500)
			writeJSON(w, map[string]any{"error": map[string]any{"message": "internal failure request-404-id"}})
		case r.Method == "GET" && r.URL.Path == "/v1.0/me/drive/root:/fresh.md:":
			w.WriteHeader(404)
			writeJSON(w, map[string]any{"error": map[string]any{"message": "Item not found"}})
		case r.Method == "PUT" && r.URL.Path == "/v1.0/me/drive/root:/fresh.md:/content":
			putCount++
			writeJSON(w, map[string]any{"id": "new1", "name": "fresh.md", "webUrl": "https://contoso-my.sharepoint.com/new1"})
		case r.Method == "PUT" && r.URL.Path == "/v1.0/me/drive/items/f1/content":
			putCount++
			if r.Header.Get("If-Match") != `"etag-1"` {
				t.Errorf("If-Match = %q", r.Header.Get("If-Match"))
			}
			writeJSON(w, map[string]any{"id": "f1", "name": "notes.md"})
		default:
			w.WriteHeader(404)
		}
	})

	out := callJSON(t, c, client, "od-tok", "read", map[string]any{"file": "f1"})
	if !strings.Contains(out, `"text":"# Notes"`) {
		t.Fatalf("read via 302 redirect = %s", out)
	}
	callErr(t, c, client, "od-tok", "create", map[string]any{"name": "exists.md", "text": "hi"})
	if msg := callErr(t, c, client, "od-tok", "create", map[string]any{"name": "err500.md", "text": "hi"}); !strings.Contains(msg, "500") {
		t.Fatalf("500 with 404 in body should fail as 500, got: %q", msg)
	}
	if putCount != 0 {
		t.Fatalf("putCount = %d after failed creates, want 0", putCount)
	}
	callJSON(t, c, client, "od-tok", "create", map[string]any{"name": "fresh.md", "text": "hello"})
	callErr(t, c, client, "od-tok", "replace", map[string]any{"file": "f1", "name": "wrong.md", "text": "x"})
	callJSON(t, c, client, "od-tok", "replace", map[string]any{"file": "f1", "name": "notes.md", "text": "updated"})
	if putCount != 2 {
		t.Fatalf("putCount = %d, want 2", putCount)
	}
}

func TestSharePoint(t *testing.T) {
	c := loadPlugin(t, "microsoft/sharepoint")
	var mutated bool
	client := standIn(t, func(w http.ResponseWriter, r *http.Request) {
		host := r.Header.Get("X-Host")
		if host == "contoso.sharepoint.com" {
			if r.Header.Get("Authorization") != "" {
				t.Errorf("Authorization leaked on SharePoint redirect")
				w.WriteHeader(401)
				return
			}
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("Spec content"))
			return
		}
		if host != "graph.microsoft.com" || r.Header.Get("Authorization") != "Bearer sp-tok" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/v1.0/sites/contoso.sharepoint.com:/sites/Engineering":
			writeJSON(w, map[string]any{"id": "site1", "displayName": "Engineering", "webUrl": "https://contoso.sharepoint.com/sites/Engineering"})
		case r.Method == "GET" && r.URL.Path == "/v1.0/sites/site1/drives":
			writeJSON(w, map[string]any{"value": []any{map[string]any{"id": "drv1", "name": "Documents"}}})
		case r.Method == "GET" && r.URL.Path == "/v1.0/drives/drv1/items/it1":
			writeJSON(w, map[string]any{"id": "it1", "name": "spec.txt", "size": 12, "file": map[string]any{"mimeType": "text/plain"}})
		case r.Method == "GET" && r.URL.Path == "/v1.0/drives/drv1/items/it1/content":
			http.Redirect(w, r, "https://contoso.sharepoint.com/_layouts/15/download.aspx?t=1", http.StatusFound)
		case r.Method == "GET" && r.URL.Path == "/v1.0/sites/site1/lists":
			writeJSON(w, map[string]any{"value": []any{
				map[string]any{"id": "l1", "displayName": "Tasks", "list": map[string]any{"hidden": false, "template": "genericList"}},
				map[string]any{"id": "l2", "displayName": "Hidden", "list": map[string]any{"hidden": true}},
			}})
		case r.Method == "GET" && r.URL.Path == "/v1.0/sites/site1/lists/l1":
			writeJSON(w, map[string]any{"id": "l1", "displayName": "Tasks"})
		case r.Method == "GET" && r.URL.Path == "/v1.0/sites/site1/lists/l1/items/9":
			writeJSON(w, map[string]any{"id": "9", "fields": map[string]any{"Title": "Ship v1", "Status": "Open", "@odata.etag": "x", "ContentType": "Item"}})
		case r.Method == "PATCH" && r.URL.Path == "/v1.0/sites/site1/lists/l1/items/9/fields":
			mutated = true
			writeJSON(w, map[string]any{"Title": "Ship v1", "Status": "Done"})
		case r.Method == "DELETE" && r.URL.Path == "/v1.0/sites/site1/lists/l1/items/9":
			mutated = true
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	})

	siteURL := "https://contoso.sharepoint.com/sites/Engineering"
	out := callJSON(t, c, client, "sp-tok", "libraries", map[string]any{"site": siteURL})
	if !strings.Contains(out, `"name":"Documents"`) {
		t.Fatalf("libraries = %s", out)
	}
	out = callJSON(t, c, client, "sp-tok", "read_file", map[string]any{"library": "drv1", "file": "it1"})
	if !strings.Contains(out, `"text":"Spec content"`) {
		t.Fatalf("read_file = %s", out)
	}
	out = callJSON(t, c, client, "sp-tok", "lists", map[string]any{"site": siteURL})
	if strings.Contains(out, "Hidden") || !strings.Contains(out, "Tasks") {
		t.Fatalf("lists = %s", out)
	}
	callErr(t, c, client, "sp-tok", "update_item", map[string]any{"site": siteURL, "list": "l1", "list_name": "Tasks", "item": "9", "title": "Wrong", "fields": `{"Status":"Done"}`})
	if mutated {
		t.Fatal("update_item mutated despite wrong title")
	}
	out = callJSON(t, c, client, "sp-tok", "update_item", map[string]any{"site": siteURL, "list": "l1", "list_name": "Tasks", "item": "9", "title": "Ship v1", "fields": `{"Status":"Done"}`})
	if !strings.Contains(out, `"Status":"Done"`) {
		t.Fatalf("update_item = %s", out)
	}
	out = callJSON(t, c, client, "sp-tok", "delete_item", map[string]any{"site": siteURL, "list": "l1", "list_name": "Tasks", "item": "9", "title": "Ship v1"})
	if !strings.Contains(out, fmt.Sprintf("Deleted item %s", "9")) {
		t.Fatalf("delete_item = %s", out)
	}
}

func TestSlack(t *testing.T) {
	c := loadPlugin(t, "slack")
	var mutated bool
	var calls int
	client := standIn(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("X-Host") != "slack.com" || r.Header.Get("Authorization") != "Bearer sl-tok" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/conversations.list":
			writeJSON(w, map[string]any{
				"ok": true,
				"channels": []any{map[string]any{
					"id": "C123", "name": "general", "is_member": true, "num_members": 5,
					"topic": map[string]any{"value": "Team chat"},
				}},
			})
		case r.Method == "GET" && r.URL.Path == "/api/conversations.info":
			writeJSON(w, map[string]any{"ok": true, "channel": map[string]any{"id": "C123", "name": "general"}})
		case r.Method == "GET" && r.URL.Path == "/api/conversations.history":
			writeJSON(w, map[string]any{
				"ok": true, "has_more": false,
				"messages": []any{
					map[string]any{"ts": "1700000000.000100", "user": "U1", "text": "Hello", "reply_count": 2},
					map[string]any{"ts": "1700000000.000200", "user": "U1", "text": "Second"},
				},
			})
		case r.Method == "GET" && r.URL.Path == "/api/users.info":
			writeJSON(w, map[string]any{"ok": true, "user": map[string]any{"name": "ann", "profile": map[string]any{"display_name": "Ann"}}})
		case r.Method == "GET" && r.URL.Path == "/api/conversations.replies":
			writeJSON(w, map[string]any{"ok": true, "messages": []any{
				map[string]any{"ts": "1700000000.000100", "user": "U1", "text": "Hello"},
				map[string]any{"ts": "1700000001.000100", "user": "U1", "text": "Reply", "thread_ts": "1700000000.000100"},
			}})
		case r.Method == "GET" && r.URL.Path == "/api/search.messages":
			if r.URL.Query().Get("query") == "botfail" {
				writeJSON(w, map[string]any{"ok": false, "error": "not_allowed_token_type"})
				return
			}
			writeJSON(w, map[string]any{"ok": true, "messages": map[string]any{
				"total": 1,
				"matches": []any{map[string]any{
					"channel": map[string]any{"id": "C123", "name": "general"},
					"ts": "1700000000.000100", "username": "ann", "text": "invoice", "permalink": "https://slack.com/p1",
				}},
			}})
		case r.Method == "POST" && r.URL.Path == "/api/chat.postMessage":
			mutated = true
			m := readJSONBody(t, r)
			writeJSON(w, map[string]any{"ok": true, "channel": m["channel"], "ts": "1700000002.000100"})
		case r.Method == "POST" && r.URL.Path == "/api/reactions.add":
			mutated = true
			m := readJSONBody(t, r)
			if m["name"] != "thumbsup" {
				t.Errorf("emoji name = %v, want thumbsup", m["name"])
			}
			writeJSON(w, map[string]any{"ok": true})
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	})

	out := callJSON(t, c, client, "sl-tok", "channels", map[string]any{})
	if !strings.Contains(out, `"name":"general"`) {
		t.Fatalf("channels = %s", out)
	}
	out = callJSON(t, c, client, "sl-tok", "messages", map[string]any{"channel": "C123"})
	if !strings.Contains(out, `"by":"Ann"`) {
		t.Fatalf("messages = %s", out)
	}
	out = callJSON(t, c, client, "sl-tok", "thread", map[string]any{"channel": "C123", "ts": "1700000000.000100"})
	if !strings.Contains(out, `"text":"Reply"`) {
		t.Fatalf("thread = %s", out)
	}
	if msg := callErr(t, c, client, "sl-tok", "search", map[string]any{"query": "botfail"}); !strings.Contains(msg, "User token") {
		t.Fatalf("bot token search err = %q", msg)
	}
	out = callJSON(t, c, client, "sl-tok", "search", map[string]any{"query": "invoice"})
	if !strings.Contains(out, `"total":1`) {
		t.Fatalf("search = %s", out)
	}

	before := calls
	callErr(t, c, client, "sl-tok", "messages", map[string]any{"channel": "../bad"})
	callErr(t, c, client, "sl-tok", "thread", map[string]any{"channel": "C123", "ts": "not-a-ts"})
	if calls != before {
		t.Fatalf("bad ids made %d HTTP calls, want 0", calls-before)
	}

	callErr(t, c, client, "sl-tok", "post", map[string]any{"channel": "C123", "channel_name": "wrong", "text": "Hi"})
	if mutated {
		t.Fatal("post mutated despite wrong channel_name")
	}
	callJSON(t, c, client, "sl-tok", "post", map[string]any{"channel": "C123", "channel_name": "general", "text": "Hi"})
	callJSON(t, c, client, "sl-tok", "reply", map[string]any{"channel": "C123", "channel_name": "general", "ts": "1700000000.000100", "text": "On it"})
	callJSON(t, c, client, "sl-tok", "react", map[string]any{"channel": "C123", "channel_name": "general", "ts": "1700000000.000100", "emoji": ":thumbsup:"})
}

func TestDiscord(t *testing.T) {
	c := loadPlugin(t, "discord")
	var mutated bool
	var calls int
	client := standIn(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("X-Host") != "discord.com" || r.Header.Get("Authorization") != "Bot disc-tok" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/v10/users/@me/guilds":
			writeJSON(w, []any{map[string]any{"id": "100", "name": "DevServer"}})
		case r.Method == "GET" && r.URL.Path == "/api/v10/guilds/100/channels":
			writeJSON(w, []any{map[string]any{"id": "200", "name": "general", "type": 0, "topic": "Chat"}})
		case r.Method == "GET" && r.URL.Path == "/api/v10/channels/200":
			writeJSON(w, map[string]any{"id": "200", "name": "general", "type": 0})
		case r.Method == "GET" && r.URL.Path == "/api/v10/channels/200/messages":
			writeJSON(w, []any{map[string]any{
				"id": "300", "content": "Hello Discord", "timestamp": "2026-01-01T00:00:00Z",
				"author": map[string]any{"username": "ann", "global_name": "Ann"},
			}})
		case r.Method == "GET" && r.URL.Path == "/api/v10/channels/200/messages/300":
			writeJSON(w, map[string]any{"id": "300", "content": "Hello Discord"})
		case r.Method == "POST" && r.URL.Path == "/api/v10/channels/200/messages":
			mutated = true
			writeJSON(w, map[string]any{"id": "301", "channel_id": "200"})
		case r.Method == "PUT" && strings.HasPrefix(r.URL.Path, "/api/v10/channels/200/messages/300/reactions/"):
			mutated = true
			w.WriteHeader(204)
		case r.Method == "DELETE" && r.URL.Path == "/api/v10/channels/200/messages/300":
			mutated = true
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	})

	out := callJSON(t, c, client, "disc-tok", "servers", map[string]any{})
	if !strings.Contains(out, `"name":"DevServer"`) {
		t.Fatalf("servers = %s", out)
	}
	out = callJSON(t, c, client, "disc-tok", "channels", map[string]any{"server": "100"})
	if !strings.Contains(out, `"kind":"text"`) {
		t.Fatalf("channels = %s", out)
	}
	out = callJSON(t, c, client, "disc-tok", "messages", map[string]any{"channel": "200"})
	if !strings.Contains(out, `"by":"Ann (@ann)"`) {
		t.Fatalf("messages = %s", out)
	}

	before := calls
	callErr(t, c, client, "disc-tok", "channels", map[string]any{"server": "../bad"})
	callErr(t, c, client, "disc-tok", "post", map[string]any{"channel": "200", "channel_name": "general", "text": strings.Repeat("a", 2001)})
	if calls != before {
		t.Fatalf("invalid inputs made %d HTTP calls, want 0", calls-before)
	}

	callErr(t, c, client, "disc-tok", "post", map[string]any{"channel": "200", "channel_name": "wrong", "text": "Hi"})
	callErr(t, c, client, "disc-tok", "delete_message", map[string]any{"channel": "200", "channel_name": "general", "message": "300", "text": "Wrong text"})
	if mutated {
		t.Fatal("mutated despite wrong channel_name or message text")
	}

	callJSON(t, c, client, "disc-tok", "post", map[string]any{"channel": "200", "channel_name": "general", "text": "Hi"})
	callJSON(t, c, client, "disc-tok", "reply", map[string]any{"channel": "200", "channel_name": "general", "message": "300", "text": "Replying"})
	callJSON(t, c, client, "disc-tok", "react", map[string]any{"channel": "200", "channel_name": "general", "message": "300", "emoji": "👍"})
	callJSON(t, c, client, "disc-tok", "delete_message", map[string]any{"channel": "200", "channel_name": "general", "message": "300", "text": "Hello Discord"})
}

func TestTelegram(t *testing.T) {
	c := loadPlugin(t, "telegram")
	const tok = "123456:ABC-DEF1234"
	var mutated bool
	var calls int
	client := standIn(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("X-Host") != "api.telegram.org" || r.Header.Get("Authorization") != "" {
			w.WriteHeader(401)
			return
		}
		method, ok := strings.CutPrefix(r.URL.Path, "/bot"+tok+"/")
		if !ok {
			w.WriteHeader(404)
			return
		}
		switch {
		case r.Method == "GET" && method == "getMe":
			writeJSON(w, map[string]any{"ok": true, "result": map[string]any{"id": 99, "first_name": "YardBot", "username": "yard_bot"}})
		case r.Method == "GET" && method == "getChat":
			cid := r.URL.Query().Get("chat_id")
			if cid == "-100999" {
				w.WriteHeader(400)
				writeJSON(w, map[string]any{"ok": false, "description": "Bad Request: chat not found " + tok})
				return
			}
			writeJSON(w, map[string]any{"ok": true, "result": map[string]any{
				"id": -1001234, "type": "supergroup", "title": "Alerts", "description": "Ops alerts",
			}})
		case r.Method == "POST" && method == "sendMessage":
			mutated = true
			m := readJSONBody(t, r)
			if m["text"] != "Deploy done" {
				t.Errorf("text = %v", m["text"])
			}
			writeJSON(w, map[string]any{"ok": true, "result": map[string]any{"message_id": 42, "chat": map[string]any{"id": -1001234}}})
		case r.Method == "POST" && method == "sendPhoto":
			mutated = true
			writeJSON(w, map[string]any{"ok": true, "result": map[string]any{"message_id": 43, "chat": map[string]any{"id": -1001234}}})
		case r.Method == "POST" && method == "editMessageText":
			mutated = true
			writeJSON(w, map[string]any{"ok": true, "result": map[string]any{"message_id": 42, "chat": map[string]any{"id": -1001234}}})
		case r.Method == "POST" && method == "deleteMessage":
			mutated = true
			writeJSON(w, map[string]any{"ok": true, "result": true})
		default:
			t.Errorf("unexpected %s %s", r.Method, method)
			w.WriteHeader(404)
		}
	})

	out := callJSON(t, c, client, tok, "me", map[string]any{})
	if !strings.Contains(out, `"username":"@yard_bot"`) || strings.Contains(out, tok) {
		t.Fatalf("me = %s", out)
	}
	out = callJSON(t, c, client, tok, "chat", map[string]any{"chat": "-1001234"})
	if !strings.Contains(out, `"name":"Alerts"`) {
		t.Fatalf("chat = %s", out)
	}
	msg := callErr(t, c, client, tok, "chat", map[string]any{"chat": "-100999"})
	if !strings.Contains(msg, "chat not found") || strings.Contains(msg, tok) {
		t.Fatalf("telegram error = %q (must extract description and hide token)", msg)
	}

	before := calls
	callErr(t, c, client, tok, "chat", map[string]any{"chat": "../bad"})
	callErr(t, c, client, tok, "send_photo", map[string]any{"chat": "-1001234", "chat_name": "Alerts", "photo": "http://insecure.example/a.png"})
	if calls != before {
		t.Fatalf("invalid inputs made %d HTTP calls, want 0", calls-before)
	}

	callErr(t, c, client, tok, "send", map[string]any{"chat": "-1001234", "chat_name": "Wrong", "text": "Deploy done"})
	if mutated {
		t.Fatal("send mutated despite wrong chat_name")
	}
	out = callJSON(t, c, client, tok, "send", map[string]any{"chat": "-1001234", "chat_name": "Alerts", "text": "Deploy done", "reply_to": 41, "silent": true})
	if !strings.Contains(out, `"message":42`) {
		t.Fatalf("send = %s", out)
	}
	callJSON(t, c, client, tok, "send_photo", map[string]any{"chat": "-1001234", "chat_name": "Alerts", "photo": "https://example.com/chart.png", "caption": "Metrics"})
	callJSON(t, c, client, tok, "edit", map[string]any{"chat": "-1001234", "chat_name": "Alerts", "message": 42, "text": "Updated"})
	out = callJSON(t, c, client, tok, "delete", map[string]any{"chat": "-1001234", "chat_name": "Alerts", "message": 42})
	if out != "Deleted message 42" {
		t.Fatalf("delete = %q", out)
	}

	// Verify optional allowed_chats whitelist blocks non-whitelisted ids before any HTTP call.
	raw, err := os.ReadFile(filepath.Join("telegram", "telegram.lua"))
	if err != nil {
		t.Fatal(err)
	}
	restrictedSrc := strings.Replace(string(raw), "local allowed_chats = {}", `local allowed_chats = { -1001234, "@MyChannel" }`, 1)
	rc, err := Load(t.Context(), restrictedSrc)
	if err != nil {
		t.Fatal(err)
	}
	before = calls
	if msg := callErr(t, rc, client, tok, "send", map[string]any{"chat": "999999", "chat_name": "Other", "text": "Nope"}); !strings.Contains(msg, "not in allowed_chats") {
		t.Fatalf("whitelist err = %q", msg)
	}
	if calls != before {
		t.Fatalf("non-whitelisted chat made %d HTTP calls, want 0", calls-before)
	}
	callJSON(t, rc, client, tok, "chat", map[string]any{"chat": "-1001234"})
	callJSON(t, rc, client, tok, "chat", map[string]any{"chat": "@mychannel"})
}
