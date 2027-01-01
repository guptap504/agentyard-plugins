# Writing a connector

A connector lets agents use a service that isn't on your computer: mail, issues, a calendar, your company's own API. It's made of a plugin: one Lua file, and that's what you write. The user makes connectors of it, one for each login they have there, and names them. Your script doesn't know which one it runs for, so it needs nothing for that. agentyard runs it, adds your sign-in to its requests, and gives agents its tools, the same in every coding agent.

Those people share are in this repository, one folder each—or grouped under a company folder when there are several, such as `google/gmail/gmail.lua`. Good ones to start from are [slack.lua](slack/slack.lua) (a key), [notion.lua](notion/notion.lua) (MCP server), [gmail.lua](google/gmail/gmail.lua) (Google OAuth), and [outlook.lua](microsoft/outlook/outlook.lua) (standard OAuth).

## A whole one

```lua
connector {
  name = "tracker",
  title = "Tracker",
  about = "The team's issue tracker",
  hosts = { "tracker.example.com" },
  sign_in = key {},
  setup = [[
1. Open [your keys](https://tracker.example.com/keys) and make one that may read and write issues.
2. Paste it below.
]],
}

tool {
  name = "list",
  access = "read",
  about = "List issues, the newest first",
  input = {
    { name = "state", about = "open or closed. Both if left out.", optional = true },
  },
  run = function(input)
    return http.get("https://tracker.example.com/api/issues", { query = { state = input.state } })
  end,
}

tool {
  name = "create",
  access = "write",
  about = "Create an issue",
  input = { { name = "title" }, { name = "text", optional = true } },
  run = function(input)
    local made = http.post("https://tracker.example.com/api/issues", { json = input })
    return "Created " .. made.url
  end,
}
```

## With an agent (recommended)

An agent in agentyard can write a plugin and test it by itself, whichever coding agent it is (Claude Code, Codex, Copilot, OpenCode, Antigravity, pi). Clone agentyard-plugins, or use any folder, add an agent there, and ask. There's nothing to install.

Needs **agentyard v0.12.1 or newer**: every agent in agentyard has two built-in tools for plugin work:

- `plugin_check { path }` — checks a `.lua` file, a plugin's folder, or the whole clone (default: the current folder) by the rules agentyard and this repository enforce, giving the line of any mistake.
- `plugin_try { path, tool, input, answers }` — runs one tool of the script in agentyard's own engine, using made-up answers in place of the service.
  - Each entry in `answers` is `{ method, address, status, headers, body }` (all optional). A request gets the first fitting answer that hasn't been used yet, or the last fitting one once all have been used.
  - Returns `output`, `problem` (with the line), `printed`, `requests` (`method`, `address`, `headers`, `body`, `with_sign_in`, `answered`), and `unused_answers`.
  - If no answer fits a request, the run stops there and shows the request—so an agent can start with no answers and add them one by one.

Neither tool calls the real service or uses a sign-in. Before opening a pull request, try the plugin once against the real service: in agentyard, open **Connectors › Add a script…**, sign in, then **Edit › Try it**. There, a tool that changes something changes it for real; made-up answers don't prove that the service behaves that way.

## Writing it in the editor

**Connectors › Write a plugin…** asks for a name and opens a small one that works, with a connector to try it. **Edit** opens any other. Saving a change to one that came from the plugins makes it your version, and you can go back.

- **As you type** it's checked. A mistake is underlined, with what's wrong under the text.
- **Try it** runs a tool with what you give it. It runs the text as it is in the editor, saved or not, with your sign-in (you choose whose, if several connectors use it), so a tool that changes something changes it for real. You see what an agent would get, what the script printed, and every request with its answer.
- **Setup** shows your `setup` as the user will read it.
- **Saving** (⌘S, or Ctrl+S) gives it to agents at once. Nothing has to restart.

It's a file, `~/.agentyard/connectors/tracker.lua`. Write it in another editor if you like, or have an agent do it: the page follows the file as it's saved, and so do agents. A file you put there yourself is a plugin too: **Add** makes a connector of it (and you can add several connectors of one plugin, one per login).

