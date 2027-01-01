// Support types and helpers bridging agentyard's runtime files (synced from
// guptap504/agentyard@4bf494e8, api = 5) for standalone validation, publishing,
// and testing in this repository.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"runtime/debug"
	"strings"
)

var errNewer = errors.New("it needs a newer agentyard")

func goSafe(fn func()) {
	go func() {
		defer func() {
			if p := recover(); p != nil {
				fmt.Fprintf(os.Stderr, "panic: %v\n%s", p, debug.Stack())
			}
		}()
		fn()
	}()
}

func hash(source string) string {
	sum := sha256.Sum256([]byte(source))
	return hex.EncodeToString(sum[:])
}

type Problem struct {
	Line int    `json:"line,omitempty"`
	Col  int    `json:"col,omitempty"`
	Text string `json:"text"`
}

type Tried struct {
	Text     string    `json:"text,omitempty"`
	Problem  *Problem  `json:"problem,omitempty"`
	Printed  []string  `json:"printed,omitempty"`
	Requests []Request `json:"requests,omitempty"`
}

type Request struct {
	Method  string `json:"method"`
	Address string `json:"address"`
	Status  int    `json:"status,omitempty"`
	Millis  int64  `json:"millis"`
	Answer  string `json:"answer,omitempty"`
	Error   string `json:"error,omitempty"`
}

const (
	maxPrinted  = 200
	maxPrint    = 2000
	maxAnswered = 6000
)

// Validate checks every plugin in dir as agentyard reads them, without writing
// any files.
func Validate(ctx context.Context, dir string) (int, error) {
	list, _, broken, err := folder(dir, func(src string) (*Connector, error) { return Load(ctx, src) })
	if err != nil {
		return 0, err
	}
	if len(broken) > 0 {
		return 0, errors.New(strings.Join(broken, "\n"))
	}
	if len(list) == 0 {
		return 0, fmt.Errorf("there are no plugins in %s", dir)
	}
	return len(list), nil
}

// Call runs a tool as agentyard does. client is the test's, and token what it
// signs in with.
func (c *Connector) Call(ctx context.Context, client *http.Client, token, tool string, input json.RawMessage) (string, error) {
	t, ok := c.Tool(tool)
	if !ok {
		return "", fmt.Errorf("no tool %s", tool)
	}
	in, err := t.arguments(input)
	if err != nil {
		return "", err
	}
	var auth func(*http.Request) error
	switch c.Sign.Kind {
	case SignKey:
		auth = func(r *http.Request) error { c.Sign.put(r, token); return nil }
	case SignOAuth:
		auth = func(r *http.Request) error { r.Header.Set("Authorization", "Bearer "+token); return nil }
	}
	x, err := newRun(ctx, &caller{c: c, tool: t, client: client, auth: auth, secret: []string{token}})
	if err != nil {
		return "", err
	}
	return x.call(c.source, in)
}
