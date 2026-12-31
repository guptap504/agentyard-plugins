-- Outlook: find and read mail, write drafts and send, and manage calendar events.

connector {
  name = "outlook",
  title = "Outlook",
  about = "Mail and calendar in Outlook: find and read mail, write drafts and send, see what's on and manage events",
  hosts = { "graph.microsoft.com" },
  sign_in = oauth {
    authorize = "https://login.microsoftonline.com/common/oauth2/v2.0/authorize",
    token = "https://login.microsoftonline.com/common/oauth2/v2.0/token",
    scopes = {
      "offline_access",
      "https://graph.microsoft.com/Mail.ReadWrite",
      "https://graph.microsoft.com/Mail.Send",
      "https://graph.microsoft.com/Calendars.ReadWrite",
      "https://graph.microsoft.com/MailboxSettings.Read",
    },
    params = { prompt = "select_account" },
  },
  setup = [[
Microsoft lets a program use your Outlook mail and calendar through an app registered in Microsoft Entra. You make one of your own, once.

**You have one already for another Microsoft connector here?** Use it again: add the permissions in step 4 to the same app, and paste the same Client ID below.

1. Open [Microsoft Entra app registrations](https://entra.microsoft.com/#view/Microsoft_AAD_RegisteredApps/ApplicationsListBlade) and choose **New registration**.
2. Name the app, such as `agentyard`. Under **Supported account types**, choose **Accounts in any organizational directory and personal Microsoft accounts**.
3. Under **Redirect URI**, choose **Public client/native (mobile & desktop)** and enter `http://127.0.0.1`, then choose **Register**. If the form won't take `127.0.0.1`, leave Redirect URI empty, register, then open **Manifest**, add `"http://127.0.0.1"` to `publicClient.redirectUris`, and save.
4. Open **API permissions** › **Add a permission** › **Microsoft Graph** › **Delegated permissions**, and add `Mail.ReadWrite`, `Mail.Send`, `Calendars.ReadWrite`, `MailboxSettings.Read` and `offline_access`. A work or school account may need an administrator to grant consent.
5. Open **Overview**, copy the **Application (client) ID**, paste it into **Client ID** below, leave **Client secret** empty, and choose **Sign in**.

An agent that may do **everything** sends mail without asking you. With **ask me to change** you see each mail, whole, before it goes. Guests of an event get Outlook's email when an agent invites them, changes the event or deletes it.

You can take the access back in [your Microsoft account](https://account.live.com/consent/Manage) or [My Apps](https://myapps.microsoft.com).
]],
}

local api = "https://graph.microsoft.com/v1.0"

-- ---- shared helpers

local function html_escape(s)
  return (s:gsub("&", "&amp;"):gsub("<", "&lt;"):gsub(">", "&gt;"):gsub("\r?\n", "<br>"))
end

local function person(r)
  local e = r and r.emailAddress
  if not e then
    return nil
  end
  if e.name and e.name ~= "" and e.name ~= e.address then
    return e.name .. " <" .. (e.address or "") .. ">"
  end
  return e.address
end

local function people_list(list)
  local out = {}
  for _, r in ipairs(list or {}) do
    local p = person(r)
    if p then
      out[#out + 1] = p
    end
  end
  return #out > 0 and out or nil
end

local function recipient(text)
  local clean = text:gsub("[\r\n]+", " ")
  local name, addr = clean:match("^%s*(.-)%s*<([^<>%s]+)>%s*$")
  if addr then
    return { emailAddress = { name = name ~= "" and name or nil, address = addr } }
  end
  local bare = clean:match("^%s*(%S+)%s*$")
  if not bare then
    error("empty email address", 0)
  end
  return { emailAddress = { address = bare } }
end

local function recipients(list)
  local out = {}
  for i, a in ipairs(list) do
    out[i] = recipient(a)
  end
  return out
end

-- ---- mail

local folders = {
  inbox = "inbox",
  sent = "sentitems",
  drafts = "drafts",
  deleted = "deleteditems",
  junk = "junkemail",
  archive = "archive",
}

local function mail_text(body)
  if not body or not body.content then
    return ""
  end
  if (body.contentType or ""):lower() == "html" then
    return html.text(body.content)
  end
  return body.content
end

tool {
  name = "search_mail",
  access = "read",
  about = "Find mail with Outlook's search words, such as: from:ann@example.com subject:invoice hasAttachments:yes. Without a query, returns the newest mail.",
  input = {
    { name = "query", about = "Left out: the newest mail", optional = true },
    { name = "folder", about = "inbox, sent, drafts, archive, deleted, junk, or a folder id. All mail if left out.", optional = true },
    { name = "limit", type = "integer", about = "How many, up to 50. 10 if left out.", optional = true },
  },
  run = function(a)
    local path = api .. "/me/messages"
    if a.folder and a.folder ~= "" then
      local key = folders[a.folder:lower()] or a.folder
      path = api .. "/me/mailFolders/" .. url.escape(key) .. "/messages"
    end
    local q = {
      ["$top"] = math.min(math.max(a.limit or 10, 1), 50),
      ["$select"] = "id,subject,from,toRecipients,receivedDateTime,isRead,hasAttachments,bodyPreview",
    }
    if a.query and a.query:find("%S") then
      local escaped = a.query:gsub("\\", "\\\\"):gsub('"', '\\"')
      q["$search"] = '"' .. escaped .. '"'
    else
      q["$orderby"] = "receivedDateTime desc"
    end
    local found = http.get(path, { query = q })
    local out = {}
    for _, m in ipairs(found.value or {}) do
      out[#out + 1] = {
        id = m.id, from = person(m.from), to = people_list(m.toRecipients),
        subject = m.subject or "(no subject)", date = m.receivedDateTime,
        unread = m.isRead == false or nil, attached = m.hasAttachments or nil,
        start = m.bodyPreview,
      }
    end
    return { messages = json.list(out), more = found["@odata.nextLink"] ~= nil }
  end,
}

tool {
  name = "read_mail",
  access = "read",
  about = "Read a mail: its text, and the names of what's attached",
  input = { { name = "id", about = "From search_mail" } },
  run = function(a)
    local m = http.get(api .. "/me/messages/" .. url.escape(a.id), { query = {
      ["$select"] = "id,subject,from,toRecipients,ccRecipients,receivedDateTime,isRead,body,webLink,hasAttachments",
      ["$expand"] = "attachments($select=name,contentType,size)",
    } })
    local attached = {}
    for _, f in ipairs(m.attachments or {}) do
      attached[#attached + 1] = { name = f.name, type = f.contentType, bytes = f.size }
    end
    return {
      id = m.id, from = person(m.from), to = people_list(m.toRecipients), cc = people_list(m.ccRecipients),
      subject = m.subject or "(no subject)", date = m.receivedDateTime, unread = m.isRead == false or nil,
      text = mail_text(m.body), attached = json.list(attached), url = m.webLink,
    }
  end,
}

local mail_fields = {
  { name = "to", type = "list", about = "Addresses, such as ann@example.com or Ann <ann@example.com>. May be left out when answers is given.", optional = true },
  { name = "cc", type = "list", optional = true },
  { name = "bcc", type = "list", optional = true },
  { name = "subject", about = "Left out for an answer: the mail's own", optional = true },
  { name = "text", about = "Plain text" },
  { name = "answers", about = "The id of the mail this answers", optional = true },
}

local function mail_overrides(a)
  local m = {}
  if a.to and #a.to > 0 then
    m.toRecipients = recipients(a.to)
  end
  if a.cc and #a.cc > 0 then
    m.ccRecipients = recipients(a.cc)
  end
  if a.bcc and #a.bcc > 0 then
    m.bccRecipients = recipients(a.bcc)
  end
  if a.subject then
    m.subject = a.subject
  end
  return next(m) ~= nil and m or nil
end

local function new_message(a)
  if not a.to or #a.to == 0 then
    error("to has nobody in it", 0)
  end
  local m = {
    subject = a.subject or "",
    body = { contentType = "Text", content = a.text },
    toRecipients = recipients(a.to),
  }
  if a.cc and #a.cc > 0 then
    m.ccRecipients = recipients(a.cc)
  end
  if a.bcc and #a.bcc > 0 then
    m.bccRecipients = recipients(a.bcc)
  end
  return m
end

tool {
  name = "draft",
  access = "write",
  about = "Write a draft, which waits in the user's Outlook Drafts for them to read and send",
  input = mail_fields,
  run = function(a)
    local d
    if a.answers then
      d = http.post(api .. "/me/messages/" .. url.escape(a.answers) .. "/createReply", {
        json = { comment = html_escape(a.text), message = mail_overrides(a) },
      })
    else
      d = http.post(api .. "/me/messages", { json = new_message(a) })
    end
    return { draft = d.id, url = d.webLink, note = "It's in the user's drafts. They send it." }
  end,
}

tool {
  name = "send",
  access = "write",
  about = "Send a mail at once. It can't be taken back: use draft if the user should read it first.",
  input = mail_fields,
  run = function(a)
    if a.answers then
      http.post(api .. "/me/messages/" .. url.escape(a.answers) .. "/reply", {
        json = { comment = html_escape(a.text), message = mail_overrides(a) },
      })
    else
      http.post(api .. "/me/sendMail", { json = { message = new_message(a), saveToSentItems = true } })
    end
    return { sent = true }
  end,
}

-- ---- calendar: days and times. A day is 2027-01-05; an event that lasts days
-- has its last day as its end here, where Outlook has the one after.

local function is_day(v)
  return v:find("^%d%d%d%d%-%d%d%-%d%d$") ~= nil
end

local function days_in(y, m)
  if m == 2 then
    return y % 4 == 0 and (y % 100 ~= 0 or y % 400 == 0) and 29 or 28
  end
  return (m == 4 or m == 6 or m == 9 or m == 11) and 30 or 31
end

local function shift(day, by)
  local y, m, d = day:match("^(%d+)-(%d+)-(%d+)$")
  y, m, d = math.tointeger(tonumber(y)), math.tointeger(tonumber(m)), math.tointeger(tonumber(d)) + by
  while d < 1 do
    m = m - 1
    if m < 1 then
      y, m = y - 1, 12
    end
    d = d + days_in(y, m)
  end
  while d > days_in(y, m) do
    d = d - days_in(y, m)
    m = m + 1
    if m > 12 then
      y, m = y + 1, 1
    end
  end
  return string.format("%04d-%02d-%02d", y, m, d)
end

local function clock(v)
  local at, rest = v:match("^(%d%d%d%d%-%d%d%-%d%dT%d%d:%d%d)(.*)$")
  if at then
    local seconds, more = rest:match("^(:%d%d)%.?%d*(.*)$")
    at, rest = at .. (seconds or ":00"), more or rest
    if rest == "" or rest == "Z" or rest:find("^[+-]%d%d:%d%d$") then
      return at, rest
    end
  end
  error(json.encode(v) .. " is no day or time: give 2027-01-05, or a time such as " .. time.now(), 0)
end

local function bound(v, last)
  if is_day(v) then
    return v .. (last and "T23:59:59-12:00" or "T00:00:00+14:00")
  end
  local at, offset = clock(v)
  if offset == "" then
    error(json.encode(v) .. " needs its offset from UTC, such as " .. time.now() .. ". Or give a day.", 0)
  end
  return at .. offset
end

-- to_utc shifts a time with a Z or ±HH:MM offset into a bare UTC dateTime,
-- since Graph's dateTimeTimeZone takes no offset inside dateTime.
local function to_utc(at, offset)
  if offset == "Z" then
    return at
  end
  local sign, oh, om = offset:match("^([+-])(%d%d):(%d%d)$")
  local delta = (math.tointeger(tonumber(oh)) * 60 + math.tointeger(tonumber(om))) * (sign == "+" and -1 or 1)
  local day, h, m, s = at:match("^(%d%d%d%d%-%d%d%-%d%d)T(%d%d):(%d%d):(%d%d)$")
  local total = math.tointeger(tonumber(h)) * 60 + math.tointeger(tonumber(m)) + delta
  local carry = 0
  while total < 0 do
    total = total + 1440
    carry = carry - 1
  end
  while total >= 1440 do
    total = total - 1440
    carry = carry + 1
  end
  if carry ~= 0 then
    day = shift(day, carry)
  end
  return string.format("%sT%02d:%02d:%s", day, total // 60, total % 60, s)
end

local function dt_tz(v, tz, last)
  if is_day(v) then
    return { dateTime = v .. (last and "T23:59:59" or "T00:00:00"), timeZone = tz }
  end
  local at, offset = clock(v)
  if offset ~= "" then
    return { dateTime = to_utc(at, offset), timeZone = "UTC" }
  end
  return { dateTime = at, timeZone = tz }
end

local function zone()
  local ok, r = pcall(http.get, api .. "/me/mailboxSettings/timeZone")
  if ok and type(r) == "table" and type(r.value) == "string" and r.value ~= "" then
    return r.value
  end
  return "UTC"
end

local function prefer_tz(tz)
  return { Prefer = 'outlook.timezone="' .. tz:gsub('"', "") .. '"' }
end

local function cal_events(cal)
  if cal and cal ~= "" then
    return api .. "/me/calendars/" .. url.escape(cal) .. "/events"
  end
  return api .. "/me/events"
end

local function cal_view(cal)
  if cal and cal ~= "" then
    return api .. "/me/calendars/" .. url.escape(cal) .. "/calendarView"
  end
  return api .. "/me/calendarView"
end

local function trim_dt(dt)
  if not dt or not dt.dateTime then
    return nil
  end
  return dt.dateTime:gsub("%.%d+$", "")
end

local function first_day(e)
  return (e.start and e.start.dateTime or ""):sub(1, 10)
end

local function last_day(e)
  local at = trim_dt(e["end"]) or ""
  if e.isAllDay then
    return shift(at:sub(1, 10), -1)
  end
  if at:sub(12, 19) == "00:00:00" and at:sub(1, 10) > first_day(e) then
    return shift(at:sub(1, 10), -1)
  end
  return at:sub(1, 10)
end

local answers = {
  accepted = "yes",
  declined = "no",
  tentativelyAccepted = "maybe",
  notResponded = "not answered",
  none = "not answered",
  organizer = "organizer",
}

local function show_event(e, whole)
  local guests = {}
  for _, g in ipairs(e.attendees or {}) do
    local who = person(g) or "?"
    local status = g.status and answers[g.status.response] or "?"
    guests[#guests + 1] = who .. ": " .. status
  end
  local text = whole and mail_text(e.body) or (e.bodyPreview or "")
  if text == "" then
    text = nil
  elseif not whole and #text > 300 then
    text = text:sub(1, utf8.offset(text, 0, 300) - 1) .. "…"
  end
  local mine = e.responseStatus and answers[e.responseStatus.response]
  if mine == "organizer" then
    mine = nil
  end
  local where = e.location and e.location.displayName
  if where == "" then
    where = nil
  end
  local meet = e.onlineMeeting and e.onlineMeeting.joinUrl or e.onlineMeetingUrl
  if meet == "" then
    meet = nil
  end
  return {
    id = e.id,
    series = e.seriesMasterId,
    title = e.subject or "(no title)",
    start = e.isAllDay and first_day(e) or trim_dt(e.start),
    ["end"] = e.isAllDay and last_day(e) or trim_dt(e["end"]),
    all_day = e.isAllDay or nil,
    where = where,
    text = text,
    guests = #guests > 0 and guests or nil,
    my_answer = mine,
    organizer = not e.isOrganizer and person(e.organizer) or nil,
    meet = meet,
    url = e.webLink,
  }
end

local calendar = { name = "calendar", about = "Its id, from calendars. The default calendar if left out.", optional = true }
local event_id = { name = "id", about = "From events. For one that repeats: that day's alone, or its series for all of them." }
local event_title = { name = "title", about = "Its title now, exactly: the user sees it when they're asked" }
local time_zone = { name = "time_zone", about = "Such as Europe/Berlin or Pacific Standard Time, for times without an offset. Outlook's time zone if left out.", optional = true }

-- known_event is the event an agent wants to change. The user is asked with its
-- title, so that has to be the event's.
local function known_event(a, tz)
  local e = http.get(cal_events(a.calendar) .. "/" .. url.escape(a.id), { headers = prefer_tz(tz or "UTC") })
  if e.isCancelled then
    error("that event was cancelled", 0)
  end
  local is = e.subject or "(no title)"
  if is ~= a.title then
    error("that event's title is " .. json.encode(is) .. ", not " .. json.encode(a.title) .. ": give it as it is", 0)
  end
  return e
end

tool {
  name = "calendars",
  access = "read",
  about = "The calendars in Outlook, with their ids",
  run = function()
    local out = {}
    for i, c in ipairs(http.get(api .. "/me/calendars", { query = { ["$top"] = 100 } }).value or {}) do
      out[i] = { id = c.id, name = c.name, own = c.isDefaultCalendar, can_edit = c.canEdit, owner = c.owner and c.owner.address }
    end
    return json.list(out)
  end,
}

tool {
  name = "events",
  access = "read",
  about = "What's on the calendar, in order. Also says what time it is now, and Outlook's time zone.",
  input = {
    { name = "from", about = "A day, such as 2027-01-05, or a time with its offset, such as 2027-01-05T09:00:00+01:00. Now if left out.", optional = true },
    { name = "to", about = "The same. A day is included. 30 days after from if left out.", optional = true },
    { name = "query", about = "Words in the title, text, place or guests", optional = true },
    { name = "limit", type = "integer", about = "How many, up to 100. 20 if left out.", optional = true },
    calendar,
  },
  run = function(a)
    local limit = math.min(math.max(a.limit or 20, 1), 100)
    local from = a.from or time.now()
    local to = a.to or shift(from:sub(1, 10), 30)
    local day_from, day_to = is_day(from) and from, is_day(to) and to
    local tz = zone()
    local needle = a.query and a.query:find("%S") and a.query:lower() or nil
    local found = http.get(cal_view(a.calendar), {
      headers = prefer_tz(tz),
      query = {
        startDateTime = bound(from),
        endDateTime = bound(to, true),
        ["$orderby"] = "start/dateTime",
        ["$top"] = math.min(limit + ((day_from or day_to or needle) and 100 or 0), 200),
      },
    })
    local out, more = {}, found["@odata.nextLink"] ~= nil
    for _, e in ipairs(found.value or {}) do
      if not e.isCancelled and e.start and e["end"]
          and not (day_from and last_day(e) < day_from)
          and not (day_to and first_day(e) > day_to) then
        local shown = show_event(e)
        local ok = true
        if needle then
          local hay = table.concat({
            shown.title or "", shown.text or "", shown.where or "",
            shown.guests and table.concat(shown.guests, " ") or "",
          }, "\n"):lower()
          ok = hay:find(needle, 1, true) ~= nil
        end
        if ok then
          if #out == limit then
            more = true
            break
          end
          out[#out + 1] = shown
        end
      end
    end
    return { now = time.now(), time_zone = tz, events = json.list(out), more = more }
  end,
}

tool {
  name = "event",
  access = "read",
  about = "One calendar event, with all its text",
  input = { event_id, calendar },
  run = function(a)
    local tz = zone()
    local e = http.get(cal_events(a.calendar) .. "/" .. url.escape(a.id), { headers = prefer_tz(tz) })
    local shown = show_event(e, true)
    shown.time_zone = tz
    return shown
  end,
}

tool {
  name = "busy",
  access = "read",
  posts = true,
  about = "When people are busy, to find a time that suits all. Not what they do then.",
  input = {
    { name = "people", type = "list", about = "Email addresses" },
    { name = "from", about = "A day, such as 2027-01-05, or a time with its offset" },
    { name = "to", about = "The same. A day is included." },
  },
  run = function(a)
    if #a.people == 0 then
      error("people has nobody in it", 0)
    end
    local tz = zone()
    local got = http.post(api .. "/me/calendar/getSchedule", {
      headers = prefer_tz(tz),
      json = {
        schedules = a.people,
        startTime = dt_tz(a.from, tz, false),
        endTime = dt_tz(a.to, tz, true),
        availabilityViewInterval = 30,
      },
    })
    local out = {}
    for _, s in ipairs(got.value or {}) do
      local who = s.scheduleId or "?"
      if s.error then
        out[who] = s.error.message or "can't be seen"
      else
        local slots = {}
        for _, item in ipairs(s.scheduleItems or {}) do
          slots[#slots + 1] = {
            start = trim_dt(item.start),
            ["end"] = trim_dt(item["end"]),
            status = item.status,
          }
        end
        out[who] = json.list(slots)
      end
    end
    return { time_zone = tz, busy = out }
  end,
}

local function event_span(a, tz)
  if is_day(a.start) ~= is_day(a["end"]) then
    error("start and end are both days, or both times", 0)
  end
  if is_day(a.start) then
    if a["end"] < a.start then
      error("it ends before it starts", 0)
    end
    return { dateTime = a.start .. "T00:00:00", timeZone = tz }, { dateTime = shift(a["end"], 1) .. "T00:00:00", timeZone = tz }, true
  end
  local s, so = clock(a.start)
  local e, eo = clock(a["end"])
  if so ~= "" and eo ~= "" then
    local su, eu = to_utc(s, so), to_utc(e, eo)
    if eu <= su then
      error("it ends before it starts", 0)
    end
    return { dateTime = su, timeZone = "UTC" }, { dateTime = eu, timeZone = "UTC" }, false
  end
  if so == eo and e <= s then
    error("it ends before it starts", 0)
  end
  local sdt = so ~= "" and { dateTime = to_utc(s, so), timeZone = "UTC" } or { dateTime = s, timeZone = tz }
  local edt = eo ~= "" and { dateTime = to_utc(e, eo), timeZone = "UTC" } or { dateTime = e, timeZone = tz }
  return sdt, edt, false
end

tool {
  name = "create_event",
  access = "write",
  about = "Create a calendar event. Guests get an email with the invitation.",
  input = {
    { name = "title" },
    { name = "start", about = "A time, such as 2027-01-05T09:00, or a day for a whole one" },
    { name = "end", about = "The same. For whole days: the last one." },
    time_zone,
    { name = "guests", type = "list", about = "Email addresses", optional = true },
    { name = "where", optional = true },
    { name = "text", optional = true },
    { name = "meet", type = "boolean", about = "With an online meeting link", optional = true },
    calendar,
  },
  run = function(a)
    local tz = a.time_zone or zone()
    local start_dt, end_dt, all_day = event_span(a, tz)
    local e = { subject = a.title, start = start_dt, ["end"] = end_dt, isAllDay = all_day }
    if a.where then
      e.location = { displayName = a.where }
    end
    if a.text then
      e.body = { contentType = "Text", content = a.text }
    end
    if a.guests and #a.guests > 0 then
      e.attendees = {}
      for i, g in ipairs(a.guests) do
        local r = recipient(g)
        e.attendees[i] = { emailAddress = r.emailAddress, type = "required" }
      end
    end
    if a.meet then
      e.isOnlineMeeting = true
    end
    local created = http.post(cal_events(a.calendar), { headers = prefer_tz(tz), json = e })
    local shown = show_event(created, true)
    shown.time_zone = tz
    return shown
  end,
}

tool {
  name = "change_event",
  access = "write",
  about = "Change a calendar event: only what's given. Its guests get an email.",
  input = {
    event_id, event_title,
    { name = "new_title", optional = true },
    { name = "start", about = "With end", optional = true },
    { name = "end", optional = true },
    time_zone,
    { name = "where", optional = true },
    { name = "text", optional = true },
    { name = "add_guests", type = "list", about = "Email addresses", optional = true },
    { name = "remove_guests", type = "list", optional = true },
    calendar,
  },
  run = function(a)
    local tz = a.time_zone or zone()
    local e = known_event(a, tz)
    local new = {}
    if a.new_title then
      new.subject = a.new_title
    end
    if a.where then
      new.location = { displayName = a.where }
    end
    if a.text then
      new.body = { contentType = "Text", content = a.text }
    end
    if (a.start == nil) ~= (a["end"] == nil) then
      error("give both start and end", 0)
    end
    if a.start then
      new.start, new["end"], new.isAllDay = event_span(a, tz)
    end
    if a.add_guests or a.remove_guests then
      local out, gone, there = {}, {}, {}
      for _, g in ipairs(a.remove_guests or {}) do
        gone[g:lower()] = true
      end
      for _, g in ipairs(e.attendees or {}) do
        local at = (g.emailAddress and g.emailAddress.address or ""):lower()
        there[at] = true
        if gone[at] then
          gone[at] = nil
        else
          out[#out + 1] = { emailAddress = g.emailAddress, type = g.type or "required" }
        end
      end
      local missing = next(gone)
      if missing then
        error(missing .. " isn't a guest", 0)
      end
      for _, g in ipairs(a.add_guests or {}) do
        local r = recipient(g)
        if not there[r.emailAddress.address:lower()] then
          out[#out + 1] = { emailAddress = r.emailAddress, type = "required" }
        end
      end
      new.attendees = json.list(out)
    end
    if next(new) == nil then
      error("nothing to change was given", 0)
    end
    local updated = http.patch(cal_events(a.calendar) .. "/" .. url.escape(e.id), { headers = prefer_tz(tz), json = new })
    local shown = show_event(updated, true)
    shown.time_zone = tz
    return shown
  end,
}

tool {
  name = "answer_event",
  access = "write",
  about = "Answer a meeting invitation. The organizer is told.",
  input = {
    event_id, event_title,
    { name = "answer", about = "yes, no or maybe" },
    { name = "comment", about = "Optional note for the organizer", optional = true },
    calendar,
  },
  run = function(a)
    local action = ({ yes = "accept", no = "decline", maybe = "tentativelyAccept" })[a.answer]
    if not action then
      error("answer is yes, no or maybe", 0)
    end
    local e = known_event(a)
    if e.isOrganizer then
      error("the user is the organizer of this event, so there's nothing to answer", 0)
    end
    http.post(cal_events(a.calendar) .. "/" .. url.escape(e.id) .. "/" .. action, {
      json = { comment = a.comment, sendResponse = true },
    })
    return { answered = a.answer, title = a.title }
  end,
}

tool {
  name = "delete_event",
  access = "write",
  about = "Delete a calendar event. Its guests get an email that it's off.",
  input = { event_id, event_title, calendar },
  run = function(a)
    local e = known_event(a)
    http.delete(cal_events(a.calendar) .. "/" .. url.escape(e.id))
    return "Deleted " .. a.title
  end,
}
