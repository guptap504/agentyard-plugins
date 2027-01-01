// Synced from guptap504/agentyard (chat-channels, api = 4, internal/connectors/talk.go).
package main

import (
	"errors"
	"fmt"
	"slices"
)

// ChatTelegram is the one chat service there is.
const ChatTelegram = "telegram"

const telegramHost = "api.telegram.org"

func (c *Connector) checkChat() error {
	switch {
	case c.Chat == "":
		return nil
	case c.API < 4:
		return errors.New("chat needs api = 4")
	case c.Chat != ChatTelegram:
		return fmt.Errorf("chat: agentyard can't chat over %q, only over %q", c.Chat, ChatTelegram)
	case c.Sign.Kind != SignKey || !slices.Contains(c.Hosts, telegramHost):
		return fmt.Errorf("chat: a bot signs in with key { … }, and %s is one of the hosts", telegramHost)
	}
	return nil
}
