-- Google Slides: read a presentation, and make and change its slides.

connector {
  name = "google_slides",
  title = "Google Slides",
  about = "Presentations in Google Slides: read them, add and change slides, create new ones",
  hosts = { "slides.googleapis.com" },
  sign_in = google { "https://www.googleapis.com/auth/presentations" },
  setup = [[
Google lets a program use your presentations only through an app registered with Google. You make one of your own, once. It costs nothing, and only your account can use it, so Google doesn't have to review it.

**You have one already for another Google connector here?** Use it again: do only steps 5 and 6, with the same file.

1. Open [Google's page for a personal app](https://console.cloud.google.com/auth/overview/personal?clientType=desktop&isAgent=true), signed in with the account whose presentations it is.
2. Under **Select Project**, choose **Create a new project**.
3. Name the app, such as `agentyard`. Keep the type **Desktop app** and **Use this client for an AI-powered agent**, and create it.
4. Download the file with the client's secret, and keep it. Google shows the secret only then.
5. Turn on the [Google Slides API](https://console.cloud.google.com/flows/enableapi?apiid=slides.googleapis.com) in the same project.
6. Choose **From the file Google gave…** below, then **Sign in**. Your browser opens. Say yes to seeing and changing your presentations there.

It opens a presentation by its link or id. For an agent to find one by its name, give it the Google Drive connector too. It writes titles, text and notes in the look the presentation has; it adds no pictures.

You can take the access back in [your Google account](https://myaccount.google.com/connections). If you change your Google password, sign in again here.
]],
}

local api = "https://slides.googleapis.com/v1/presentations"

local function ref(text)
  local id = text:match("/d/([%w_-]+)") or text:match("^%s*([%w_-]+)%s*$")
  if not id then
    error("that's no id or link of a presentation: " .. text, 0)
  end
  return id
end

local function link(id)
  return "https://docs.google.com/presentation/d/" .. id .. "/edit"
end

local function open(id)
  local p = http.get(api .. "/" .. ref(id), { query = {
    fields = "presentationId,title,revisionId,slides(objectId,slideProperties(notesPage(notesProperties,pageElements(objectId,shape(text)))),pageElements(objectId,shape(placeholder,text),table(tableRows(tableCells(text))),elementGroup,image(sourceUrl)))",
  } })
  p.slides = p.slides or {}
  return p
end

-- known is the presentation an agent wants to change. The user is asked with
-- its title, so that has to be its own.
local function known(a)
  local p = open(a.presentation)
  if p.title ~= a.title then
    error("that presentation's title is " .. json.encode(p.title) .. ", not " .. json.encode(a.title) .. ": give it as it is", 0)
  end
  return p
end

-- units is how long a text is for Google, which counts in UTF-16.
local function units(s)
  local _, wide = s:gsub("[\240-\247]", "")
  return utf8.len(s) + wide
end

-- words is a shape's text, a line each, with its bullets.
local function words(text)
  local out = {}
  for _, e in ipairs(text and text.textElements or {}) do
    if e.paragraphMarker and e.paragraphMarker.bullet then
      out[#out + 1] = ("  "):rep(e.paragraphMarker.bullet.nestingLevel or 0) .. "- "
    elseif e.textRun then
      out[#out + 1] = (e.textRun.content or ""):gsub("\11", " ")
    elseif e.autoText then
      out[#out + 1] = e.autoText.content or ""
    end
  end
  return (table.concat(out):gsub("%s+$", ""))
end

-- holder is the shape on a slide that holds its title, or its text.
local function holder(slide, ...)
  for _, kind in ipairs({ ... }) do
    for _, e in ipairs(slide.pageElements or {}) do
      if e.shape and e.shape.placeholder and e.shape.placeholder.type == kind then
        return e
      end
    end
  end
end

local function title_of(slide)
  return holder(slide, "TITLE", "CENTERED_TITLE")
end

local function heading(slide)
  local e = title_of(slide)
  return e and words(e.shape.text) or ""
end

local function notes(slide)
  local page = slide.slideProperties and slide.slideProperties.notesPage or {}
  local id = page.notesProperties and page.notesProperties.speakerNotesObjectId
  for _, e in ipairs(page.pageElements or {}) do
    if e.objectId == id and e.shape then
      return id, words(e.shape.text)
    end
  end
  return id, ""
end

-- slide is the one of that number, if its title is what the agent said it is.
local function slide(p, a)
  local s = p.slides[a.slide]
  if not s then
    error("there's no slide " .. a.slide .. ": it has " .. #p.slides, 0)
  end
  if heading(s) ~= a.heading then
    error("the title of slide " .. a.slide .. " is " .. json.encode(heading(s)) .. ", not " .. json.encode(a.heading) .. ": give it as it is", 0)
  end
  return s
end

local function update(id, revision, requests)
  return http.post(api .. "/" .. id .. ":batchUpdate", { json = { requests = requests, writeControl = revision and { requiredRevisionId = revision } } })
end

-- write adds the requests that put text in an empty shape. A line that
-- begins with "- " is a bullet.
local function write(requests, id, text)
  local lines, lists, at = {}, {}, 0
  text = text:gsub("\r\n?", "\n"):gsub("%s+$", "")
  if text == "" then
    return
  end
  for given in (text .. "\n"):gmatch("(.-)\n") do
    local line = given
    local indent, item = line:match("^(%s*)[-*]%s+(.*)$")
    if item then
      line = ("\t"):rep(math.min(#indent:gsub("\t", "  ") // 2, 8)) .. item
    end
    local to = at + units(line)
    local before = lists[#lists]
    if item and before and before.to + 1 == at then
      before.to = to
    elseif item then
      lists[#lists + 1] = { from = at, to = to }
    end
    lines[#lines + 1] = line
    at = to + 1
  end
  requests[#requests + 1] = { insertText = { objectId = id, insertionIndex = 0, text = table.concat(lines, "\n") } }
  -- From the last: each takes the tabs that say how deep an item is, and so
  -- moves what's after it.
  for i = #lists, 1, -1 do
    if lists[i].to > lists[i].from then
      requests[#requests + 1] = { createParagraphBullets = { objectId = id, textRange = { type = "FIXED_RANGE", startIndex = lists[i].from, endIndex = lists[i].to }, bulletPreset = "BULLET_DISC_CIRCLE_SQUARE" } }
    end
  end
end

-- rewrite is write in a shape that may have a text.
local function rewrite(requests, id, was, text)
  if was ~= "" then
    requests[#requests + 1] = { deleteText = { objectId = id, textRange = { type = "ALL" } } }
  end
  write(requests, id, text)
end

local presentation = { name = "presentation", about = "Its link, or the id in it" }
local title = { name = "title", about = "The presentation's title, exactly: the user sees it when they're asked" }
local number = { name = "slide", type = "integer", about = "Its number, from 1" }
local head = { name = "heading", about = "That slide's title now, exactly: the user sees it when they're asked. \"\" if it has none." }
local body = "Its text. A line that begins with \"- \" is a bullet, with two spaces before it one deeper."

tool {
  name = "read",
  access = "read",
  about = "Read a presentation: each slide's title, texts, tables and speaker notes",
  input = { presentation, { name = "from", type = "integer", about = "The first slide to read, for a long one", optional = true }, { name = "to", type = "integer", optional = true } },
  run = function(a)
    local p, out = open(a.presentation), {}
    for n = math.max(a.from or 1, 1), math.min(a.to or #p.slides, #p.slides) do
      local s = p.slides[n]
      local top, texts, pictures = title_of(s), {}, 0
      local function add(list)
        for _, e in ipairs(list or {}) do
          if e.shape and e ~= top then
            local text = words(e.shape.text)
            if text ~= "" then
              texts[#texts + 1] = text
            end
          elseif e.table then
            local rows = {}
            for i, r in ipairs(e.table.tableRows or {}) do
              local cells = {}
              for j, c in ipairs(r.tableCells or {}) do
                cells[j] = words(c.text):gsub("%s*\n%s*", " "):gsub("|", "\\|")
              end
              rows[i] = "| " .. table.concat(cells, " | ") .. " |"
            end
            texts[#texts + 1] = table.concat(rows, "\n")
          elseif e.image then
            pictures = pictures + 1
          elseif e.elementGroup then
            add(e.elementGroup.children)
          end
        end
      end
      add(s.pageElements)
      local _, said = notes(s)
      out[#out + 1] = { slide = n, heading = heading(s), text = #texts > 0 and texts or nil, pictures = pictures > 0 and pictures or nil, notes = said ~= "" and said or nil }
    end
    return { id = p.presentationId, title = p.title, url = link(p.presentationId), count = #p.slides, slides = json.list(out) }
  end,
}

tool {
  name = "create",
  access = "write",
  about = "Create a presentation with its first slide, at the top of the user's Drive. Then add_slide for the others.",
  input = { { name = "title" }, { name = "subtitle", optional = true } },
  run = function(a)
    local p = http.post(api, { json = { title = a.title } })
    local out = { id = p.presentationId, title = a.title, url = link(p.presentationId), slides = #(p.slides or {}) }
    local first, requests = p.slides and p.slides[1] or {}, {}
    local top, sub = title_of(first), holder(first, "SUBTITLE")
    if top then
      write(requests, top.objectId, a.title)
    end
    if sub and a.subtitle then
      write(requests, sub.objectId, a.subtitle)
    end
    if #requests > 0 then
      local ok, why = pcall(update, p.presentationId, nil, requests)
      if not ok then
        out.note = "Its first slide is empty: " .. tostring(why)
      end
    else
      out.note = "It has no slide with a title yet."
    end
    return out
  end,
}

tool {
  name = "add_slide",
  access = "write",
  about = "Add a slide with a title and text, in the presentation's own look",
  input = {
    presentation, title,
    { name = "heading", about = "The new slide's title" },
    { name = "text", about = body, optional = true },
    { name = "notes", about = "What the speaker says", optional = true },
    { name = "at", type = "integer", about = "Its number. The last if left out.", optional = true },
  },
  run = function(a)
    local p = known(a)
    local at = math.min(math.max(a.at or #p.slides + 1, 1), #p.slides + 1)
    local id = "agentyard_" .. time.now():gsub("%D", "") .. "_" .. #p.slides .. "_" .. math.random(1000, 9999)
    local filled = a.text and a.text:find("%S")
    local map = { { layoutPlaceholder = { type = "TITLE", index = 0 }, objectId = id .. "_t" } }
    if filled then
      map[2] = { layoutPlaceholder = { type = "BODY", index = 0 }, objectId = id .. "_b" }
    end
    local requests = { { createSlide = {
      objectId = id, insertionIndex = at - 1, placeholderIdMappings = map,
      slideLayoutReference = { predefinedLayout = filled and "TITLE_AND_BODY" or "TITLE_ONLY" },
    } } }
    write(requests, id .. "_t", a.heading)
    if filled then
      write(requests, id .. "_b", a.text)
    end
    update(p.presentationId, p.revisionId, requests)
    local out = { slide = at, url = link(p.presentationId) .. "#slide=id." .. id }
    if a.notes and a.notes:find("%S") then
      -- Where they go is known once the slide is there.
      local ok, why = pcall(function()
        for _, s in ipairs(open(p.presentationId).slides) do
          if s.objectId == id then
            local more = {}
            write(more, (notes(s)), a.notes)
            return update(p.presentationId, nil, more)
          end
        end
        error("it isn't there any more", 0)
      end)
      if not ok then
        out.note = "The slide is there, but its notes weren't written: " .. tostring(why)
      end
    end
    return out
  end,
}

tool {
  name = "change_slide",
  access = "write",
  about = "Write a slide's title, text or notes anew: only what's given, and all of that",
  input = {
    presentation, title, number, head,
    { name = "new_heading", optional = true },
    { name = "text", about = body, optional = true },
    { name = "notes", optional = true },
  },
  run = function(a)
    local p = known(a)
    local s, requests = slide(p, a), {}
    if a.new_heading then
      local e = title_of(s) or error("this slide has no place for a title", 0)
      rewrite(requests, e.objectId, heading(s), a.new_heading)
    end
    if a.text then
      local e = holder(s, "BODY", "SUBTITLE") or error("this slide has no place for text of its layout's. replace_text changes words in any shape.", 0)
      rewrite(requests, e.objectId, words(e.shape.text), a.text)
    end
    if a.notes then
      local id, was = notes(s)
      rewrite(requests, id or error("this slide has no notes", 0), was, a.notes)
    end
    if #requests == 0 then
      error("nothing to change was given", 0)
    end
    update(p.presentationId, p.revisionId, requests)
    return { changed = a.slide, url = link(p.presentationId) .. "#slide=id." .. s.objectId }
  end,
}

tool {
  name = "replace_text",
  access = "write",
  about = "Replace words everywhere in a presentation, in any shape. How they look stays.",
  input = {
    presentation, title,
    { name = "find", about = "Exactly as it's there" },
    { name = "with", about = "\"\" takes the words out." },
  },
  run = function(a)
    if a.find == "" then
      error("find is empty", 0)
    end
    local p = known(a)
    local got = update(p.presentationId, p.revisionId, { { replaceAllText = { containsText = { text = a.find, matchCase = true }, replaceText = a.with } } })
    local r = got.replies and got.replies[1] and got.replies[1].replaceAllText
    local n = r and r.occurrencesChanged or 0
    if n == 0 then
      error("it doesn't have " .. json.encode(a.find) .. ": nothing was changed", 0)
    end
    return { replaced = n, url = link(p.presentationId) }
  end,
}

tool {
  name = "move_slide",
  access = "write",
  about = "Move a slide to another place",
  input = { presentation, title, number, head, { name = "to", type = "integer", about = "Its new number" } },
  run = function(a)
    local p = known(a)
    local s = slide(p, a)
    local to = math.min(math.max(a.to, 1), #p.slides)
    if to ~= a.slide then
      -- Google counts as the slides are before the move.
      update(p.presentationId, p.revisionId, { { updateSlidesPosition = { slideObjectIds = { s.objectId }, insertionIndex = to > a.slide and to or to - 1 } } })
    end
    return { slide = to, url = link(p.presentationId) .. "#slide=id." .. s.objectId }
  end,
}

tool {
  name = "delete_slide",
  access = "write",
  about = "Delete a slide. The presentation's history still has it.",
  input = { presentation, title, number, head },
  run = function(a)
    local p = known(a)
    update(p.presentationId, p.revisionId, { { deleteObject = { objectId = slide(p, a).objectId } } })
    return { deleted = a.slide, url = link(p.presentationId) }
  end,
}
