-- Google Docs: read a document, and change parts of it in place.

connector {
  name = "google_docs",
  title = "Google Docs",
  about = "Documents in Google Docs: read them, add to them, change words in place, create new ones",
  hosts = { "docs.googleapis.com" },
  sign_in = google { "https://www.googleapis.com/auth/documents" },
  setup = [[
Google lets a program use your documents only through an app registered with Google. You make one of your own, once. It costs nothing, and only your account can use it, so Google doesn't have to review it.

**You have one already for another Google connector here?** Use it again: do only steps 5 and 6, with the same file.

1. Open [Google's page for a personal app](https://console.cloud.google.com/auth/overview/personal?clientType=desktop&isAgent=true), signed in with the account whose documents it is.
2. Under **Select Project**, choose **Create a new project**.
3. Name the app, such as `agentyard`. Keep the type **Desktop app** and **Use this client for an AI-powered agent**, and create it.
4. Download the file with the client's secret, and keep it. Google shows the secret only then.
5. Turn on the [Google Docs API](https://console.cloud.google.com/flows/enableapi?apiid=docs.googleapis.com) in the same project.
6. Choose **From the file Google gave…** below, then **Sign in**. Your browser opens. Say yes to seeing and changing your documents there.

It opens a document by its link or id. For an agent to find one by its name, give it the Google Drive connector too.

You can take the access back in [your Google account](https://myaccount.google.com/connections). If you change your Google password, sign in again here.
]],
}

local api = "https://docs.googleapis.com/v1/documents"

local function ref(text)
  local id = text:match("/d/([%w_-]+)") or text:match("^%s*([%w_-]+)%s*$")
  if not id then
    error("that's no id or link of a document: " .. text, 0)
  end
  return id
end

local function link(id)
  return "https://docs.google.com/document/d/" .. id .. "/edit"
end

local function open(id)
  local d = http.get(api .. "/" .. ref(id), { query = { includeTabsContent = true } })
  local tabs = {}
  local function add(list)
    for _, t in ipairs(list or {}) do
      if t.documentTab then
        tabs[#tabs + 1] = { id = t.tabProperties.tabId, title = t.tabProperties.title or "", content = t.documentTab.body and t.documentTab.body.content or {}, lists = t.documentTab.lists or {} }
      end
      add(t.childTabs)
    end
  end
  add(d.tabs)
  return d, tabs
end

-- known is the document an agent wants to change. The user is asked with its
-- title, so that has to be its own.
local function known(a)
  local d, tabs = open(a.document)
  if d.title ~= a.title then
    error("that document's title is " .. json.encode(d.title) .. ", not " .. json.encode(a.title) .. ": give it as it is", 0)
  end
  if not a.tab then
    return d, tabs[1]
  end
  local names = {}
  for i, t in ipairs(tabs) do
    names[i] = t.title
    if t.title == a.tab then
      return d, t
    end
  end
  error("it has no tab " .. json.encode(a.tab) .. ": it has " .. json.encode(names), 0)
end

-- ---- reading: what's there, as Markdown

local function inline(e)
  if e.textRun then
    local s = (e.textRun.content or ""):gsub("[\n\11]", " "):gsub("\238\164\135", "")
    local style = e.textRun.textStyle or {}
    local before, text, after = s:match("^(%s*)(.-)(%s*)$")
    if text == "" then
      return s
    end
    if style.bold then
      text = "**" .. text .. "**"
    end
    if style.link and style.link.url then
      text = "[" .. text .. "](" .. style.link.url .. ")"
    end
    return before .. text .. after
  elseif e.person then
    local p = e.person.personProperties or {}
    return p.name or p.email or ""
  elseif e.richLink then
    local p = e.richLink.richLinkProperties or {}
    return "[" .. (p.title or p.uri or "") .. "](" .. (p.uri or "") .. ")"
  elseif e.dateElement then
    return (e.dateElement.dateElementProperties or {}).displayText or ""
  elseif e.dropdown then
    return (e.dropdown.dropdownProperties or {}).displayValue or ""
  elseif e.footnoteReference then
    return "[^" .. (e.footnoteReference.footnoteNumber or "") .. "]"
  elseif e.inlineObjectElement then
    return "[picture]"
  elseif e.horizontalRule then
    return "---"
  end
  return ""
end

local function paragraph(p, lists)
  local out = {}
  for i, e in ipairs(p.elements or {}) do
    out[i] = inline(e)
  end
  local text = table.concat(out):gsub("%s+$", "")
  local style = p.paragraphStyle and p.paragraphStyle.namedStyleType or ""
  if text == "" then
    return ""
  elseif style == "TITLE" then
    return "# " .. text
  elseif style:find("^HEADING_%d$") then
    return ("#"):rep(tonumber(style:sub(-1))) .. " " .. text
  elseif p.bullet then
    local level = p.bullet.nestingLevel or 0
    local l = lists[p.bullet.listId]
    local levels = l and l.listProperties and l.listProperties.nestingLevels or {}
    local kind = levels[level + 1] and levels[level + 1].glyphType
    local numbered = kind and kind ~= "NONE" and kind ~= "GLYPH_TYPE_UNSPECIFIED"
    return ("  "):rep(level) .. (numbered and "1. " or "- ") .. text
  end
  return text
end

local function markdown(content, lists)
  local out = {}
  for _, c in ipairs(content) do
    if c.paragraph then
      out[#out + 1] = paragraph(c.paragraph, lists)
    elseif c.table then
      for i, r in ipairs(c.table.tableRows or {}) do
        local cells = {}
        for j, cell in ipairs(r.tableCells or {}) do
          cells[j] = markdown(cell.content or {}, lists):gsub("%s*\n%s*", " "):gsub("|", "\\|")
        end
        out[#out + 1] = "| " .. table.concat(cells, " | ") .. " |"
        if i == 1 then
          out[#out + 1] = ("|---"):rep(#cells) .. "|"
        end
      end
    end
  end
  return table.concat(out, "\n")
end

-- ---- writing: Markdown, as Google's requests

-- units is how long a text is for Google, which counts in UTF-16.
local function units(s)
  local _, wide = s:gsub("[\240-\247]", "")
  return utf8.len(s) + wide
end

-- spans takes **bold** and [links](https://…) out of a line, and says where
-- they were.
local function spans(line)
  local out, found, at = {}, {}, 0
  local function plain(s)
    out[#out + 1] = s
    at = at + units(s)
  end
  while line ~= "" do
    local b, be, bold = line:find("%*%*(%S.-)%*%*")
    local l, le, text, to = line:find("%[([^%]]+)%]%((https?://[^%s%)]+)%)")
    if b and (not l or b < l) then
      plain(line:sub(1, b - 1))
      local inner, links = spans(bold)
      for _, x in ipairs(links) do
        found[#found + 1] = { from = at + x.from, to = at + x.to, style = x.style, fields = x.fields }
      end
      found[#found + 1] = { from = at, to = at + units(inner), style = { bold = true }, fields = "bold" }
      plain(inner)
      line = line:sub(be + 1)
    elseif l then
      plain(line:sub(1, l - 1))
      found[#found + 1] = { from = at, to = at + units(text), style = { link = { url = to } }, fields = "link" }
      plain(text)
      line = line:sub(le + 1)
    else
      plain(line)
      line = ""
    end
  end
  return table.concat(out), found
end

-- insertion is the requests that put Markdown after a paragraph that ends at
-- stop, or in place of one that's empty.
local function insertion(text, start, stop, tab)
  local lines = {}
  for given in (text:gsub("\r\n?", "\n") .. "\n"):gmatch("(.-)\n") do
    local line = given
    if line:find("%S") then
      local style, list, level = "NORMAL_TEXT", nil, 0
      local hashes, title = line:match("^(#+)%s+(.*)$")
      local indent, item = line:match("^(%s*)[-*+]%s+(.*)$")
      if hashes and #hashes <= 6 then
        style, line = "HEADING_" .. #hashes, title
      elseif item then
        list = "BULLET_DISC_CIRCLE_SQUARE"
      else
        indent, item = line:match("^(%s*)%d+[.)]%s+(.*)$")
        list = item and "NUMBERED_DECIMAL_ALPHA_ROMAN"
      end
      if item then
        line, level = item, math.min(#indent:gsub("\t", "  ") // 2, 8)
      end
      local plain, found = spans(line)
      if plain:find("%S") then
        lines[#lines + 1] = { text = ("\t"):rep(level) .. plain, level = level, style = style, list = list, found = found }
      end
    end
  end
  if #lines == 0 then
    error("text is empty", 0)
  end
  local empty = stop - start == 1
  local at = empty and start or stop -- where the new text begins
  local whole = {}
  for i, l in ipairs(lines) do
    whole[i] = l.text
  end
  local function range(from, to)
    return { startIndex = from, endIndex = to, tabId = tab }
  end
  local all = table.concat(whole, "\n")
  local last = at + units(all)
  local requests = {
    { insertText = { location = { index = empty and start or stop - 1, tabId = tab }, text = (empty and "" or "\n") .. all } },
    -- It took the looks of what it's beside.
    { deleteParagraphBullets = { range = range(at, last) } },
    { updateTextStyle = { range = range(at, last), textStyle = {}, fields = "*" } },
  }
  local lists = {}
  for _, l in ipairs(lines) do
    local to = at + units(l.text)
    requests[#requests + 1] = { updateParagraphStyle = { range = range(at, math.max(to, at + 1)), paragraphStyle = { namedStyleType = l.style }, fields = "namedStyleType,indentStart,indentFirstLine" } }
    for _, x in ipairs(l.found) do
      if x.to > x.from then
        requests[#requests + 1] = { updateTextStyle = { range = range(at + l.level + x.from, at + l.level + x.to), textStyle = x.style, fields = x.fields } }
      end
    end
    local before = lists[#lists]
    if l.list and before and before.kind == l.list and before.to + 1 == at then
      before.to = to
    elseif l.list then
      lists[#lists + 1] = { kind = l.list, from = at, to = to }
    end
    at = to + 1
  end
  -- From the last: each takes the tabs that say how deep an item is, and so
  -- moves what's after it.
  for i = #lists, 1, -1 do
    requests[#requests + 1] = { createParagraphBullets = { range = range(lists[i].from, lists[i].to), bulletPreset = lists[i].kind } }
  end
  return requests
end

-- update makes requests of a document as it was read: if somebody changed it
-- since, Google refuses.
local function update(id, revision, requests)
  return http.post(api .. "/" .. id .. ":batchUpdate", { json = { requests = requests, writeControl = revision and { requiredRevisionId = revision } } })
end

local document = { name = "document", about = "Its link, or the id in it" }
local title = { name = "title", about = "The document's title, exactly: the user sees it when they're asked" }
local tab = { name = "tab", about = "The tab's title. The first if left out.", optional = true }
local text = { name = "text", about = "Markdown: headings (#), lists (- and 1.), **bold** and [links](https://…). Each line is a paragraph." }

local piece = 40000

tool {
  name = "read",
  access = "read",
  about = "Read a document as Markdown, all its tabs. Comments aren't in it, and pictures only show as [picture].",
  input = { document, { name = "from", type = "integer", about = "For a long one: next, from the answer before", optional = true } },
  run = function(a)
    local d, tabs = open(a.document)
    local out = {}
    for i, t in ipairs(tabs) do
      out[i] = (#tabs > 1 and "[tab: " .. t.title .. "]\n" or "") .. markdown(t.content, t.lists)
    end
    local all = table.concat(out, "\n\n")
    local from = math.max(a.from or 1, 1)
    local to = math.min(from + piece - 1, #all)
    while to < #all and to > from and all:byte(to + 1) >= 128 and all:byte(to + 1) < 192 do
      to = to - 1 -- not inside a character
    end
    return { id = d.documentId, title = d.title, url = link(d.documentId), text = all:sub(from, to), next = to < #all and to + 1 or nil }
  end,
}

tool {
  name = "create",
  access = "write",
  about = "Create a document, at the top of the user's Drive",
  input = { { name = "title" }, text },
  run = function(a)
    local requests = insertion(a.text, 1, 2)
    local d = http.post(api, { json = { title = a.title } })
    local ok, why = pcall(update, d.documentId, nil, requests)
    if not ok then
      error("the document is there, but its text wasn't written: " .. tostring(why) .. ". Append it to " .. d.documentId, 0)
    end
    return { id = d.documentId, title = a.title, url = link(d.documentId) }
  end,
}

tool {
  name = "append",
  access = "write",
  about = "Add text at the end of a document",
  input = { document, title, text, tab },
  run = function(a)
    local d, t = known(a)
    local last = t.content[#t.content]
    update(d.documentId, d.revisionId, insertion(a.text, last.startIndex or 1, last.endIndex, t.id))
    return { added = true, url = link(d.documentId) }
  end,
}

tool {
  name = "insert",
  access = "write",
  about = "Add text after a paragraph or heading of a document",
  input = { document, title, { name = "after", about = "Words in that paragraph, and in no other, without Markdown" }, text, tab },
  run = function(a)
    local d, t = known(a)
    local found
    for _, c in ipairs(t.content) do
      local words = {}
      for _, e in ipairs(c.paragraph and c.paragraph.elements or {}) do
        words[#words + 1] = e.textRun and e.textRun.content or ""
      end
      if a.after:find("%S") and table.concat(words):find(a.after, 1, true) then
        if found then
          error("more than one paragraph has " .. json.encode(a.after) .. ": give more of it", 0)
        end
        found = c
      end
    end
    if not found then
      error("no paragraph has " .. json.encode(a.after) .. " (those in tables aren't looked at)", 0)
    end
    update(d.documentId, d.revisionId, insertion(a.text, found.startIndex or 1, found.endIndex, t.id))
    return { added = true, url = link(d.documentId) }
  end,
}

tool {
  name = "replace_text",
  access = "write",
  about = "Replace words everywhere in a document. How they look stays.",
  input = {
    document, title,
    { name = "find", about = "Exactly as it's there, in one paragraph, without Markdown" },
    { name = "with", about = "Plain text. \"\" takes the words out." },
    { name = "tab", about = "Only in the tab of this title. All if left out.", optional = true },
  },
  run = function(a)
    if a.find == "" then
      error("find is empty", 0)
    end
    local d, t = known(a)
    local got = update(d.documentId, d.revisionId, { { replaceAllText = {
      containsText = { text = a.find, matchCase = true }, replaceText = a.with, tabsCriteria = a.tab and { tabIds = { t.id } },
    } } })
    local r = got.replies and got.replies[1] and got.replies[1].replaceAllText
    local n = r and r.occurrencesChanged or 0
    if n == 0 then
      error("it doesn't have " .. json.encode(a.find) .. ": nothing was changed", 0)
    end
    return { replaced = n, url = link(d.documentId) }
  end,
}
