-- OneDrive: find, list, read, create, replace, move, trash and share files.

connector {
  name = "onedrive",
  title = "OneDrive",
  about = "Files in OneDrive: find, list, read, create, replace, move, trash and share them",
  hosts = { "graph.microsoft.com", "*.sharepoint.com", "*.1drv.com" },
  sign_in = oauth {
    authorize = "https://login.microsoftonline.com/common/oauth2/v2.0/authorize",
    token = "https://login.microsoftonline.com/common/oauth2/v2.0/token",
    scopes = {
      "offline_access",
      "https://graph.microsoft.com/Files.ReadWrite",
    },
    params = { prompt = "select_account" },
  },
  setup = [[
Microsoft lets a program use your OneDrive through an app registered in Microsoft Entra. You make one of your own, once.

**You have one already for another Microsoft connector here?** Use it again: add the permissions in step 4 to the same app, and paste the same Client ID below.

1. Open [Microsoft Entra app registrations](https://entra.microsoft.com/#view/Microsoft_AAD_RegisteredApps/ApplicationsListBlade) and choose **New registration**.
2. Name the app, such as `agentyard`. Under **Supported account types**, choose **Accounts in any organizational directory and personal Microsoft accounts**.
3. Under **Redirect URI**, choose **Public client/native (mobile & desktop)** and enter `http://127.0.0.1`, then choose **Register**. If the form won't take `127.0.0.1`, leave Redirect URI empty, register, then open **Manifest**, add `"http://127.0.0.1"` to `publicClient.redirectUris`, and save.
4. Open **API permissions** › **Add a permission** › **Microsoft Graph** › **Delegated permissions**, and add `Files.ReadWrite` and `offline_access`. A work or school account may need an administrator to grant consent.
5. Open **Overview**, copy the **Application (client) ID**, paste it into **Client ID** below, leave **Client secret** empty, and choose **Sign in**.

Nothing here deletes a file for good: `trash` sends it to the OneDrive recycle bin.

You can take the access back in [your Microsoft account](https://account.live.com/consent/Manage) or [My Apps](https://myapps.microsoft.com).
]],
}

local api = "https://graph.microsoft.com/v1.0/me/drive"
local select_fields = "id,name,size,file,folder,lastModifiedDateTime,lastModifiedBy,webUrl,parentReference,eTag"
local piece = 40000
local max_read = 10 * 1024 * 1024
local max_write = 4 * 1024 * 1024

local function escape_path(p)
  local parts = {}
  for seg in p:gmatch("[^/]+") do
    if seg == "." or seg == ".." or seg:find("\\", 1, true) then
      error("invalid path: " .. p, 0)
    end
    parts[#parts + 1] = url.escape(seg)
  end
  return table.concat(parts, "/")
end

-- item_url turns an id, "root", or a /path into its Graph address.
local function item_url(ref)
  if not ref or ref == "" or ref == "root" or ref == "/" then
    return api .. "/root"
  end
  if ref:find("/", 1, true) then
    local escaped = escape_path(ref)
    if escaped == "" then
      return api .. "/root"
    end
    return api .. "/root:/" .. escaped .. ":"
  end
  return api .. "/items/" .. url.escape(ref)
end

local function check_name(n)
  if not n or not n:find("%S") or n == "." or n == ".." or n:find("[/\\:]") then
    error("invalid file or folder name: " .. json.encode(n or ""), 0)
  end
  return n
end

local function meta(ref)
  return http.get(item_url(ref), { query = { ["$select"] = select_fields } })
end

-- known is the file or folder an agent wants to change. The user is asked with
-- its name, so that has to be the item's.
local function known(a)
  local f = meta(a.file)
  if f.name ~= a.name then
    error("the item " .. f.id .. " is named " .. json.encode(f.name) .. ", not " .. json.encode(a.name) .. ": give its name as it is", 0)
  end
  return f
end

local function clean_path(ref)
  if not ref or not ref.path then
    return nil
  end
  local p = ref.path:match("root:(.*)$")
  return p and p ~= "" and p or "/"
end

local function show(f)
  return {
    id = f.id,
    name = f.name,
    folder = f.folder ~= nil or nil,
    type = f.file and f.file.mimeType or nil,
    bytes = f.size,
    path = clean_path(f.parentReference),
    changed = f.lastModifiedDateTime,
    by = f.lastModifiedBy and f.lastModifiedBy.user and f.lastModifiedBy.user.displayName or nil,
    url = f.webUrl,
  }
end

local text_exts = {
  txt = "text/plain", md = "text/markdown", csv = "text/csv", tsv = "text/tab-separated-values",
  html = "text/html", htm = "text/html", css = "text/css", js = "application/javascript",
  ts = "text/plain", json = "application/json", xml = "application/xml", yaml = "application/yaml",
  yml = "application/yaml", toml = "text/plain", ini = "text/plain", cfg = "text/plain",
  log = "text/plain", py = "text/plain", go = "text/plain", rs = "text/plain", lua = "text/plain",
  sh = "application/x-sh", sql = "application/sql",
}

local function ext_of(name)
  return (name and name:match("%.([%w]+)$") or ""):lower()
end

local function is_text(name, mime)
  local m = (mime or ""):lower()
  if m:find("^text/") or m:find("[/+]json$") or m:find("[/+]xml$") or m:find("[/+-]yaml$")
      or m == "application/javascript" or m == "application/x-sh" or m == "application/sql" or m == "application/csv" then
    return true
  end
  return text_exts[ext_of(name)] ~= nil
end

local file = { name = "file", about = "Its id from search or list, or a path starting with / such as /Documents/notes.md" }
local name = { name = "name", about = "Its name now, exactly: the user sees it when they're asked" }

tool {
  name = "search",
  access = "read",
  about = "Find files and folders in OneDrive. Without a query, returns recently used files.",
  input = {
    { name = "query", about = "Words in the name or text. Left out: recent files.", optional = true },
    { name = "limit", type = "integer", about = "How many, up to 100. 20 if left out.", optional = true },
  },
  run = function(a)
    local limit = math.min(math.max(a.limit or 20, 1), 100)
    local found
    if a.query and a.query:find("%S") then
      local q = a.query:gsub("'", "''")
      found = http.get(api .. "/root/search(q='" .. url.escape(q) .. "')", {
        query = { ["$top"] = limit, ["$select"] = select_fields },
      })
    else
      found = http.get(api .. "/recent", {
        query = { ["$top"] = limit, ["$select"] = select_fields },
      })
    end
    local out = {}
    for _, f in ipairs(found.value or {}) do
      out[#out + 1] = show(f)
    end
    return { files = json.list(out), more = found["@odata.nextLink"] ~= nil }
  end,
}

tool {
  name = "list",
  access = "read",
  about = "List what's in a folder. The top of OneDrive if folder is left out.",
  input = {
    { name = "folder", about = "Its id or /path. Top of OneDrive if left out.", optional = true },
    { name = "limit", type = "integer", about = "How many, up to 100. 50 if left out.", optional = true },
  },
  run = function(a)
    local limit = math.min(math.max(a.limit or 50, 1), 100)
    local found = http.get(item_url(a.folder) .. "/children", {
      query = { ["$top"] = limit, ["$select"] = select_fields },
    })
    local out = {}
    for _, f in ipairs(found.value or {}) do
      out[#out + 1] = show(f)
    end
    return { files = json.list(out), more = found["@odata.nextLink"] ~= nil }
  end,
}

tool {
  name = "read",
  access = "read",
  about = "Read a text file in OneDrive (Markdown, plain text, CSV, JSON, code). Not pictures, PDFs or Office files.",
  input = {
    file,
    { name = "from", type = "integer", about = "For a long one: next, from the answer before", optional = true },
  },
  run = function(a)
    local f = meta(a.file)
    if f.folder then
      error("that's a folder: use list to see what's in it", 0)
    end
    local mime = f.file and f.file.mimeType or ""
    if not is_text(f.name, mime) then
      error(f.name .. " is " .. (mime ~= "" and mime or "binary") .. ", which can't be read as text here. The user can open it: " .. (f.webUrl or f.id), 0)
    end
    if f.size and f.size > max_read then
      error(f.name .. " is too large to read here (" .. f.size .. " bytes). The user can open it: " .. (f.webUrl or f.id), 0)
    end
    local text = http.get(api .. "/items/" .. url.escape(f.id) .. "/content", { headers = { Accept = "*/*" } })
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
    return {
      id = f.id, name = f.name, type = mime ~= "" and mime or nil, changed = f.lastModifiedDateTime,
      url = f.webUrl, note = note, text = text:sub(from, to), next = to < #text and to + 1 or nil,
    }
  end,
}

tool {
  name = "create",
  access = "write",
  about = "Create a new text file in OneDrive. Fails if a file of that name is already there.",
  input = {
    { name = "name", about = "File name with its ending, such as notes.md" },
    { name = "text" },
    { name = "folder", about = "The id or /path of a folder. The top of OneDrive if left out.", optional = true },
  },
  run = function(a)
    local fname = check_name(a.name)
    if #a.text > max_write then
      error("text is too large to write here (max 4 MB)", 0)
    end
    local parent = a.folder and a.folder ~= "" and a.folder ~= "root" and a.folder ~= "/" and meta(a.folder) or nil
    if parent and not parent.folder then
      error("folder isn't a folder", 0)
    end
    local base = parent
        and (api .. "/items/" .. url.escape(parent.id) .. ":/" .. url.escape(fname) .. ":")
        or (api .. "/root:/" .. url.escape(fname) .. ":")
    local exists, err = pcall(http.get, base, { query = { ["$select"] = "id" } })
    if exists then
      error(fname .. " already exists: use replace to change it", 0)
    elseif not tostring(err):find("answered 404", 1, true) then
      error(err, 0)
    end
    local mime = text_exts[ext_of(fname)] or "text/plain"
    local created = http.put(base .. "/content", {
      query = { ["@microsoft.graph.conflictBehavior"] = "fail" },
      headers = { ["Content-Type"] = mime .. "; charset=UTF-8" },
      body = a.text,
    })
    return { id = created.id, name = created.name, url = created.webUrl }
  end,
}

tool {
  name = "create_folder",
  access = "write",
  about = "Create a folder in OneDrive",
  input = {
    { name = "name" },
    { name = "folder", about = "The id or /path of the folder it goes in. The top if left out.", optional = true },
  },
  run = function(a)
    local fname = check_name(a.name)
    local target = item_url(a.folder) .. "/children"
    local created = http.post(target, {
      json = { name = fname, folder = {}, ["@microsoft.graph.conflictBehavior"] = "fail" },
    })
    return { id = created.id, name = created.name, url = created.webUrl }
  end,
}

tool {
  name = "replace",
  access = "write",
  about = "Replace all the text of a text file in OneDrive. The version before stays in OneDrive's version history.",
  input = { file, name, { name = "text", about = "All of it, not only what changes" } },
  run = function(a)
    if #a.text > max_write then
      error("text is too large to write here (max 4 MB)", 0)
    end
    local f = known(a)
    if f.folder then
      error("that's a folder, not a file", 0)
    end
    local mime = f.file and f.file.mimeType or ""
    if not is_text(f.name, mime) then
      error("only a text file can be replaced here, and this is " .. (mime ~= "" and mime or "binary"), 0)
    end
    local ct = (mime ~= "" and mime or text_exts[ext_of(f.name)] or "text/plain")
    local headers = { ["Content-Type"] = ct }
    if f.eTag then
      headers["If-Match"] = f.eTag
    end
    local now = http.put(api .. "/items/" .. url.escape(f.id) .. "/content", { headers = headers, body = a.text })
    return { id = now.id, name = now.name, url = now.webUrl }
  end,
}

tool {
  name = "move",
  access = "write",
  about = "Rename a file or folder, move it to another folder, or both",
  input = {
    file, name,
    { name = "new_name", optional = true },
    { name = "folder", about = "The id or /path of the folder it goes to, or root for the top", optional = true },
  },
  run = function(a)
    if not a.new_name and not a.folder then
      error("give new_name, folder, or both", 0)
    end
    local f = known(a)
    local body = {}
    if a.new_name then
      body.name = check_name(a.new_name)
    end
    if a.folder then
      local dest = meta(a.folder)
      if not dest.folder then
        error("folder isn't a folder", 0)
      end
      body.parentReference = { id = dest.id }
    end
    local now = http.patch(api .. "/items/" .. url.escape(f.id), { json = body })
    return { id = now.id, name = now.name, url = now.webUrl }
  end,
}

tool {
  name = "trash",
  access = "write",
  about = "Move a file, or a folder with all that's in it, to the OneDrive recycle bin",
  input = { file, name },
  run = function(a)
    local f = known(a)
    http.delete(api .. "/items/" .. url.escape(f.id))
    return f.name .. " is in the recycle bin"
  end,
}

tool {
  name = "share",
  access = "write",
  about = "Give a person access to a file or folder. OneDrive sends them an email about it.",
  input = {
    file, name,
    { name = "email" },
    { name = "role", about = "read or write" },
    { name = "message", about = "For the email", optional = true },
  },
  run = function(a)
    if a.role ~= "read" and a.role ~= "write" then
      error("role is read or write", 0)
    end
    local f = known(a)
    http.post(api .. "/items/" .. url.escape(f.id) .. "/invite", {
      json = {
        requireSignIn = true,
        sendInvitation = true,
        roles = { a.role },
        recipients = { { email = a.email } },
        message = a.message,
      },
    })
    return { shared = f.name, with = a.email, as = a.role, url = f.webUrl }
  end,
}
