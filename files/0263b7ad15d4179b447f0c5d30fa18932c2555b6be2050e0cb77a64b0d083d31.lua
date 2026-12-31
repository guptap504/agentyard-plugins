-- Notion: MCP server.

connector {
  api = 2,
  name = "notion",
  title = "Notion",
  about = "Pages, databases and comments in Notion: search, read, create and update",
  mcp = "https://mcp.notion.com/mcp",
  sign_in = oauth {
    authorize = "https://mcp.notion.com/authorize",
    token = "https://mcp.notion.com/token",
    register = "https://mcp.notion.com/register",
    scopes = { "default" },
    params = { resource = "https://mcp.notion.com/mcp" },
  },
  setup = [[
Choose **Sign in** below. Your browser opens to authorize Notion and pick the pages to share—no developer app or API key is needed.
]],
}
