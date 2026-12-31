-- Slack: channels, messages, threads and search.

connector {
  name = "slack",
  title = "Slack",
  about = "Channels, messages and threads in Slack: read, search, post, reply and react",
  hosts = { "slack.com" },
  sign_in = key {},
  setup = [[
1. Open [Your Apps on Slack](https://api.slack.com/apps) and choose **Create New App › From scratch**. Name it such as `agentyard` and pick your workspace.
2. Open **OAuth & Permissions**.
   - For a **Bot Token** (`xoxb-…`), add Bot Token Scopes: `channels:read`, `channels:history`, `groups:read`, `groups:history`, `im:read`, `im:history`, `mpim:read`, `mpim:history`, `users:read`, `chat:write`, `reactions:write`. Invite the bot to any channel you want it to read or post in.
   - Or for a **User Token** (`xoxp-…`, also needed for `search`), add those same scopes plus `search:read` under **User Token Scopes**.
3. Choose **Install to Workspace**, allow it, and copy the token.
4. Paste the token below.

You can remove the app or revoke its token any time in [Your Apps on Slack](https://api.slack.com/apps).
]],
}

local api = "https://slack.com/api/"

local function check_ok(r)
  if type(r) ~= "table" or not r.ok then
    local why = type(r) == "table" and (r.error or r.warning) or "unexpected response"
    if why == "not_allowed_token_type" then
      error("Slack requires a User token (xoxp-) for this action, not a Bot token (xoxb-)", 0)
    end
    error("Slack answered: " .. tostring(why), 0)
  end
  return r
end

local function slack_get(method, query)
  return check_ok(http.get(api .. method, { query = query }))
end

local function slack_post(method, body)
  return check_ok(http.post(api .. method, { json = body }))
end

local function check_channel(id)
  if not id:find("^[CGD][A-Z0-9]+$") then
    error("channel is a Slack channel id, such as C01234567", 0)
  end
  return id
end

local function check_ts(ts)
  if not ts:find("^%d+%.%d+$") then
    error("ts is a Slack message timestamp, such as 1700000000.000100", 0)
  end
  return ts
end

local function channel_label(c)
  if c.name and c.name ~= "" then
    return c.name
  end
  if c.is_im and c.user then
    return "dm:" .. c.user
  end
  return c.id or ""
end

-- known_channel checks the channel's name before posting or reacting: the user
-- sees it when they're asked.
local function known_channel(a)
  local r = slack_get("conversations.info", { channel = check_channel(a.channel) })
  local c = r.channel or {}
  local is = channel_label(c)
  if is ~= a.channel_name then
    error("that channel is named " .. json.encode(is) .. ", not " .. json.encode(a.channel_name) .. ": give it as it is", 0)
  end
  return c
end

-- resolve_users maps user ids to display names, capped per call so we stay well
-- within request limits.
local function make_namer()
  local cache, lookups = {}, 0
  return function(uid)
    if not uid or uid == "" then
      return nil
    end
    if cache[uid] ~= nil then
      return cache[uid]
    end
    if lookups >= 15 then
      return uid
    end
    lookups = lookups + 1
    local ok, r = pcall(slack_get, "users.info", { user = uid })
    local name = uid
    if ok and r.user then
      local p = r.user.profile or {}
      name = (p.display_name and p.display_name ~= "" and p.display_name)
          or (p.real_name and p.real_name ~= "" and p.real_name)
          or r.user.name or uid
    end
    cache[uid] = name
    return name
  end
end

local function show_message(m, namer)
  local files = {}
  for _, f in ipairs(m.files or {}) do
    if f.name and f.name ~= "" then
      files[#files + 1] = f.name
    end
  end
  return {
    ts = m.ts,
    by = m.user and namer(m.user) or m.username or m.bot_id,
    text = m.text or "",
    replies = m.reply_count and m.reply_count > 0 and m.reply_count or nil,
    thread = m.thread_ts and m.thread_ts ~= m.ts and m.thread_ts or nil,
    files = #files > 0 and files or nil,
  }
end

local channel_in = { name = "channel", about = "Its id from channels, such as C01234567" }
local channel_name_in = { name = "channel_name", about = "The channel's name from channels, exactly: the user sees it when they're asked" }

tool {
  name = "channels",
  access = "read",
  about = "List Slack channels or direct messages, with their ids and names",
  input = {
    { name = "types", about = "Comma-separated: public_channel, private_channel, mpim, im. public_channel,private_channel if left out.", optional = true },
    { name = "limit", type = "integer", about = "How many, up to 200. 50 if left out.", optional = true },
  },
  run = function(a)
    local limit = math.min(math.max(a.limit or 50, 1), 200)
    local r = slack_get("conversations.list", {
      types = a.types or "public_channel,private_channel",
      exclude_archived = "true",
      limit = limit,
    })
    local out = {}
    for _, c in ipairs(r.channels or {}) do
      out[#out + 1] = {
        id = c.id,
        name = channel_label(c),
        private = c.is_private or nil,
        dm = c.is_im or c.is_mpim or nil,
        member = c.is_member,
        members = c.num_members,
        topic = c.topic and c.topic.value ~= "" and c.topic.value or nil,
        purpose = c.purpose and c.purpose.value ~= "" and c.purpose.value or nil,
      }
    end
    local more = r.response_metadata and r.response_metadata.next_cursor and r.response_metadata.next_cursor ~= "" or false
    return { channels = json.list(out), more = more }
  end,
}

tool {
  name = "messages",
  access = "read",
  about = "Read recent messages in a channel, newest first. Use thread to read a message's replies.",
  input = {
    channel_in,
    { name = "limit", type = "integer", about = "How many, up to 100. 20 if left out.", optional = true },
  },
  run = function(a)
    local limit = math.min(math.max(a.limit or 20, 1), 100)
    local r = slack_get("conversations.history", { channel = check_channel(a.channel), limit = limit })
    local namer, out = make_namer(), {}
    for _, m in ipairs(r.messages or {}) do
      out[#out + 1] = show_message(m, namer)
    end
    return { messages = json.list(out), more = r.has_more == true }
  end,
}

tool {
  name = "thread",
  access = "read",
  about = "Read a message and all replies in its thread",
  input = {
    channel_in,
    { name = "ts", about = "The parent message's ts, from messages" },
    { name = "limit", type = "integer", about = "How many, up to 100. 50 if left out.", optional = true },
  },
  run = function(a)
    local limit = math.min(math.max(a.limit or 50, 1), 100)
    local r = slack_get("conversations.replies", {
      channel = check_channel(a.channel),
      ts = check_ts(a.ts),
      limit = limit,
    })
    local namer, out = make_namer(), {}
    for _, m in ipairs(r.messages or {}) do
      out[#out + 1] = show_message(m, namer)
    end
    return { messages = json.list(out), more = r.has_more == true }
  end,
}

tool {
  name = "search",
  access = "read",
  about = "Search Slack messages, such as: in:#general invoice from:@ann. Requires a User token (xoxp-) with search:read.",
  input = {
    { name = "query" },
    { name = "limit", type = "integer", about = "How many, up to 50. 20 if left out.", optional = true },
  },
  run = function(a)
    local limit = math.min(math.max(a.limit or 20, 1), 50)
    local r = slack_get("search.messages", { query = a.query, count = limit, sort = "timestamp", sort_dir = "desc" })
    local msgs = r.messages or {}
    local out = {}
    for _, m in ipairs(msgs.matches or {}) do
      out[#out + 1] = {
        channel_id = m.channel and m.channel.id or nil,
        channel = m.channel and m.channel.name or nil,
        ts = m.ts,
        by = m.username,
        text = m.text,
        url = m.permalink,
      }
    end
    return { total = msgs.total or #out, matches = json.list(out) }
  end,
}

tool {
  name = "post",
  access = "write",
  about = "Post a message to a Slack channel. Everyone in the channel can see it.",
  input = {
    channel_in, channel_name_in,
    { name = "text", about = "Slack mrkdwn or plain text" },
  },
  run = function(a)
    if not a.text:find("%S") then
      error("text is empty", 0)
    end
    known_channel(a)
    local r = slack_post("chat.postMessage", { channel = a.channel, text = a.text })
    return { ts = r.ts, channel = r.channel }
  end,
}

tool {
  name = "reply",
  access = "write",
  about = "Reply in a Slack thread",
  input = {
    channel_in, channel_name_in,
    { name = "ts", about = "The parent message's ts, from messages" },
    { name = "text", about = "Slack mrkdwn or plain text" },
    { name = "broadcast", type = "boolean", about = "Also show the reply in the channel", optional = true },
  },
  run = function(a)
    if not a.text:find("%S") then
      error("text is empty", 0)
    end
    known_channel(a)
    local r = slack_post("chat.postMessage", {
      channel = a.channel,
      thread_ts = check_ts(a.ts),
      text = a.text,
      reply_broadcast = a.broadcast or nil,
    })
    return { ts = r.ts, channel = r.channel, thread = a.ts }
  end,
}

tool {
  name = "react",
  access = "write",
  about = "Add an emoji reaction to a Slack message",
  input = {
    channel_in, channel_name_in,
    { name = "ts", about = "The message's ts, from messages" },
    { name = "emoji", about = "Emoji name without colons, such as thumbsup" },
  },
  run = function(a)
    local emoji = a.emoji:gsub("^:+", ""):gsub(":+$", "")
    if emoji == "" then
      error("emoji is empty", 0)
    end
    known_channel(a)
    slack_post("reactions.add", { channel = a.channel, timestamp = check_ts(a.ts), name = emoji })
    return { added = emoji }
  end,
}
