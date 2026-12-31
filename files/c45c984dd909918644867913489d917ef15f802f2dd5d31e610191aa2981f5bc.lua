-- Google Drive: find and read files, make and change them, share them.

connector {
  name = "google_drive",
  title = "Google Drive",
  about = "Files in Google Drive: find, read, create, change and share them",
  hosts = { "www.googleapis.com" },
  sign_in = google { "https://www.googleapis.com/auth/drive" },
  setup = [[
Google lets a program use your files only through an app registered with Google. You make one of your own, once. It costs nothing, and only your account can use it, so Google doesn't have to review it.

**You have one already for another Google connector here?** Use it again: do only steps 5 and 6, with the same file.

1. Open [Google's page for a personal app](https://console.cloud.google.com/auth/overview/personal?clientType=desktop&isAgent=true), signed in with the account whose files it is.
2. Under **Select Project**, choose **Create a new project**.
3. Name the app, such as `agentyard`. Keep the type **Desktop app** and **Use this client for an AI-powered agent**, and create it.
4. Download the file with the client's secret, and keep it. Google shows the secret only then.
5. Turn on the [Google Drive API](https://console.cloud.google.com/flows/enableapi?apiid=drive.googleapis.com) in the same project.
6. Choose **From the file Google gave…** below, then **Sign in**. Your browser opens. Say yes to seeing and managing your files there.

Google's permission covers all your files: the smaller one it has shows only files that this app made. What each agent may do is up to you, below. Nothing here deletes a file for good: it goes to the bin, where Google keeps it for 30 days.

You can take the access back in [your Google account](https://myaccount.google.com/connections). If you change your Google password, sign in again here.
]],
}

local api = "https://www.googleapis.com/drive/v3/files"
local upload = "https://www.googleapis.com/upload/drive/v3/files"

local doc = "application/vnd.google-apps.document"
local sheet = "application/vnd.google-apps.spreadsheet"
local folder = "application/vnd.google-apps.folder"

-- What Google's own kinds are read as.
local exports = {
  [doc] = "text/markdown",
  [sheet] = "text/csv",
  ["application/vnd.google-apps.presentation"] = "text/plain",
}

-- ref is the id in what an agent gave: an id, or a link.
local function ref(text)
  local id = text:match("/d/([%w_-]+)") or text:match("/folders/([%w_-]+)") or text:match("[?&]id=([%w_-]+)") or text:match("^%s*([%w_-]+)%s*$")
  if not id then
    error("that's no id or link of a file in Drive: " .. text, 0)
  end
  return id
end

local function meta(id)
  local f = http.get(api .. "/" .. ref(id), { query = {
    fields = "id,name,mimeType,size,modifiedTime,webViewLink,parents,shortcutDetails", supportsAllDrives = true,
  } })
  if f.shortcutDetails then
    return meta(f.shortcutDetails.targetId)
  end
  return f
end

-- known is the file an agent wants to change. The user is asked with its
-- name, so that has to be the file's.
local function known(a)
  local f = meta(a.file)
  if f.name ~= a.name then
    error("the file " .. f.id .. " is named " .. json.encode(f.name) .. ", not " .. json.encode(a.name) .. ": give its name as it is", 0)
  end
  return f
end

local file = { name = "file", about = "Its id from search, or its link" }
local name = { name = "name", about = "Its name now, exactly: the user sees it when they're asked" }

local function is_text(kind)
  return kind:find("^text/") or kind:find("[/+]json$") or kind:find("[/+]xml$") or kind:find("[/+-]yaml$") or kind == "application/javascript" or kind == "application/x-sh" or kind == "application/sql"
end

tool {
  name = "search",
  access = "read",
  about = "Find files and folders, the last changed first, with Drive's search words, such as: name contains 'budget' · fullText contains 'invoice' · mimeType = 'application/pdf' · 'FOLDER_ID' in parents ('root' for the top) · modifiedTime > '2027-01-01'. Join them with and, or, not. What's in the bin is left out.",
  input = {
    { name = "query", about = "Left out: the last changed files", optional = true },
    { name = "limit", type = "integer", about = "How many, up to 100. 20 if left out.", optional = true },
  },
  run = function(a)
    local q = "trashed = false"
    if a.query and a.query:find("%S") then
      q = "(" .. a.query .. ") and " .. q
    end
    local order = "modifiedTime desc"
    if q:find("fullText") then
      order = nil -- Google sorts these by how well they fit, and refuses another order
    end
    local found = http.get(api, { query = {
      q = q, orderBy = order, pageSize = math.min(math.max(a.limit or 20, 1), 100),
      fields = "nextPageToken,files(id,name,mimeType,size,modifiedTime,webViewLink,owners(displayName))",
      supportsAllDrives = true, includeItemsFromAllDrives = true,
    } })
    local out = {}
    for i, f in ipairs(found.files or {}) do
      out[i] = { id = f.id, name = f.name, type = f.mimeType, bytes = tonumber(f.size), changed = f.modifiedTime, url = f.webViewLink, owner = f.owners and f.owners[1] and f.owners[1].displayName }
    end
    return { files = json.list(out), more = found.nextPageToken ~= nil }
  end,
}

local piece = 40000

tool {
  name = "read",
  access = "read",
  about = "Read a file as text: a Google Doc as Markdown, a Google Sheet's first tab as CSV, the text of Google Slides, and any text file. Not pictures, PDFs or Office files.",
  input = {
    file,
    { name = "from", type = "integer", about = "For a long one: next, from the answer before", optional = true },
  },
  run = function(a)
    local f = meta(a.file)
    local as, text = exports[f.mimeType], nil
    if as then
      text = http.get(api .. "/" .. f.id .. "/export", { query = { mimeType = as } })
    elseif f.mimeType == folder then
      error("that's a folder: search for '" .. f.id .. "' in parents shows what's in it", 0)
    elseif is_text(f.mimeType) then
      text = http.get(api .. "/" .. f.id, { query = { alt = "media", supportsAllDrives = true } })
    else
      error(f.name .. " is " .. f.mimeType .. ", which can't be read as text here. The user can open it: " .. (f.webViewLink or f.id), 0)
    end
    local note
    if type(text) ~= "string" then
      text, note = json.encode(text), "The same JSON, written anew: its keys are sorted, and those that are null are left out."
    end
    text = text:gsub("^\239\187\191", "")
    local from = math.max(a.from or 1, 1)
    local to = math.min(from + piece - 1, #text)
    while to < #text and to > from and text:byte(to + 1) >= 128 and text:byte(to + 1) < 192 do
      to = to - 1 -- not inside a character
    end
    return { id = f.id, name = f.name, type = f.mimeType, changed = f.modifiedTime, url = f.webViewLink, note = note, text = text:sub(from, to), next = to < #text and to + 1 or nil }
  end,
}

local types = { md = "text/markdown", csv = "text/csv", html = "text/html", json = "application/json", xml = "text/xml" }

tool {
  name = "create",
  access = "write",
  about = "Create a file in the user's Drive",
  input = {
    { name = "name" },
    { name = "kind", about = "doc: a Google Doc, from Markdown (if left out). sheet: a Google Sheet, from CSV. file: a text file as it is, with the ending in its name.", optional = true },
    { name = "text" },
    { name = "folder", about = "The id or link of a folder. The top of the user's Drive if left out.", optional = true },
  },
  run = function(a)
    local kind = a.kind or "doc"
    local info, from = { name = a.name, parents = a.folder and { ref(a.folder) } }, nil
    if kind == "doc" then
      info.mimeType, from = doc, "text/markdown"
    elseif kind == "sheet" then
      info.mimeType, from = sheet, "text/csv"
    elseif kind == "file" then
      from = types[(a.name:match("%.(%w+)$") or ""):lower()] or "text/plain"
    else
      error("kind is doc, sheet or file", 0)
    end
    local edge = "agentyard"
    while a.text:find(edge, 1, true) or a.name:find(edge, 1, true) do
      edge = edge .. math.random(100000, 999999)
    end
    local body = table.concat({
      "--" .. edge, "Content-Type: application/json; charset=UTF-8", "", json.encode(info),
      "--" .. edge, "Content-Type: " .. from .. "; charset=UTF-8", "", a.text,
      "--" .. edge .. "--", "",
    }, "\r\n")
    local f = http.post(upload, {
      query = { uploadType = "multipart", supportsAllDrives = true, fields = "id,name,webViewLink" },
      headers = { ["Content-Type"] = "multipart/related; boundary=" .. edge }, body = body,
    })
    return { id = f.id, name = f.name, url = f.webViewLink }
  end,
}

tool {
  name = "create_folder",
  access = "write",
  about = "Create a folder in the user's Drive",
  input = {
    { name = "name" },
    { name = "folder", about = "The id or link of the folder it goes in. The top if left out.", optional = true },
  },
  run = function(a)
    local f = http.post(api, { query = { supportsAllDrives = true, fields = "id,name,webViewLink" }, json = { name = a.name, mimeType = folder, parents = a.folder and { ref(a.folder) } } })
    return { id = f.id, name = f.name, url = f.webViewLink }
  end,
}

tool {
  name = "replace",
  access = "write",
  about = "Replace all the text of a Google Doc (with Markdown) or a text file. A Doc's comments and what Markdown can't say are lost; the version before stays in the file's history. To change a part of a Doc, use the Google Docs connector.",
  input = { file, name, { name = "text", about = "All of it, not only what changes" } },
  run = function(a)
    local f = known(a)
    local as = f.mimeType == doc and "text/markdown" or f.mimeType
    if f.mimeType == sheet then
      error("a Google Sheet is changed with the Google Sheets connector", 0)
    elseif not is_text(as) then
      error("only a Google Doc or a text file can be replaced, and this is " .. f.mimeType, 0)
    end
    local now = http.patch(upload .. "/" .. f.id, { query = { uploadType = "media", supportsAllDrives = true, fields = "id,name,webViewLink" }, headers = { ["Content-Type"] = as }, body = a.text })
    return { id = now.id, name = now.name, url = now.webViewLink }
  end,
}

tool {
  name = "move",
  access = "write",
  about = "Rename a file or folder, move it to another folder, or both",
  input = {
    file, name,
    { name = "new_name", optional = true },
    { name = "folder", about = "The id or link of the folder it goes to, or root for the top", optional = true },
  },
  run = function(a)
    if not a.new_name and not a.folder then
      error("give new_name, folder, or both", 0)
    end
    local f = known(a)
    local q = { supportsAllDrives = true, fields = "id,name,webViewLink" }
    if a.folder then
      q.addParents = ref(a.folder)
      q.removeParents = f.parents and #f.parents > 0 and table.concat(f.parents, ",") or nil
    end
    local now = http.patch(api .. "/" .. f.id, { query = q, json = { name = a.new_name or f.name } })
    return { id = now.id, name = now.name, url = now.webViewLink }
  end,
}

tool {
  name = "trash",
  access = "write",
  about = "Move a file, or a folder with all that's in it, to the bin. The user can take it back for 30 days.",
  input = { file, name },
  run = function(a)
    local f = known(a)
    http.patch(api .. "/" .. f.id, { query = { supportsAllDrives = true }, json = { trashed = true } })
    return f.name .. " is in the bin"
  end,
}

tool {
  name = "share",
  access = "write",
  about = "Give a person access to a file or folder. Google sends them an email about it.",
  input = {
    file, name,
    { name = "email" },
    { name = "role", about = "reader, commenter or writer" },
    { name = "message", about = "For the email", optional = true },
  },
  run = function(a)
    if a.role ~= "reader" and a.role ~= "commenter" and a.role ~= "writer" then
      error("role is reader, commenter or writer", 0)
    end
    local f = known(a)
    http.post(api .. "/" .. f.id .. "/permissions", {
      query = { supportsAllDrives = true, sendNotificationEmail = true, emailMessage = a.message },
      json = { type = "user", role = a.role, emailAddress = a.email },
    })
    return { shared = f.name, with = a.email, as = a.role, url = f.webViewLink }
  end,
}
