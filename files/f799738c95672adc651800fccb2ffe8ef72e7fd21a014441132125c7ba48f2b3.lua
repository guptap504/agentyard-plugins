-- Atlassian: MCP server.

connector {
  api = 2,
  name = "atlassian",
  title = "Atlassian",
  about = "Jira issues and Confluence pages in Atlassian: search, read, create and update",
  mcp = "https://mcp.atlassian.com/v1/mcp",
  sign_in = oauth {
    authorize = "https://mcp.atlassian.com/v1/authorize",
    token = "https://mcp.atlassian.com/v1/token",
    register = "https://mcp.atlassian.com/v1/register",
  },
  setup = [[
Choose **Sign in** below. Your browser opens to authorize Atlassian and pick the Jira or Confluence site to share—no developer app or API key is needed.
]],
}
