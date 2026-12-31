-- Microsoft Teams: read teams, channels and chats, and post or reply.

connector {
  name = "teams",
  title = "Microsoft Teams",
  about = "Teams, channels and chats in Microsoft Teams: read messages and replies, post and reply",
  hosts = { "graph.microsoft.com" },
  sign_in = oauth {
    authorize = "https://login.microsoftonline.com/common/oauth2/v2.0/authorize",
    token = "https://login.microsoftonline.com/common/oauth2/v2.0/token",
    scopes = {
      "offline_access",
      "https://graph.microsoft.com/Team.ReadBasic.All",
      "https://graph.microsoft.com/Channel.ReadBasic.All",
      "https://graph.microsoft.com/ChannelMessage.Read.All",
      "https://graph.microsoft.com/ChannelMessage.Send",
      "https://graph.microsoft.com/Chat.Read",
      "https://graph.microsoft.com/ChatMessage.Send",
    },
    params = { prompt = "select_account" },
  },
  setup = [[
Microsoft lets a program use Microsoft Teams through an app registered in Microsoft Entra. You make one of your own, once. Teams connectors work with a work or school Microsoft 365 account.

**You have one already for another Microsoft connector here?** Use it again: add the permissions in step 4 to the same app, and paste the same Client ID below.

1. Open [Microsoft Entra app registrations](https://entra.microsoft.com/#view/Microsoft_AAD_RegisteredApps/ApplicationsListBlade) and choose **New registration**.
2. Name the app, such as `agentyard`. Under **Supported account types**, choose **Accounts in any organizational directory and personal Microsoft accounts** (or **Accounts in any organizational directory**).
3. Under **Redirect URI**, choose **Public client/native (mobile & desktop)** and enter `http://127.0.0.1`, then choose **Register**. If the form won't take `127.0.0.1`, leave Redirect URI empty, register, then open **Manifest**, add `"http://127.0.0.1"` to `publicClient.redirectUris`, and save.
4. Open **API permissions** › **Add a permission** › **Microsoft Graph** › **Delegated permissions**, and add `Team.ReadBasic.All`, `Channel.ReadBasic.All`, `ChannelMessage.Read.All`, `ChannelMessage.Send`, `Chat.Read`, `ChatMessage.Send` and `offline_access`. Your organization may require an administrator to grant consent for reading channel messages.
5. Open **Overview**, copy the **Application (client) ID**, paste it into **Client ID** below, leave **Client secret** empty, and choose **Sign in**.

An agent that may do **everything** posts to channels and chats without asking you. With **ask me to change** you see each message and where it goes before it's sent.

You can take the access back in [My Apps](https://myapps.microsoft.com).
]],
}

local api = "https://graph.microsoft.com/v1.0"

local function sender(from)
  if not from then
    return nil
  end
  if from.user then
    return from.user.displayName or from.user.id
  end
  if from.application then
    return from.application.displayName
  end
  return nil
end

local function body_text(body)
  if not body or not body.content then
    return ""
  end
  if (body.contentType or ""):lower() == "html" then
    return html.text(body.content)
  end
  return body.content
end

local function show_message(m)
  local attached = {}
  for _, f in ipairs(m.attachments or {}) do
    if f.name and f.name ~= "" then
      attached[#attached + 1] = f.name
    end
  end
  return {
    id = m.id,
    by = sender(m.from),
    at = m.createdDateTime,
    subject = m.subject and m.subject ~= "" and m.subject or nil,
    text = body_text(m.body),
    attached = #attached > 0 and attached or nil,
    url = m.webUrl,
  }
end

local function chat_name(c)
  if c.topic and c.topic ~= "" then
    return c.topic
  end
  local names = {}
  for _, m in ipairs(c.members or {}) do
    if m.displayName and m.displayName ~= "" then
      names[#names + 1] = m.displayName
    elseif m.email and m.email ~= "" then
      names[#names + 1] = m.email
    end
  end
  table.sort(names)
  return #names > 0 and table.concat(names, ", ") or "(unnamed chat)"
end

-- known_channel checks the team's and channel's names before posting: the user
-- sees both when they're asked.
local function known_channel(a)
  local t = http.get(api .. "/teams/" .. url.escape(a.team), { query = { ["$select"] = "id,displayName" } })
  local tname = t.displayName or ""
  if tname ~= a.team_name then
    error("that team is named " .. json.encode(tname) .. ", not " .. json.encode(a.team_name) .. ": give it as it is", 0)
  end
  local c = http.get(api .. "/teams/" .. url.escape(a.team) .. "/channels/" .. url.escape(a.channel), { query = { ["$select"] = "id,displayName" } })
  local cname = c.displayName or ""
  if cname ~= a.channel_name then
    error("that channel is named " .. json.encode(cname) .. ", not " .. json.encode(a.channel_name) .. ": give it as it is", 0)
  end
  return t, c
end

local function known_chat(a)
  local c = http.get(api .. "/me/chats/" .. url.escape(a.chat), { query = { ["$expand"] = "members" } })
  local name = chat_name(c)
  if name ~= a.name then
    error("that chat's name is " .. json.encode(name) .. ", not " .. json.encode(a.name) .. ": give it as it is", 0)
  end
  return c
end

local team_id = { name = "team", about = "Its id, from teams" }
local team_name = { name = "team_name", about = "The team's name, exactly: the user sees it when they're asked" }
local channel_id = { name = "channel", about = "Its id, from channels" }
local channel_name = { name = "channel_name", about = "The channel's name, exactly: the user sees it when they're asked" }

tool {
  name = "teams",
  access = "read",
  about = "The teams the user belongs to, with their ids",
  run = function()
    local found = http.get(api .. "/me/joinedTeams", { query = { ["$select"] = "id,displayName,description,isArchived" } })
    local out = {}
    for _, t in ipairs(found.value or {}) do
      out[#out + 1] = {
        id = t.id, name = t.displayName,
        about = t.description and t.description ~= "" and t.description or nil,
        archived = t.isArchived or nil,
      }
    end
    return json.list(out)
  end,
}

tool {
  name = "channels",
  access = "read",
  about = "The channels of a team, with their ids",
  input = { team_id },
  run = function(a)
    local found = http.get(api .. "/teams/" .. url.escape(a.team) .. "/channels")
    local out = {}
    for _, c in ipairs(found.value or {}) do
      out[#out + 1] = {
        id = c.id, name = c.displayName,
        about = c.description and c.description ~= "" and c.description or nil,
        kind = c.membershipType,
        url = c.webUrl,
      }
    end
    return json.list(out)
  end,
}

tool {
  name = "channel_messages",
  access = "read",
  about = "Recent posts in a channel, newest first. Use replies to read a post's thread.",
  input = {
    team_id, channel_id,
    { name = "limit", type = "integer", about = "How many, up to 50. 20 if left out.", optional = true },
  },
  run = function(a)
    local limit = math.min(math.max(a.limit or 20, 1), 50)
    local found = http.get(api .. "/teams/" .. url.escape(a.team) .. "/channels/" .. url.escape(a.channel) .. "/messages", {
      query = { ["$top"] = limit },
    })
    local out = {}
    for _, m in ipairs(found.value or {}) do
      if m.messageType == "message" and not m.deletedDateTime then
        out[#out + 1] = show_message(m)
      end
    end
    return { messages = json.list(out), more = found["@odata.nextLink"] ~= nil }
  end,
}

tool {
  name = "replies",
  access = "read",
  about = "Replies to a post in a channel",
  input = {
    team_id, channel_id,
    { name = "message", about = "The post's id, from channel_messages" },
    { name = "limit", type = "integer", about = "How many, up to 50. 50 if left out.", optional = true },
  },
  run = function(a)
    local limit = math.min(math.max(a.limit or 50, 1), 50)
    local found = http.get(api .. "/teams/" .. url.escape(a.team) .. "/channels/" .. url.escape(a.channel) .. "/messages/" .. url.escape(a.message) .. "/replies", {
      query = { ["$top"] = limit },
    })
    local out = {}
    for _, m in ipairs(found.value or {}) do
      if m.messageType == "message" and not m.deletedDateTime then
        out[#out + 1] = show_message(m)
      end
    end
    return { replies = json.list(out), more = found["@odata.nextLink"] ~= nil }
  end,
}

tool {
  name = "chats",
  access = "read",
  about = "One-on-one, group and meeting chats, with their ids and members",
  input = {
    { name = "limit", type = "integer", about = "How many, up to 50. 20 if left out.", optional = true },
  },
  run = function(a)
    local limit = math.min(math.max(a.limit or 20, 1), 50)
    local found = http.get(api .. "/me/chats", { query = { ["$expand"] = "members", ["$top"] = limit } })
    local out = {}
    for _, c in ipairs(found.value or {}) do
      local members = {}
      for _, m in ipairs(c.members or {}) do
        if m.displayName and m.displayName ~= "" then
          members[#members + 1] = m.email and (m.displayName .. " <" .. m.email .. ">") or m.displayName
        elseif m.email and m.email ~= "" then
          members[#members + 1] = m.email
        end
      end
      out[#out + 1] = {
        id = c.id, kind = c.chatType, name = chat_name(c),
        members = #members > 0 and members or nil,
        updated = c.lastUpdatedDateTime, url = c.webUrl,
      }
    end
    return { chats = json.list(out), more = found["@odata.nextLink"] ~= nil }
  end,
}

tool {
  name = "chat_messages",
  access = "read",
  about = "Recent messages in a chat, newest first",
  input = {
    { name = "chat", about = "Its id, from chats" },
    { name = "limit", type = "integer", about = "How many, up to 50. 20 if left out.", optional = true },
  },
  run = function(a)
    local limit = math.min(math.max(a.limit or 20, 1), 50)
    local found = http.get(api .. "/me/chats/" .. url.escape(a.chat) .. "/messages", {
      query = { ["$top"] = limit },
    })
    local out = {}
    for _, m in ipairs(found.value or {}) do
      if m.messageType == "message" and not m.deletedDateTime then
        out[#out + 1] = show_message(m)
      end
    end
    return { messages = json.list(out), more = found["@odata.nextLink"] ~= nil }
  end,
}

tool {
  name = "search",
  access = "read",
  posts = true,
  about = "Search across Teams channel and chat messages",
  input = {
    { name = "query", about = "Search words" },
    { name = "limit", type = "integer", about = "How many, up to 25. 15 if left out.", optional = true },
  },
  run = function(a)
    local limit = math.min(math.max(a.limit or 15, 1), 25)
    local got = http.post(api .. "/search/query", {
      json = {
        requests = {
          {
            entityTypes = { "chatMessage" },
            query = { queryString = a.query },
            from = 0,
            size = limit,
          },
        },
      },
    })
    local container = got.value and got.value[1] and got.value[1].hitsContainers and got.value[1].hitsContainers[1] or {}
    local out = {}
    for _, h in ipairs(container.hits or {}) do
      local r = h.resource or {}
      local ch = r.channelIdentity or {}
      out[#out + 1] = {
        id = r.id or h.hitId,
        by = sender(r.from),
        at = r.createdDateTime,
        summary = h.summary and html.text(h.summary) or nil,
        chat = r.chatId,
        team = ch.teamId,
        channel = ch.channelId,
        url = r.webLink or r.webUrl,
      }
    end
    return { total = container.total or #out, hits = json.list(out), more = container.moreResultsAvailable == true }
  end,
}

tool {
  name = "post_channel",
  access = "write",
  about = "Post a new message to a Teams channel. Everyone in the channel can see it.",
  input = {
    team_id, team_name, channel_id, channel_name,
    { name = "subject", optional = true },
    { name = "text", about = "Plain text" },
  },
  run = function(a)
    if not a.text:find("%S") then
      error("text is empty", 0)
    end
    known_channel(a)
    local m = http.post(api .. "/teams/" .. url.escape(a.team) .. "/channels/" .. url.escape(a.channel) .. "/messages", {
      json = { subject = a.subject, body = { contentType = "text", content = a.text } },
    })
    return { id = m.id, url = m.webUrl }
  end,
}

tool {
  name = "reply_channel",
  access = "write",
  about = "Reply to a post in a Teams channel. Everyone in the channel can see it.",
  input = {
    team_id, team_name, channel_id, channel_name,
    { name = "message", about = "The post's id, from channel_messages" },
    { name = "text", about = "Plain text" },
  },
  run = function(a)
    if not a.text:find("%S") then
      error("text is empty", 0)
    end
    known_channel(a)
    local base = api .. "/teams/" .. url.escape(a.team) .. "/channels/" .. url.escape(a.channel) .. "/messages/" .. url.escape(a.message)
    http.get(base, { query = { ["$select"] = "id" } })
    local m = http.post(base .. "/replies", {
      json = { body = { contentType = "text", content = a.text } },
    })
    return { id = m.id, url = m.webUrl }
  end,
}

tool {
  name = "send_chat",
  access = "write",
  about = "Send a message in a Teams chat",
  input = {
    { name = "chat", about = "Its id, from chats" },
    { name = "name", about = "The chat's name from chats, exactly: the user sees it when they're asked" },
    { name = "text", about = "Plain text" },
  },
  run = function(a)
    if not a.text:find("%S") then
      error("text is empty", 0)
    end
    known_chat(a)
    local m = http.post(api .. "/me/chats/" .. url.escape(a.chat) .. "/messages", {
      json = { body = { contentType = "text", content = a.text } },
    })
    return { id = m.id, url = m.webUrl }
  end,
}
