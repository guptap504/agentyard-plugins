-- Discord: servers, channels, messages, replies and reactions via a bot token.

connector {
  name = "discord",
  title = "Discord",
  about = "Servers, channels and messages in Discord: read, post, reply, react and delete",
  hosts = { "discord.com" },
  sign_in = key { header = "Authorization", prefix = "Bot " },
  setup = [[
1. Open the [Discord Developer Portal](https://discord.com/developers/applications) and choose **New Application**. Name it such as `agentyard`.
2. Open **Bot** in the sidebar:
   - Turn on **Message Content Intent** (so the bot can read message text) and save.
   - Choose **Reset Token** and copy the bot token (Discord shows it only once).
3. Open **OAuth2 › URL Generator**:
   - Tick **bot**.
   - Under **Bot Permissions**, tick **View Channels**, **Read Message History**, **Send Messages**, and **Add Reactions** (plus **Manage Messages** if agents may delete others' messages).
   - Open the generated URL in your browser and add the bot to your server.
4. Paste the bot token below.

You can reset the token or remove the bot from your server any time.
]],
}

local api = "https://discord.com/api/v10"

local function snowflake(v, label)
  if not v:find("^%d+$") then
    error((label or "id") .. " is a Discord numeric id, such as 123456789012345678", 0)
  end
  return v
end

local channel_kinds = {
  [0] = "text",
  [2] = "voice",
  [4] = "category",
  [5] = "announcement",
  [10] = "announcement_thread",
  [11] = "public_thread",
  [12] = "private_thread",
  [13] = "stage",
  [15] = "forum",
}

local function channel_label(c)
  return c.name and c.name ~= "" and c.name or (c.id or "")
end

-- known_channel checks the channel's name before posting, replying, reacting
-- or deleting: the user sees it when they're asked.
local function known_channel(a)
  local c = http.get(api .. "/channels/" .. snowflake(a.channel, "channel"))
  local is = channel_label(c)
  if is ~= a.channel_name then
    error("that channel is named " .. json.encode(is) .. ", not " .. json.encode(a.channel_name) .. ": give it as it is", 0)
  end
  return c
end

local function author(u)
  if not u then
    return nil
  end
  if u.global_name and u.global_name ~= "" then
    return u.global_name .. " (@" .. (u.username or "") .. ")"
  end
  return u.username
end

local function show_message(m)
  local attached = {}
  for _, f in ipairs(m.attachments or {}) do
    if f.filename and f.filename ~= "" then
      attached[#attached + 1] = f.filename
    end
  end
  local text = m.content or ""
  if text == "" and m.embeds and #m.embeds > 0 then
    local parts = {}
    for _, e in ipairs(m.embeds) do
      if e.title and e.title ~= "" then
        parts[#parts + 1] = e.title
      end
      if e.description and e.description ~= "" then
        parts[#parts + 1] = e.description
      end
    end
    text = table.concat(parts, "\n")
  end
  return {
    id = m.id,
    by = author(m.author),
    at = m.timestamp,
    text = text,
    reply_to = m.message_reference and m.message_reference.message_id or nil,
    attached = #attached > 0 and attached or nil,
  }
end

local channel_in = { name = "channel", about = "Its id from channels" }
local channel_name_in = { name = "channel_name", about = "The channel's name from channels, exactly: the user sees it when they're asked" }

tool {
  name = "servers",
  access = "read",
  about = "List Discord servers the bot is in, with their ids",
  run = function()
    local found = http.get(api .. "/users/@me/guilds", { query = { limit = 200 } })
    local out = {}
    for _, g in ipairs(found or {}) do
      out[#out + 1] = { id = g.id, name = g.name, owner = g.owner or nil }
    end
    return json.list(out)
  end,
}

tool {
  name = "channels",
  access = "read",
  about = "List channels in a Discord server, with their ids and names",
  input = { { name = "server", about = "Its id, from servers" } },
  run = function(a)
    local found = http.get(api .. "/guilds/" .. snowflake(a.server, "server") .. "/channels")
    local out = {}
    for _, c in ipairs(found or {}) do
      out[#out + 1] = {
        id = c.id,
        name = channel_label(c),
        kind = channel_kinds[c.type] or tostring(c.type),
        topic = c.topic and c.topic ~= "" and c.topic or nil,
        parent = c.parent_id,
      }
    end
    return json.list(out)
  end,
}

tool {
  name = "messages",
  access = "read",
  about = "Read recent messages in a Discord channel, newest first",
  input = {
    channel_in,
    { name = "limit", type = "integer", about = "How many, up to 100. 20 if left out.", optional = true },
    { name = "before", about = "Message id to read older messages before", optional = true },
  },
  run = function(a)
    local q = { limit = math.min(math.max(a.limit or 20, 1), 100) }
    if a.before and a.before ~= "" then
      q.before = snowflake(a.before, "before")
    end
    local found = http.get(api .. "/channels/" .. snowflake(a.channel, "channel") .. "/messages", { query = q })
    local out = {}
    for _, m in ipairs(found or {}) do
      out[#out + 1] = show_message(m)
    end
    return json.list(out)
  end,
}

tool {
  name = "post",
  access = "write",
  about = "Post a message to a Discord channel. Everyone in the channel can see it.",
  input = {
    channel_in, channel_name_in,
    { name = "text", about = "Markdown or plain text, up to 2000 characters" },
  },
  run = function(a)
    if not a.text:find("%S") then
      error("text is empty", 0)
    end
    if utf8.len(a.text) and utf8.len(a.text) > 2000 then
      error("Discord messages are at most 2000 characters", 0)
    end
    known_channel(a)
    local m = http.post(api .. "/channels/" .. a.channel .. "/messages", { json = { content = a.text } })
    return { id = m.id, channel = m.channel_id }
  end,
}

tool {
  name = "reply",
  access = "write",
  about = "Reply to a message in a Discord channel",
  input = {
    channel_in, channel_name_in,
    { name = "message", about = "The message id to reply to, from messages" },
    { name = "text", about = "Markdown or plain text, up to 2000 characters" },
  },
  run = function(a)
    if not a.text:find("%S") then
      error("text is empty", 0)
    end
    if utf8.len(a.text) and utf8.len(a.text) > 2000 then
      error("Discord messages are at most 2000 characters", 0)
    end
    local mid = snowflake(a.message, "message")
    known_channel(a)
    local m = http.post(api .. "/channels/" .. a.channel .. "/messages", {
      json = { content = a.text, message_reference = { message_id = mid, fail_if_not_exists = true } },
    })
    return { id = m.id, channel = m.channel_id, reply_to = mid }
  end,
}

tool {
  name = "react",
  access = "write",
  about = "Add an emoji reaction to a Discord message",
  input = {
    channel_in, channel_name_in,
    { name = "message", about = "The message id, from messages" },
    { name = "emoji", about = "Unicode emoji such as 👍, or custom name:id" },
  },
  run = function(a)
    if not a.emoji:find("%S") then
      error("emoji is empty", 0)
    end
    local mid = snowflake(a.message, "message")
    known_channel(a)
    http.put(api .. "/channels/" .. a.channel .. "/messages/" .. mid .. "/reactions/" .. url.escape(a.emoji) .. "/@me")
    return { added = a.emoji }
  end,
}

tool {
  name = "delete_message",
  access = "write",
  about = "Delete a message in a Discord channel",
  input = {
    channel_in, channel_name_in,
    { name = "message", about = "The message id, from messages" },
    { name = "text", about = "The message's exact text now: the user sees it when they're asked" },
  },
  run = function(a)
    local mid = snowflake(a.message, "message")
    known_channel(a)
    local m = http.get(api .. "/channels/" .. a.channel .. "/messages/" .. mid)
    local is = m.content or ""
    if is ~= a.text then
      error("that message's text is " .. json.encode(is) .. ", not " .. json.encode(a.text) .. ": give it as it is", 0)
    end
    http.delete(api .. "/channels/" .. a.channel .. "/messages/" .. mid)
    return "Deleted message " .. mid
  end,
}
