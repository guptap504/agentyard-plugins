-- Canva: MCP server.

connector {
  api = 2,
  name = "canva",
  title = "Canva",
  about = "Designs, templates, folders and assets in Canva: search, read and create",
  mcp = "https://mcp.canva.com/mcp",
  sign_in = oauth {
    authorize = "https://mcp.canva.com/authorize",
    token = "https://mcp.canva.com/token",
    register = "https://mcp.canva.com/register",
    scopes = {
      "profile:read",
      "design:meta:read",
      "design:content:write",
      "design:content:read",
      "folder:read",
      "folder:write",
      "brandtemplate:content:read",
      "brandtemplate:meta:read",
      "brandtemplate:content:write",
      "comment:write",
      "comment:read",
      "asset:read",
      "asset:write",
      "brandkit:read",
      "help:answers:read",
      "help:answers:write",
    },
    params = { resource = "https://mcp.canva.com/mcp" },
  },
  setup = [[
Choose **Sign in** below. Your browser opens to authorize Canva—no developer app or API key is needed.
]],
}
