// Synced from guptap504/agentyard@4bf494e8 (chat-services, api = 5, internal/connectors/talk.go).
package main

import "errors"

// ChatOwn is Connector.Chat of a script with chat { … }. Before api = 5 a
// script named a chat that agentyard had built in. Such a one still loads, and
// its chat works again once it's updated.
const ChatOwn = "own"

func (c *Connector) checkChat() error {
	switch {
	case c.Chat == "" || c.chatHas != nil:
		return nil
	case c.API == 4 && c.Sign.Kind == SignKey:
		return nil
	}
	return errors.New("chat is a block of its own, with functions: chat { … }")
}
