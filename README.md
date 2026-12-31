# agentyard plugins

Plugins for [agentyard](https://github.com/guptap504/agentyard), one folder each. So far they're all connectors: they let your agents use a service, such as your mail, with a sign-in that no agent gets.

| | |
|---|---|
| [github](github/github.lua) | Search and read issues and pull requests, create an issue, comment |
| [gmail](gmail/gmail.lua) | Find and read mail, write drafts |

**To use one**, open **Connectors** in agentyard and choose **Add**. agentyard has a clone of this repository. Adding a plugin copies it to `~/.agentyard/connectors`, where you can change it. A newer version here does nothing until you choose **Update**.

## Contributing one

1. In agentyard: **Connectors › New connector…**. The editor checks it as you type and lets you try each tool. [How to write one](https://github.com/guptap504/agentyard/blob/main/docs/connectors.md) is short, and an agent can do it.
2. Put it here as `<name>/<name>.lua`. The folder has the name the script declares.
3. Open a pull request, and say what you tried it with.

What it needs:

- `setup` tells somebody who has never seen the service how to sign in, step by step.
- `hosts` has only what it calls.
- A tool that changes something says `access = "write"`. Its `about` is enough for a person to say yes or no by.
- It returns the fields that matter, not all the service sends.
- No keys or names of your own.

The check on a pull request reads every plugin as agentyard does. To run it yourself, in a clone of agentyard:

```sh
AGENTYARD_PLUGINS=~/code/agentyard-plugins go test -run TestShared ./internal/connectors
```

## Trusting one

A plugin can call the hosts it names with your sign-in, and nothing else: no files, no programs. Within the service it does what it likes when an agent uses it, so what's merged here is read first. agentyard shows you what a plugin declares before you add it or take a newer one.