To share a script directly, send the file (**Add a script…** shows what it declares before it's added). To publish it for everyone, open a pull request here as `tracker/tracker.lua`, or in a group folder of several for one company: `google/gmail/gmail.lua`. A group folder's name is lower case letters, digits and `_`, it has no `<name>.lua` of its own, and there is one level only; plugin names must stay unique across all folders.

## An MCP server instead

Needs **agentyard v0.12.2 or newer**. If the service has an MCP server on the web, there's nothing to write: **Connectors › Add an MCP server…** takes its address, finds out how you sign in, and makes the plugin. That plugin says `mcp` instead of having tools:

```lua
connector {
  api = 2,
  name = "linear",
  title = "Linear",
  mcp = "https://mcp.linear.app/mcp",
  sign_in = oauth {
    authorize = "https://mcp.linear.app/authorize",
    token = "https://mcp.linear.app/token",
    register = "https://mcp.linear.app/register",
    scopes = { "read", "write" },
    params = { resource = "https://mcp.linear.app/mcp" },
  },
}
```

- Its tools are what the server says it has, for whoever is signed in. agentyard asks for them as you sign in, when you choose **Look again**, and once they're an hour old as an agent looks.
- A tool that the server marks as read only is one that reads. All others change something, so an agent that may only read can't use them.
- `hosts` and `tool { … }` are left out: it calls that server, and nothing else.
- An agent gets the tools in short, and asks for all that one takes before it uses it.
- It has to speak Streamable HTTP. Questions a server asks in the middle of a call, and pictures in its answers, aren't passed on.

Share it as any plugin, with an `about` and a `setup`.

## Without agentyard (CI and Go CLI)

Pull requests are checked in CI with Go from this repository (no need to clone agentyard). If you are developing without agentyard—or adding stand-in HTTP tests in [plugins_test.go](plugins_test.go)—you can run the same checks locally:

```sh
go run .                  # validate every plugin in this repo
go test -v ./...          # run all plugin tests against stand-in HTTP servers
go run . . /tmp/published # validate and build index.json + files/<sha256>.lua
```

Every non-hidden top-level folder in this repository is either a plugin (`<name>/<name>.lua`) or a one-level group folder of plugins (`<group>/<name>/<name>.lua`), so tooling and documentation live at the repository root. To load your local clone in agentyard, start it with `AGENTYARD_PLUGINS=/full/path/to/agentyard-plugins`.

## connector { … }

It comes first, once.

| Field | |
|---|---|
| `name` | Lower case letters, digits and `_`, up to 31. It stays the same: connectors know their plugin by it. |
| `title` | What people call the service. The first connector gets this name unless the user gives another. |
| `about` | A line for people and agents |
| `hosts` | Every host it calls: `"api.example.com"`, or `"*.example.com"` for all under that. No request goes anywhere else. They're https; `"localhost:8080"` and `"127.0.0.1:8080"` may be http. |
| `setup` | What the user does before it works, in Markdown, such as where a key is made. They see it when they open the connector. `[[ … ]]` holds a text of several lines. Pictures aren't loaded. |
| `sign_in` | One of the below. Left out: the service needs none. |
| `mcp` | The address of an MCP server, whose tools it then has ([above](#an-mcp-server-instead)). Needs `api = 2` and agentyard v0.12.2 or newer. |
| `chat` | `"telegram"`, for a bot at Telegram: the user can then write to their agents with it, and hear from them. agentyard does that itself, with the key; your script has no part in it. It needs `api = 4`. |
| `api` | What it needs of agentyard. `2` for `mcp` and `register` (agentyard v0.12.2 or newer), `3` for `path` in `key` (agentyard v0.12.5 or newer), `4` for `chat`; all else on this page is `1`, which is what it is if left out. What comes later says its number, and an older agentyard then says that it's too old for the script. |

| Sign-in | |
|---|---|
| `key { header, prefix }` | The user pastes a key. It's sent as `Authorization: Bearer …`, or in `header`, after `prefix`. |
| `key { path }` | For a service that wants the key in the address, such as Telegram: `key { path = "/bot{key}" }`. agentyard puts it before the path of each request, so the script calls `https://api.telegram.org/sendMessage`, without the key. Needs `api = 3` and agentyard v0.12.5 or newer. |
| `oauth { authorize, token, scopes, params, register }` | The user signs in in the browser, with a client ID and optional secret of their own app at the service, whose redirect address is `http://127.0.0.1` with any port. PKCE is always used. `params` are added to the sign-in address. agentyard renews the sign-in (include `offline_access` if the service requires it for refresh tokens). With `register`, an address where apps register themselves (RFC 7591, needs `api = 2`), the user needs no app of their own. |
| `google { "scope", … }` | OAuth, set up for Google |

If a new version of a script changes its hosts or how it signs in, the user signs in again: a sign-in is only for what it was given to.

## tool { … }

| Field | |
|---|---|
| `name` | As above |
| `about` | What it does. It's all an agent knows of the tool, so say what's special: the search words, the formats, the limits. |
| `access` | `"read"` or `"write"`. Left out, it's `"write"`. |
| `posts` | `true` for a tool that only reads, but has to POST for that, such as a search with a body. The user is told. |
| `input` | A list of `{ name, type, about, optional }`. The type is `string` (if left out), `integer`, `number`, `boolean` or `list` (of strings). |
| `run` | A function that gets the input and returns a text or a table, which the agent reads as JSON |

Input is checked before `run`: what's required is there, each value has its type, and nothing else is in it.

`access` matters. An agent that may only read can't use a tool that writes, and a tool that says it reads can only GET. With **Read, and ask me to change**, the user sees the tool's name, `about` and all its input, and says yes or no: write `about` so that it's enough to decide by. A tool that changes something by its id should take its name too, and check it: nobody can tell from an id what they're saying yes to.

## What a script can call

| | |
|---|---|
| `http.get(address, options)`, `http.post`, `http.put`, `http.patch`, `http.delete` | Returns the answer (a table if it's JSON, else a text), and `{ status, headers }`. An answer that isn't 2xx is an error with the service's own words; `pcall` catches it. |
| `json.encode(value)`, `json.decode(text)`, `json.list(table)` | An empty table is `{}` in JSON; `json.list({})` is `[]`. |
| `base64.encode(text)`, `base64.url(text)`, `base64.decode(text)` | `url` is the kind for addresses. `decode` takes both. |
| `url.escape(text)` | For a part of a path |
| `html.text(html)` | What a page or mail says, without its markup |
| `print(…)` | Shows in **Try it**. Agents don't get it. |
| `time.now()` | Now, such as `2026-12-31T09:30:00+01:00` |

The options are `query`, `headers`, and one of `json`, `form` and `body`. Always give values in `query`, or through `url.escape`, never by joining them into an address: they're an agent's.

Lua's own `string`, `table`, `math` and `utf8` are there, and `error("…")`, whose text the agent reads. (`for` loop variables are constant in this Lua 5.4 runtime; copy to a local before reassigning.) There are no files, no programs, no other modules, and no `load`. A script never sees the sign-in: a header for it is refused, and if the service repeats it, it's replaced by `[hidden]`.

## Limits

For one call: 2 minutes, 128 MB of memory, 60 requests of up to 40 seconds each, and 10 MB for an answer. What an agent gets is cut at 60,000 characters, so return the fields that matter, not all the service sends.
