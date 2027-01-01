-- Telegram: send, reply, edit and delete messages, send photos, and look up bot and chat info.

connector {
  api = 4,
  name = "telegram",
  title = "Telegram",
  about = "Bots and chats in Telegram: send, reply, edit and delete messages, send photos, look up bot and chat info",
  hosts = { "api.telegram.org" },
  sign_in = key { path = "/bot{key}" },
  chat = "telegram",
  setup = [[
1. Open [@BotFather](https://t.me/BotFather) in Telegram and send `/newbot`.
2. Choose a display name and a username ending in `bot`. BotFather gives you an HTTP API token (looks like `123456:ABC-DEF…`).
3. Paste the token below.
4. For the bot to message you, open your new bot in Telegram and tap **Start**. To post to a group or channel, add the bot to it (as an admin for channels).

This connector's tools only send messages and look up chat info—they do not read chat history or poll updates. Use a numeric chat id (such as `123456789` or `-1001234567890`) or a public `@channelusername`.

The same bot can also be used to write to your agents from Telegram: once the key is saved, set it up in agentyard under **Chat with your agents**. For a topic per agent, press **Open** in [@BotFather](https://t.me/BotFather), choose the bot, then **Bot Settings**, and under **Threads Settings** turn on **Threaded Mode** and **Disallow users to create new threads**. Each computer needs a bot of its own.

To restrict which Telegram profiles, groups or channels tools may access, open **Edit** and add their ids or `@usernames` to `allowed_chats` at the top of the script (when empty, any chat is allowed).

You can revoke or regenerate the token any time with `/revoke` in [@BotFather](https://t.me/BotFather).
]],
}

-- Optional whitelist of allowed Telegram profile / chat ids or @usernames,
-- such as { "123456789", "-1001234567890", "@mychannel" }.
-- When empty, any chat is allowed.
local allowed_chats = {}

local api = "https://api.telegram.org"

local function is_allowed_chat(v)
  if #allowed_chats == 0 then
    return true
  end
  local want = v:lower()
  for _, entry in ipairs(allowed_chats) do
    if tostring(entry):match("^%s*(.-)%s*$"):lower() == want then
      return true
    end
  end
  return false
end

local function check_chat(v)
  if not (v:find("^%-?%d+$") or v:find("^@[A-Za-z][A-Za-z0-9_][A-Za-z0-9_][A-Za-z0-9_]+$")) then
    error("chat is a numeric chat id (such as 123456789 or -1001234567890) or @channelusername", 0)
  end
  if not is_allowed_chat(v) then
    error("chat " .. json.encode(v) .. " is not in allowed_chats", 0)
  end
  return v
end

local function tg_error(err)
  local text = tostring(err)
  local raw = text:match("({.+})%s*$")
  if raw then
    local ok, parsed = pcall(json.decode, raw)
    if ok and type(parsed) == "table" and type(parsed.description) == "string" and parsed.description ~= "" then
      error("Telegram: " .. parsed.description, 0)
    end
  end
  error(text, 0)
end

local function tg_get(method, query)
  local ok, r = pcall(http.get, api .. "/" .. method, query and { query = query } or nil)
  if not ok then
    tg_error(r)
  end
  if type(r) ~= "table" or not r.ok then
    error("Telegram: " .. tostring(type(r) == "table" and r.description or "request failed"), 0)
  end
  return r.result
end

local function tg_post(method, body)
  local ok, r = pcall(http.post, api .. "/" .. method, { json = body })
  if not ok then
    tg_error(r)
  end
  if type(r) ~= "table" or not r.ok then
    error("Telegram: " .. tostring(type(r) == "table" and r.description or "request failed"), 0)
  end
  return r.result
end

local function chat_label(c)
  if c.title and c.title ~= "" then
    return c.title
  end
  local parts = {}
  if c.first_name and c.first_name ~= "" then
    parts[#parts + 1] = c.first_name
  end
  if c.last_name and c.last_name ~= "" then
    parts[#parts + 1] = c.last_name
  end
  if #parts > 0 then
    return table.concat(parts, " ")
  end
  if c.username and c.username ~= "" then
    return "@" .. c.username
  end
  return tostring(c.id or "")
end

-- known_chat checks the chat's name before sending, editing or deleting: the
-- user can't tell from a numeric chat id who gets the message.
local function known_chat(a)
  local c = tg_get("getChat", { chat_id = check_chat(a.chat) })
  local is = chat_label(c)
  if is ~= a.chat_name then
    error("that chat is named " .. json.encode(is) .. ", not " .. json.encode(a.chat_name) .. ": give it as it is", 0)
  end
  return c
end

local chat_in = { name = "chat", about = "Numeric chat id (such as 123456789 or -1001234567890) or @channelusername" }
local chat_name_in = { name = "chat_name", about = "The chat's name from chat, exactly: the user sees it when they're asked" }

tool {
  name = "me",
  access = "read",
  about = "The bot's own id, name and username",
  run = function()
    local u = tg_get("getMe")
    return {
      id = u.id,
      name = chat_label(u),
      username = u.username and ("@" .. u.username) or nil,
    }
  end,
}

tool {
  name = "chat",
  access = "read",
  about = "Look up a Telegram chat, group or channel by its numeric id or @username",
  input = { chat_in },
  run = function(a)
    local c = tg_get("getChat", { chat_id = check_chat(a.chat) })
    return {
      id = c.id,
      kind = c.type,
      name = chat_label(c),
      username = c.username and ("@" .. c.username) or nil,
      about = (c.description and c.description ~= "" and c.description)
          or (c.bio and c.bio ~= "" and c.bio) or nil,
    }
  end,
}

tool {
  name = "send",
  access = "write",
  about = "Send a message to a Telegram chat, group or channel",
  input = {
    chat_in, chat_name_in,
    { name = "text", about = "Plain text, up to 4096 characters" },
    { name = "reply_to", type = "integer", about = "Message id to reply to", optional = true },
    { name = "silent", type = "boolean", about = "Send without notification sound", optional = true },
  },
  run = function(a)
    if not a.text:find("%S") then
      error("text is empty", 0)
    end
    if utf8.len(a.text) and utf8.len(a.text) > 4096 then
      error("Telegram messages are at most 4096 characters", 0)
    end
    known_chat(a)
    local body = {
      chat_id = a.chat,
      text = a.text,
      disable_notification = a.silent or nil,
    }
    if a.reply_to then
      body.reply_parameters = { message_id = a.reply_to }
    end
    local m = tg_post("sendMessage", body)
    return { message = m.message_id, chat = m.chat and m.chat.id }
  end,
}

tool {
  name = "send_photo",
  access = "write",
  about = "Send a photo by its https:// URL to a Telegram chat, group or channel",
  input = {
    chat_in, chat_name_in,
    { name = "photo", about = "An https:// image URL that Telegram can fetch" },
    { name = "caption", about = "Optional caption, up to 1024 characters", optional = true },
    { name = "reply_to", type = "integer", about = "Message id to reply to", optional = true },
    { name = "silent", type = "boolean", about = "Send without notification sound", optional = true },
  },
  run = function(a)
    if not a.photo:find("^https://%S+$") then
      error("photo must be an https:// URL", 0)
    end
    if a.caption and utf8.len(a.caption) and utf8.len(a.caption) > 1024 then
      error("Telegram photo captions are at most 1024 characters", 0)
    end
    known_chat(a)
    local body = {
      chat_id = a.chat,
      photo = a.photo,
      caption = a.caption,
      disable_notification = a.silent or nil,
    }
    if a.reply_to then
      body.reply_parameters = { message_id = a.reply_to }
    end
    local m = tg_post("sendPhoto", body)
    return { message = m.message_id, chat = m.chat and m.chat.id }
  end,
}

tool {
  name = "edit",
  access = "write",
  about = "Edit the text of a message the bot sent earlier",
  input = {
    chat_in, chat_name_in,
    { name = "message", type = "integer", about = "The message id to edit" },
    { name = "text", about = "New plain text, up to 4096 characters" },
  },
  run = function(a)
    if not a.text:find("%S") then
      error("text is empty", 0)
    end
    if utf8.len(a.text) and utf8.len(a.text) > 4096 then
      error("Telegram messages are at most 4096 characters", 0)
    end
    known_chat(a)
    local m = tg_post("editMessageText", {
      chat_id = a.chat,
      message_id = a.message,
      text = a.text,
    })
    return { message = type(m) == "table" and m.message_id or a.message, chat = a.chat }
  end,
}

tool {
  name = "delete",
  access = "write",
  about = "Delete a message in a Telegram chat, group or channel",
  input = {
    chat_in, chat_name_in,
    { name = "message", type = "integer", about = "The message id to delete" },
  },
  run = function(a)
    known_chat(a)
    tg_post("deleteMessage", { chat_id = a.chat, message_id = a.message })
    return "Deleted message " .. a.message
  end,
}
