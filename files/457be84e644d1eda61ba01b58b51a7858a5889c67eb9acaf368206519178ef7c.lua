-- Google Sheets: read and write cells.

connector {
  name = "google_sheets",
  title = "Google Sheets",
  about = "Spreadsheets in Google Sheets: read them, write cells, add rows, create new ones",
  hosts = { "sheets.googleapis.com" },
  sign_in = google { "https://www.googleapis.com/auth/spreadsheets" },
  setup = [[
Google lets a program use your spreadsheets only through an app registered with Google. You make one of your own, once. It costs nothing, and only your account can use it, so Google doesn't have to review it.

**You have one already for another Google connector here?** Use it again: do only steps 5 and 6, with the same file.

1. Open [Google's page for a personal app](https://console.cloud.google.com/auth/overview/personal?clientType=desktop&isAgent=true), signed in with the account whose spreadsheets it is.
2. Under **Select Project**, choose **Create a new project**.
3. Name the app, such as `agentyard`. Keep the type **Desktop app** and **Use this client for an AI-powered agent**, and create it.
4. Download the file with the client's secret, and keep it. Google shows the secret only then.
5. Turn on the [Google Sheets API](https://console.cloud.google.com/flows/enableapi?apiid=sheets.googleapis.com) in the same project.
6. Choose **From the file Google gave…** below, then **Sign in**. Your browser opens. Say yes to seeing and changing your spreadsheets there.

It opens a spreadsheet by its link or id. For an agent to find one by its name, give it the Google Drive connector too.

You can take the access back in [your Google account](https://myaccount.google.com/connections). If you change your Google password, sign in again here.
]],
}

local api = "https://sheets.googleapis.com/v4/spreadsheets"

local function ref(text)
  local id = text:match("/d/([%w_-]+)") or text:match("^%s*([%w_-]+)%s*$")
  if not id then
    error("that's no id or link of a spreadsheet: " .. text, 0)
  end
  return id
end

local function open(id)
  return http.get(api .. "/" .. ref(id), { query = { fields = "spreadsheetId,spreadsheetUrl,properties(title,timeZone,locale),sheets.properties(sheetId,title,hidden,gridProperties(rowCount,columnCount))" } })
end

-- known is the spreadsheet an agent wants to change. The user is asked with
-- its title, so that has to be its own.
local function known(a)
  local s = open(a.spreadsheet)
  if s.properties.title ~= a.title then
    error("that spreadsheet's title is " .. json.encode(s.properties.title) .. ", not " .. json.encode(a.title) .. ": give it as it is", 0)
  end
  return s
end

-- place is a tab and the cells in it, as Google names them. Without a tab
-- it's the first.
local function place(s, tab, cells)
  if cells and cells:find("!", 1, true) then
    error("give the tab in tab, and in cells only cells, such as A1:C10", 0)
  end
  local names = {}
  for i, t in ipairs(s.sheets) do
    names[i] = t.properties.title
    if t.properties.title == (tab or t.properties.title) then
      return "'" .. t.properties.title:gsub("'", "''") .. "'" .. (cells and "!" .. cells or "")
    end
  end
  error("it has no tab " .. json.encode(tab) .. ": it has " .. json.encode(names), 0)
end

local function values(s, range, what)
  return api .. "/" .. s.spreadsheetId .. "/values/" .. url.escape(range) .. (what or "")
end

-- rows reads what an agent gave to write. An empty cell can't be null: it
-- would be lost, and those after it move.
local function rows(text)
  local bare = text:gsub("\\.", ""):gsub('"[^"]*"', "")
  if bare:find("null") then
    error('rows has null in it: write "" for an empty cell', 0)
  end
  local ok, list = pcall(json.decode, text)
  local good = ok and type(list) == "table" and bare:find("^%s*%[") and #list > 0
  for _, r in ipairs(good and list or {}) do
    good = good and type(r) == "table" and (#r > 0 or next(r) == nil)
    for _, c in ipairs(type(r) == "table" and r or {}) do
      good = good and type(c) ~= "table"
    end
  end
  if not good then
    error('rows is JSON, a list of rows: [["Ann", 3], ["Bob", "=B1*2"]]', 0)
  end
  return list
end

local spreadsheet = { name = "spreadsheet", about = "Its link, or the id in it" }
local title = { name = "title", about = "The spreadsheet's title, exactly: the user sees it when they're asked" }
local tab = { name = "tab", about = "The tab's name. The first if left out.", optional = true }
local data = { name = "rows", about = 'JSON, a list of rows: [["Ann", 3], ["Bob", "=B1*2"]]. A text is taken as if typed: = begins a formula, and a \' before it keeps it a text. "" empties a cell.' }

tool {
  name = "tabs",
  access = "read",
  about = "A spreadsheet's title, and its tabs with their size",
  input = { spreadsheet },
  run = function(a)
    local s, out = open(a.spreadsheet), {}
    for i, t in ipairs(s.sheets) do
      local p = t.properties
      out[i] = { tab = p.title, hidden = p.hidden, rows = p.gridProperties and p.gridProperties.rowCount, columns = p.gridProperties and p.gridProperties.columnCount }
    end
    return { id = s.spreadsheetId, title = s.properties.title, tabs = json.list(out), url = s.spreadsheetUrl }
  end,
}

tool {
  name = "read",
  access = "read",
  about = "Read cells, row by row. Empty ones at the end of a row, and empty rows at the end, are left out.",
  input = {
    spreadsheet, tab,
    { name = "cells", about = "Such as A1:D50, or A:C. All of the tab if left out: give some if it's large.", optional = true },
    { name = "formulas", type = "boolean", about = "The formulas, not what they come to", optional = true },
  },
  run = function(a)
    local s = open(a.spreadsheet)
    local got = http.get(values(s, place(s, a.tab, a.cells)), { query = { valueRenderOption = a.formulas and "FORMULA" or "FORMATTED_VALUE" } })
    return { title = s.properties.title, range = got.range, rows = json.list(got.values or {}) }
  end,
}

tool {
  name = "write",
  access = "write",
  about = "Write cells, over what's in them",
  input = { spreadsheet, title, tab, { name = "cells", about = "Where the first one goes, such as B2" }, data },
  run = function(a)
    local new = rows(a.rows)
    local s = known(a)
    local got = http.put(values(s, place(s, a.tab, a.cells)), { query = { valueInputOption = "USER_ENTERED" }, json = { values = new } })
    return { wrote = got.updatedRange, cells = got.updatedCells, url = s.spreadsheetUrl }
  end,
}

tool {
  name = "append",
  access = "write",
  about = "Add rows after the last one of a tab's table",
  input = { spreadsheet, title, tab, data },
  run = function(a)
    local new = rows(a.rows)
    local s = known(a)
    local got = http.post(values(s, place(s, a.tab), ":append"), { query = { valueInputOption = "USER_ENTERED", insertDataOption = "INSERT_ROWS" }, json = { values = new } })
    return { wrote = got.updates and got.updates.updatedRange, url = s.spreadsheetUrl }
  end,
}

tool {
  name = "clear",
  access = "write",
  about = "Empty cells. How they look stays.",
  input = { spreadsheet, title, tab, { name = "cells", about = "Such as A2:D50" } },
  run = function(a)
    local s = known(a)
    return { cleared = http.post(values(s, place(s, a.tab, a.cells), ":clear"), { json = {} }).clearedRange, url = s.spreadsheetUrl }
  end,
}

tool {
  name = "add_tab",
  access = "write",
  about = "Add an empty tab to a spreadsheet",
  input = { spreadsheet, title, { name = "tab", about = "Its name" } },
  run = function(a)
    local s = known(a)
    http.post(api .. "/" .. s.spreadsheetId .. ":batchUpdate", { json = { requests = { { addSheet = { properties = { title = a.tab } } } } } })
    return { added = a.tab, url = s.spreadsheetUrl }
  end,
}

tool {
  name = "create",
  access = "write",
  about = "Create a spreadsheet, at the top of the user's Drive",
  input = { { name = "title" }, { name = "tab", about = "Its first tab's name", optional = true }, { name = "rows", about = data.about, optional = true } },
  run = function(a)
    local new = a.rows and rows(a.rows)
    local s = http.post(api, { json = { properties = { title = a.title }, sheets = a.tab and { { properties = { title = a.tab } } } } })
    if new then
      local ok, why = pcall(http.put, values(s, place(s, nil, "A1")), { query = { valueInputOption = "USER_ENTERED" }, json = { values = new } })
      if not ok then
        error("the spreadsheet is there, but its rows weren't written: " .. tostring(why) .. ". Write them to " .. s.spreadsheetId, 0)
      end
    end
    return { id = s.spreadsheetId, title = a.title, url = s.spreadsheetUrl }
  end,
}
