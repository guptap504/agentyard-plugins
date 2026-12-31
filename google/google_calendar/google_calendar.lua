-- Google Calendar: what's on, when people are free, and events.

connector {
  name = "google_calendar",
  title = "Google Calendar",
  about = "Google Calendar: see what's on and when people are free, create and change events, answer invitations",
  hosts = { "www.googleapis.com" },
  sign_in = google {
    "https://www.googleapis.com/auth/calendar.readonly",
    "https://www.googleapis.com/auth/calendar.events",
  },
  setup = [[
Google lets a program use your calendar only through an app registered with Google. You make one of your own, once. It costs nothing, and only your account can use it, so Google doesn't have to review it.

**You have one already for another Google connector here?** Use it again: do only steps 5 and 6, with the same file.

1. Open [Google's page for a personal app](https://console.cloud.google.com/auth/overview/personal?clientType=desktop&isAgent=true), signed in with the account whose calendar it is.
2. Under **Select Project**, choose **Create a new project**.
3. Name the app, such as `agentyard`. Keep the type **Desktop app** and **Use this client for an AI-powered agent**, and create it.
4. Download the file with the client's secret, and keep it. Google shows the secret only then.
5. Turn on the [Google Calendar API](https://console.cloud.google.com/flows/enableapi?apiid=calendar-json.googleapis.com) in the same project.
6. Choose **From the file Google gave…** below, then **Sign in**. Your browser opens. Tick both permissions there: seeing your calendars, and changing events.

Guests of an event get Google's email when an agent invites them, changes the event or cancels it.

You can take the access back in [your Google account](https://myaccount.google.com/connections). If you change your Google password, sign in again here.
]],
}

local api = "https://www.googleapis.com/calendar/v3"

-- ---- days and times. A day is 2027-01-05; an event that lasts days has its
-- last day as its end here, where Google has the one after.

local function is_day(v)
  return v:find("^%d%d%d%d%-%d%d%-%d%d$") ~= nil
end

local function days_in(y, m)
  if m == 2 then
    return y % 4 == 0 and (y % 100 ~= 0 or y % 400 == 0) and 29 or 28
  end
  return (m == 4 or m == 6 or m == 9 or m == 11) and 30 or 31
end

-- shift is the day after, or with -1 the day before.
local function shift(day, by)
  local y, m, d = day:match("^(%d+)-(%d+)-(%d+)$")
  y, m, d = math.tointeger(tonumber(y)), math.tointeger(tonumber(m)), math.tointeger(tonumber(d)) + by
  if d < 1 then
    m = m - 1
    if m < 1 then
      y, m = y - 1, 12
    end
    d = days_in(y, m)
  elseif d > days_in(y, m) then
    m, d = m + 1, 1
    if m > 12 then
      y, m = y + 1, 1
    end
  end
  return string.format("%04d-%02d-%02d", y, m, d)
end

-- clock takes a time apart: with its seconds, and its offset from UTC if it
-- has one.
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

-- bound is a side of the time to look in, for Google. A day there is one
-- somewhere on Earth, and what isn't on it in the calendar is left out later.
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

local function first_day(e)
  return (e.start.date or e.start.dateTime or ""):sub(1, 10)
end

local function last_day(e)
  if e["end"].date then
    return shift(e["end"].date, -1)
  end
  local at = e["end"].dateTime or ""
  if at:sub(12, 19) == "00:00:00" and at:sub(1, 10) > first_day(e) then
    return shift(at:sub(1, 10), -1)
  end
  return at:sub(1, 10)
end

-- ---- events

local function events(calendar)
  return api .. "/calendars/" .. url.escape(calendar or "primary") .. "/events"
end

local function zone(calendar)
  return http.get(api .. "/calendars/" .. url.escape(calendar or "primary")).timeZone
end

local answers = { accepted = "yes", declined = "no", tentative = "maybe", needsAction = "not answered" }

local function show(e, whole)
  local guests, mine = {}, nil
  for _, g in ipairs(e.attendees or {}) do
    guests[#guests + 1] = (g.displayName and g.displayName .. " <" .. (g.email or "") .. ">" or g.email or "?") .. ": " .. (answers[g.responseStatus] or "?")
    if g.self then
      mine = answers[g.responseStatus]
    end
  end
  local text = e.description and html.text(e.description)
  if text and not whole and #text > 300 then
    text = text:sub(1, utf8.offset(text, 0, 300) - 1) .. "…"
  end
  return {
    id = e.id, series = e.recurringEventId, repeats = e.recurrence and json.list(e.recurrence), title = e.summary or "(no title)",
    start = e.start.date or e.start.dateTime, ["end"] = e["end"].date and last_day(e) or e["end"].dateTime,
    where = e.location, text = text, guests = #guests > 0 and guests or nil, my_answer = mine,
    organizer = e.organizer and not e.organizer.self and (e.organizer.displayName or e.organizer.email) or nil,
    meet = e.hangoutLink, url = e.htmlLink,
  }
end

local calendar = { name = "calendar", about = "Its id, from calendars. The user's own if left out.", optional = true }
local id = { name = "id", about = "From events. For one that repeats: that day's alone, or its series for all of them." }
local title = { name = "title", about = "Its title now, exactly: the user sees it when they're asked" }

-- known is the event an agent wants to change. The user is asked with its
-- title, so that has to be the event's.
local function known(a)
  local e = http.get(events(a.calendar) .. "/" .. url.escape(a.id))
  if e.status == "cancelled" then
    error("that event was deleted", 0)
  end
  local is = e.summary or "(no title)"
  if is ~= a.title then
    error("that event's title is " .. json.encode(is) .. ", not " .. json.encode(a.title) .. ": give it as it is", 0)
  end
  return e
end

tool {
  name = "calendars",
  access = "read",
  about = "The calendars the user has, with their ids",
  run = function()
    local out = {}
    for i, c in ipairs(http.get(api .. "/users/me/calendarList", { query = { maxResults = 250 } }).items or {}) do
      out[i] = { id = c.id, name = c.summaryOverride or c.summary, own = c.primary, access = c.accessRole, time_zone = c.timeZone }
    end
    return json.list(out)
  end,
}

tool {
  name = "events",
  access = "read",
  about = "What's on, in order. Also says what time it is now, and the calendar's time zone.",
  input = {
    { name = "from", about = "A day, such as 2027-01-05, or a time with its offset, such as 2027-01-05T09:00:00+01:00. Now if left out.", optional = true },
    { name = "to", about = "The same. A day is included.", optional = true },
    { name = "query", about = "Words in the title, text, place or guests", optional = true },
    { name = "limit", type = "integer", about = "How many, up to 100. 20 if left out.", optional = true },
    calendar,
  },
  run = function(a)
    local limit = math.min(math.max(a.limit or 20, 1), 100)
    local from, to = a.from or time.now(), a.to
    local day_from, day_to = is_day(from) and from, to and is_day(to) and to
    local found = http.get(events(a.calendar), { query = {
      timeMin = bound(from), timeMax = to and bound(to, true), q = a.query,
      singleEvents = true, orderBy = "startTime", maxResults = limit + ((day_from or day_to) and 100 or 0),
    } })
    local out, more = {}, found.nextPageToken ~= nil
    for _, e in ipairs(found.items or {}) do
      if e.start and e["end"] and not (day_from and last_day(e) < day_from) and not (day_to and first_day(e) > day_to) then
        if #out == limit then
          more = true
          break
        end
        out[#out + 1] = show(e)
      end
    end
    return { now = time.now(), time_zone = found.timeZone, events = json.list(out), more = more }
  end,
}

tool {
  name = "event",
  access = "read",
  about = "One event, with all its text",
  input = { id, calendar },
  run = function(a)
    return show(http.get(events(a.calendar) .. "/" .. url.escape(a.id)), true)
  end,
}

tool {
  name = "busy",
  access = "read",
  posts = true,
  about = "When people are busy, to find a time that suits all. Not what they do then.",
  input = {
    { name = "people", type = "list", about = "Email addresses. The user is always among them." },
    { name = "from", about = "A day, such as 2027-01-05, or a time with its offset" },
    { name = "to", about = "The same. A day is included." },
  },
  run = function(a)
    local who = { { id = "primary" } }
    for _, p in ipairs(a.people) do
      who[#who + 1] = { id = p }
    end
    local tz = zone()
    local got = http.post(api .. "/freeBusy", { json = { timeMin = bound(a.from), timeMax = bound(a.to, true), timeZone = tz, items = who } })
    local out = {}
    for _, p in ipairs(who) do
      local c = got.calendars and got.calendars[p.id] or {}
      local name = p.id == "primary" and "the user" or p.id
      out[name] = c.errors and #c.errors > 0 and "can't be seen by the user" or json.list(c.busy or {})
    end
    return { time_zone = tz, busy = out }
  end,
}

-- span gives an event's start and end, for Google.
local function span(a)
  if is_day(a.start) ~= is_day(a["end"]) then
    error("start and end are both days, or both times", 0)
  end
  if is_day(a.start) then
    if a["end"] < a.start then
      error("it ends before it starts", 0)
    end
    return { date = a.start }, { date = shift(a["end"], 1) }
  end
  local s, so = clock(a.start)
  local e, eo = clock(a["end"])
  if so == eo and e <= s then
    error("it ends before it starts", 0)
  end
  local tz = a.time_zone or zone(a.calendar)
  return { dateTime = s .. so, timeZone = tz }, { dateTime = e .. eo, timeZone = tz }
end

local time_zone = { name = "time_zone", about = "Such as Europe/Berlin, for times without an offset. The calendar's if left out.", optional = true }

tool {
  name = "create",
  access = "write",
  about = "Create an event. Guests get an email with the invitation.",
  input = {
    { name = "title" },
    { name = "start", about = "A time, such as 2027-01-05T09:00, or a day for a whole one" },
    { name = "end", about = "The same. For whole days: the last one." },
    time_zone,
    { name = "guests", type = "list", about = "Email addresses", optional = true },
    { name = "where", optional = true },
    { name = "text", optional = true },
    { name = "repeats", about = "A rule, such as FREQ=WEEKLY;BYDAY=MO,WE;COUNT=10", optional = true },
    { name = "meet", type = "boolean", about = "With a Google Meet link", optional = true },
    calendar,
  },
  run = function(a)
    local e = { summary = a.title, location = a.where, description = a.text }
    e.start, e["end"] = span(a)
    if a.repeats then
      e.recurrence = { a.repeats:find("^%u+:") and a.repeats or "RRULE:" .. a.repeats }
    end
    if a.guests and #a.guests > 0 then
      e.attendees = {}
      for i, g in ipairs(a.guests) do
        e.attendees[i] = { email = g }
      end
    end
    if a.meet then
      e.conferenceData = { createRequest = { requestId = base64.url(time.now() .. a.title):sub(1, 60), conferenceSolutionKey = { type = "hangoutsMeet" } } }
    end
    return show(http.post(events(a.calendar), { query = { sendUpdates = "all", conferenceDataVersion = 1 }, json = e }), true)
  end,
}

tool {
  name = "change",
  access = "write",
  about = "Change an event: only what's given. Its guests get an email.",
  input = {
    id, title,
    { name = "new_title", optional = true },
    { name = "start", about = "With end. A time stays a time, and a day a day.", optional = true },
    { name = "end", optional = true },
    time_zone,
    { name = "where", optional = true },
    { name = "text", optional = true },
    { name = "add_guests", type = "list", about = "Email addresses", optional = true },
    { name = "remove_guests", type = "list", optional = true },
    calendar,
  },
  run = function(a)
    local e = known(a)
    local new = { summary = a.new_title, location = a.where, description = a.text }
    if (a.start == nil) ~= (a["end"] == nil) then
      error("give both start and end", 0)
    end
    if a.start then
      if is_day(a.start) ~= (e.start.date ~= nil) then
        error("an event of whole days can't get a time, nor the other way round: create a new one, and delete this", 0)
      end
      new.start, new["end"] = span(a)
    end
    if a.add_guests or a.remove_guests then
      if e.attendeesOmitted then
        error("Google doesn't give all the guests of this event, so they can't be changed here", 0)
      end
      local out, gone, there = {}, {}, {}
      for _, g in ipairs(a.remove_guests or {}) do
        gone[g:lower()] = true
      end
      for _, g in ipairs(e.attendees or {}) do
        local at = (g.email or ""):lower()
        there[at] = true
        if gone[at] then
          gone[at] = nil
        else
          out[#out + 1] = g
        end
      end
      local missing = next(gone)
      if missing then
        error(missing .. " isn't a guest", 0)
      end
      for _, g in ipairs(a.add_guests or {}) do
        if not there[g:lower()] then
          out[#out + 1] = { email = g }
        end
      end
      new.attendees = json.list(out)
    end
    if next(new) == nil then
      error("nothing to change was given", 0)
    end
    return show(http.patch(events(a.calendar) .. "/" .. url.escape(e.id), { query = { sendUpdates = "all" }, json = new }), true)
  end,
}

tool {
  name = "answer",
  access = "write",
  about = "Answer an invitation. The organizer is told.",
  input = { id, title, { name = "answer", about = "yes, no or maybe" }, calendar },
  run = function(a)
    local is = ({ yes = "accepted", no = "declined", maybe = "tentative" })[a.answer]
    if not is then
      error("answer is yes, no or maybe", 0)
    end
    local e = known(a)
    local me
    for _, g in ipairs(e.attendees or {}) do
      if g.self then
        me = g
      end
    end
    if not me or e.attendeesOmitted then
      error("the user isn't among its guests, so there's nothing to answer", 0)
    end
    me.responseStatus = is
    return show(http.patch(events(a.calendar) .. "/" .. url.escape(e.id), { query = { sendUpdates = "all" }, json = { attendees = e.attendees } }))
  end,
}

tool {
  name = "delete",
  access = "write",
  about = "Delete an event. Its guests get an email that it's off.",
  input = { id, title, calendar },
  run = function(a)
    local e = known(a)
    http.delete(events(a.calendar) .. "/" .. url.escape(e.id), { query = { sendUpdates = "all" } })
    return "Deleted " .. a.title
  end,
}
