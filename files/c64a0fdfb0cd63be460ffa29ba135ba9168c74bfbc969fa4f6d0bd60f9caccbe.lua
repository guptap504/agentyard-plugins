-- SharePoint: find sites, read and write files in document libraries, and manage lists.

connector {
  name = "sharepoint",
  title = "SharePoint",
  about = "Sites, document libraries and lists in SharePoint: find and read files and list items, create and update them",
  hosts = { "graph.microsoft.com", "*.sharepoint.com" },
  sign_in = oauth {
    authorize = "https://login.microsoftonline.com/common/oauth2/v2.0/authorize",
    token = "https://login.microsoftonline.com/common/oauth2/v2.0/token",
    scopes = {
      "offline_access",
      "https://graph.microsoft.com/Sites.ReadWrite.All",
    },
    params = { prompt = "select_account" },
  },
  setup = [[
Microsoft lets a program use SharePoint through an app registered in Microsoft Entra. You make one of your own, once. SharePoint connectors work with a work or school Microsoft 365 account.

**You have one already for another Microsoft connector here?** Use it again: add the permissions in step 4 to the same app, and paste the same Client ID below.

1. Open [Microsoft Entra app registrations](https://entra.microsoft.com/#view/Microsoft_AAD_RegisteredApps/ApplicationsListBlade) and choose **New registration**.
2. Name the app, such as `agentyard`. Under **Supported account types**, choose **Accounts in any organizational directory and personal Microsoft accounts** (or **Accounts in any organizational directory**).
3. Under **Redirect URI**, choose **Public client/native (mobile & desktop)** and enter `http://127.0.0.1`, then choose **Register**. If the form won't take `127.0.0.1`, leave Redirect URI empty, register, then open **Manifest**, add `"http://127.0.0.1"` to `publicClient.redirectUris`, and save.
4. Open **API permissions** › **Add a permission** › **Microsoft Graph** › **Delegated permissions**, and add `Sites.ReadWrite.All` and `offline_access`. Your organization may require an administrator to grant consent.
5. Open **Overview**, copy the **Application (client) ID**, paste it into **Client ID** below, leave **Client secret** empty, and choose **Sign in**.

You can take the access back in [My Apps](https://myapps.microsoft.com).
]],
}

local api = "https://graph.microsoft.com/v1.0"
local file_select = "id,name,size,file,folder,lastModifiedDateTime,lastModifiedBy,webUrl,parentReference,eTag"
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

-- open_site accepts a site id (from sites) or a SharePoint URL.
local function open_site(ref)
  local host, rest = ref:match("^https?://([^/%s]+)(/?[^?#%s]*)")
  if host then
    local escaped = escape_path(rest)
    if escaped == "" then
      return http.get(api .. "/sites/" .. url.escape(host))
    end
    return http.get(api .. "/sites/" .. url.escape(host) .. ":/" .. escaped)
  end
  local id = ref:match("^%s*(%S+)%s*$")
  if not id then
    error("that's no id or link of a SharePoint site: " .. ref, 0)
  end
  return http.get(api .. "/sites/" .. url.escape(id))
end

local function site_title(s)
  return s.displayName or s.name or ""
end

local function known_site(a)
  local s = open_site(a.site)
  local name = site_title(s)
  if name ~= a.site_name then
    error("that site is named " .. json.encode(name) .. ", not " .. json.encode(a.site_name) .. ": give it as it is", 0)
  end
  return s
end

-- ---- files in document libraries

local function drive_item_url(drive, ref)
  local base = api .. "/drives/" .. url.escape(drive)
  if not ref or ref == "" or ref == "root" or ref == "/" then
    return base .. "/root"
  end
  if ref:find("/", 1, true) then
    local escaped = escape_path(ref)
    if escaped == "" then
      return base .. "/root"
    end
    return base .. "/root:/" .. escaped .. ":"
  end
  return base .. "/items/" .. url.escape(ref)
end

local function check_name(n)
  if not n or not n:find("%S") or n == "." or n == ".." or n:find("[/\\:]") then
    error("invalid file name: " .. json.encode(n or ""), 0)
  end
  return n
end

local function clean_path(ref)
  if not ref or not ref.path then
    return nil
  end
  local p = ref.path:match("root:(.*)$")
  return p and p ~= "" and p or "/"
end

local function show_file(f)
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

local function known_library(a)
  local d = http.get(api .. "/drives/" .. url.escape(a.library), { query = { ["$select"] = "id,name,webUrl" } })
  if (d.name or "") ~= a.library_name then
    error("that library is named " .. json.encode(d.name or "") .. ", not " .. json.encode(a.library_name) .. ": give it as it is", 0)
  end
  return d
end

local function known_file(a)
  local f = http.get(drive_item_url(a.library, a.file), { query = { ["$select"] = file_select } })
  if f.name ~= a.name then
    error("the file " .. f.id .. " is named " .. json.encode(f.name) .. ", not " .. json.encode(a.name) .. ": give its name as it is", 0)
  end
  return f
end

-- ---- lists and list items

local hidden_fields = {
  id = true, ContentType = true, Attachments = true, Edit = true,
  LinkTitle = true, LinkTitleNoMenu = true, LinkTitle2 = true,
  _UIVersionString = true, ItemChildCount = true, FolderChildCount = true,
  AppAuthorLookupId = true, AppEditorLookupId = true, ComplianceAssetId = true,
  AuthorLookupId = true, EditorLookupId = true, Created = true, Modified = true,
}

local function clean_fields(fields)
  local out = {}
  for k, v in pairs(fields or {}) do
    if not k:find("^@odata%.") and not hidden_fields[k] then
      out[k] = v
    end
  end
  return out
end

local function decode_fields(text)
  local bare = text:gsub("\\.", ""):gsub('"[^"]*"', "")
  local ok, obj = pcall(json.decode, text)
  if not ok or type(obj) ~= "table" or not bare:find("^%s*{") or next(obj) == nil then
    error('fields is a JSON object of column names to values: {"Title": "Q1 review", "Status": "Open"}', 0)
  end
  return obj
end

local function known_list(s, a)
  local l = http.get(api .. "/sites/" .. url.escape(s.id) .. "/lists/" .. url.escape(a.list), {
    query = { ["$select"] = "id,displayName,name,webUrl" },
  })
  local name = l.displayName or l.name or ""
  if name ~= a.list_name then
    error("that list is named " .. json.encode(name) .. ", not " .. json.encode(a.list_name) .. ": give it as it is", 0)
  end
  return l
end

local function known_item(s, l, a)
  local item = http.get(api .. "/sites/" .. url.escape(s.id) .. "/lists/" .. url.escape(l.id) .. "/items/" .. url.escape(a.item), {
    query = { ["$expand"] = "fields" },
  })
  local title = item.fields and item.fields.Title or ""
  if title ~= a.title then
    error("that item's Title is " .. json.encode(title) .. ", not " .. json.encode(a.title) .. ": give it as it is", 0)
  end
  return item
end

local site_input = { name = "site", about = "Its id from sites, or its site URL (such as https://contoso.sharepoint.com/sites/Engineering)" }
local site_name = { name = "site_name", about = "The site's name, exactly: the user sees it when they're asked" }
local library_input = { name = "library", about = "The document library's id, from libraries" }
local list_input = { name = "list", about = "The list's id or name, from lists" }
local list_name = { name = "list_name", about = "The list's name, exactly: the user sees it when they're asked" }

-- ---- tools

tool {
  name = "sites",
  access = "read",
  about = "Find SharePoint sites the user can open",
  input = {
    { name = "query", about = "Words in the site's name. All accessible sites if left out.", optional = true },
    { name = "limit", type = "integer", about = "How many, up to 50. 20 if left out.", optional = true },
  },
  run = function(a)
    local limit = math.min(math.max(a.limit or 20, 1), 50)
    local q = a.query and a.query:find("%S") and a.query or "*"
    local found = http.get(api .. "/sites", {
      query = { search = q, ["$top"] = limit, ["$select"] = "id,displayName,name,description,webUrl" },
    })
    local out = {}
    for _, s in ipairs(found.value or {}) do
      out[#out + 1] = {
        id = s.id, name = site_title(s),
        about = s.description and s.description ~= "" and s.description or nil,
        url = s.webUrl,
      }
    end
    return { sites = json.list(out), more = found["@odata.nextLink"] ~= nil }
  end,
}

tool {
  name = "search",
  access = "read",
  posts = true,
  about = "Search across SharePoint sites, files and list items",
  input = {
    { name = "query", about = "Search words (KQL works too)" },
    { name = "kind", about = "file, item, or site. All three if left out.", optional = true },
    { name = "limit", type = "integer", about = "How many, up to 50. 20 if left out.", optional = true },
  },
  run = function(a)
    local kinds = {
      file = { "driveItem" },
      item = { "listItem" },
      site = { "site" },
    }
    local types = { "driveItem", "listItem", "site" }
    if a.kind then
      types = kinds[a.kind] or error("kind is file, item or site", 0)
    end
    local limit = math.min(math.max(a.limit or 20, 1), 50)
    local got = http.post(api .. "/search/query", {
      json = {
        requests = {
          {
            entityTypes = types,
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
      out[#out + 1] = {
        id = r.id or h.hitId,
        name = r.name or r.displayName or (r.fields and r.fields.Title),
        summary = h.summary and html.text(h.summary) or nil,
        changed = r.lastModifiedDateTime,
        library = r.parentReference and r.parentReference.driveId or nil,
        site = r.parentReference and r.parentReference.siteId or nil,
        url = r.webUrl,
      }
    end
    return { total = container.total or #out, hits = json.list(out), more = container.moreResultsAvailable == true }
  end,
}

tool {
  name = "libraries",
  access = "read",
  about = "The document libraries of a SharePoint site, with their ids",
  input = { site_input },
  run = function(a)
    local s = open_site(a.site)
    local found = http.get(api .. "/sites/" .. url.escape(s.id) .. "/drives", {
      query = { ["$select"] = "id,name,description,webUrl" },
    })
    local out = {}
    for _, d in ipairs(found.value or {}) do
      out[#out + 1] = {
        id = d.id, name = d.name,
        about = d.description and d.description ~= "" and d.description or nil,
        url = d.webUrl,
      }
    end
    return { site = s.id, site_name = site_title(s), libraries = json.list(out) }
  end,
}

tool {
  name = "files",
  access = "read",
  about = "List files in a document library folder, or search within that library",
  input = {
    library_input,
    { name = "folder", about = "Folder id or /path. Top of the library if left out.", optional = true },
    { name = "query", about = "Words to search for across the whole library", optional = true },
    { name = "limit", type = "integer", about = "How many, up to 100. 50 if left out.", optional = true },
  },
  run = function(a)
    local limit = math.min(math.max(a.limit or 50, 1), 100)
    local found
    if a.query and a.query:find("%S") then
      local q = a.query:gsub("'", "''")
      found = http.get(api .. "/drives/" .. url.escape(a.library) .. "/root/search(q='" .. url.escape(q) .. "')", {
        query = { ["$top"] = limit, ["$select"] = file_select },
      })
    else
      found = http.get(drive_item_url(a.library, a.folder) .. "/children", {
        query = { ["$top"] = limit, ["$select"] = file_select },
      })
    end
    local out = {}
    for _, f in ipairs(found.value or {}) do
      out[#out + 1] = show_file(f)
    end
    return { files = json.list(out), more = found["@odata.nextLink"] ~= nil }
  end,
}

tool {
  name = "read_file",
  access = "read",
  about = "Read a text file in a SharePoint document library (Markdown, plain text, CSV, JSON, code). Not pictures, PDFs or Office files.",
  input = {
    library_input,
    { name = "file", about = "Its id from files, or a /path such as /Specs/plan.md" },
    { name = "from", type = "integer", about = "For a long one: next, from the answer before", optional = true },
  },
  run = function(a)
    local f = http.get(drive_item_url(a.library, a.file), { query = { ["$select"] = file_select } })
    if f.folder then
      error("that's a folder: use files to see what's in it", 0)
    end
    local mime = f.file and f.file.mimeType or ""
    if not is_text(f.name, mime) then
      error(f.name .. " is " .. (mime ~= "" and mime or "binary") .. ", which can't be read as text here. The user can open it: " .. (f.webUrl or f.id), 0)
    end
    if f.size and f.size > max_read then
      error(f.name .. " is too large to read here (" .. f.size .. " bytes). The user can open it: " .. (f.webUrl or f.id), 0)
    end
    local text = http.get(api .. "/drives/" .. url.escape(a.library) .. "/items/" .. url.escape(f.id) .. "/content", {
      headers = { Accept = "*/*" },
    })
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
  name = "upload_file",
  access = "write",
  about = "Create a new text file in a SharePoint document library. Fails if a file of that name is already there.",
  input = {
    library_input,
    { name = "library_name", about = "The library's name, exactly: the user sees it when they're asked" },
    { name = "name", about = "File name with its ending, such as notes.md" },
    { name = "text" },
    { name = "folder", about = "Folder id or /path. Top of the library if left out.", optional = true },
  },
  run = function(a)
    local fname = check_name(a.name)
    if #a.text > max_write then
      error("text is too large to write here (max 4 MB)", 0)
    end
    known_library(a)
    local base = api .. "/drives/" .. url.escape(a.library)
    local item_base
    if a.folder and a.folder ~= "" and a.folder ~= "root" and a.folder ~= "/" then
      local parent = http.get(drive_item_url(a.library, a.folder), { query = { ["$select"] = "id,folder" } })
      if not parent.folder then
        error("folder isn't a folder", 0)
      end
      item_base = base .. "/items/" .. url.escape(parent.id) .. ":/" .. url.escape(fname) .. ":"
    else
      item_base = base .. "/root:/" .. url.escape(fname) .. ":"
    end
    local exists, err = pcall(http.get, item_base, { query = { ["$select"] = "id" } })
    if exists then
      error(fname .. " already exists: use replace_file to change it", 0)
    elseif not tostring(err):find("answered 404", 1, true) then
      error(err, 0)
    end
    local mime = text_exts[ext_of(fname)] or "text/plain"
    local created = http.put(item_base .. "/content", {
      query = { ["@microsoft.graph.conflictBehavior"] = "fail" },
      headers = { ["Content-Type"] = mime .. "; charset=UTF-8" },
      body = a.text,
    })
    return { id = created.id, name = created.name, url = created.webUrl }
  end,
}

tool {
  name = "replace_file",
  access = "write",
  about = "Replace all the text of a text file in a SharePoint document library. The version before stays in SharePoint's version history.",
  input = {
    library_input,
    { name = "file", about = "Its id from files, or its /path" },
    { name = "name", about = "Its name now, exactly: the user sees it when they're asked" },
    { name = "text", about = "All of it, not only what changes" },
  },
  run = function(a)
    if #a.text > max_write then
      error("text is too large to write here (max 4 MB)", 0)
    end
    local f = known_file(a)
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
    local now = http.put(api .. "/drives/" .. url.escape(a.library) .. "/items/" .. url.escape(f.id) .. "/content", {
      headers = headers, body = a.text,
    })
    return { id = now.id, name = now.name, url = now.webUrl }
  end,
}

tool {
  name = "lists",
  access = "read",
  about = "The lists of a SharePoint site, with their ids",
  input = { site_input },
  run = function(a)
    local s = open_site(a.site)
    local found = http.get(api .. "/sites/" .. url.escape(s.id) .. "/lists", {
      query = { ["$select"] = "id,displayName,name,description,webUrl,list" },
    })
    local out = {}
    for _, l in ipairs(found.value or {}) do
      if not (l.list and l.list.hidden) then
        out[#out + 1] = {
          id = l.id,
          name = l.displayName or l.name,
          about = l.description and l.description ~= "" and l.description or nil,
          template = l.list and l.list.template or nil,
          url = l.webUrl,
        }
      end
    end
    return { site = s.id, site_name = site_title(s), lists = json.list(out) }
  end,
}

tool {
  name = "list_items",
  access = "read",
  about = "Read items and their column values from a SharePoint list",
  input = {
    site_input, list_input,
    { name = "limit", type = "integer", about = "How many, up to 100. 50 if left out.", optional = true },
  },
  run = function(a)
    local s = open_site(a.site)
    local limit = math.min(math.max(a.limit or 50, 1), 100)
    local found = http.get(api .. "/sites/" .. url.escape(s.id) .. "/lists/" .. url.escape(a.list) .. "/items", {
      query = { ["$expand"] = "fields", ["$top"] = limit },
    })
    local out = {}
    for _, item in ipairs(found.value or {}) do
      out[#out + 1] = {
        id = item.id,
        title = item.fields and item.fields.Title or "",
        fields = clean_fields(item.fields),
        changed = item.lastModifiedDateTime,
        url = item.webUrl,
      }
    end
    return { items = json.list(out), more = found["@odata.nextLink"] ~= nil }
  end,
}

tool {
  name = "create_item",
  access = "write",
  about = "Add a new item to a SharePoint list",
  input = {
    site_input, site_name, list_input, list_name,
    { name = "fields", about = 'JSON object of column names to values: {"Title": "Q1 review", "Status": "Open"}' },
  },
  run = function(a)
    local fields = decode_fields(a.fields)
    local s = known_site(a)
    local l = known_list(s, a)
    local created = http.post(api .. "/sites/" .. url.escape(s.id) .. "/lists/" .. url.escape(l.id) .. "/items", {
      json = { fields = fields },
    })
    return { id = created.id, url = created.webUrl }
  end,
}

tool {
  name = "update_item",
  access = "write",
  about = "Update columns of an item in a SharePoint list",
  input = {
    site_input, list_input, list_name,
    { name = "item", about = "The item's id, from list_items" },
    { name = "title", about = "The item's Title now, exactly: the user sees it when they're asked. \"\" if it has none." },
    { name = "fields", about = 'JSON object of column names to update: {"Status": "Done"}' },
  },
  run = function(a)
    local fields = decode_fields(a.fields)
    local s = open_site(a.site)
    local l = known_list(s, a)
    local item = known_item(s, l, a)
    local updated = http.patch(api .. "/sites/" .. url.escape(s.id) .. "/lists/" .. url.escape(l.id) .. "/items/" .. url.escape(item.id) .. "/fields", {
      json = fields,
    })
    return { id = item.id, fields = clean_fields(updated), url = item.webUrl }
  end,
}

tool {
  name = "delete_item",
  access = "write",
  about = "Delete an item from a SharePoint list",
  input = {
    site_input, list_input, list_name,
    { name = "item", about = "The item's id, from list_items" },
    { name = "title", about = "The item's Title now, exactly: the user sees it when they're asked. \"\" if it has none." },
  },
  run = function(a)
    local s = open_site(a.site)
    local l = known_list(s, a)
    local item = known_item(s, l, a)
    http.delete(api .. "/sites/" .. url.escape(s.id) .. "/lists/" .. url.escape(l.id) .. "/items/" .. url.escape(item.id))
    return "Deleted item " .. item.id
  end,
}
