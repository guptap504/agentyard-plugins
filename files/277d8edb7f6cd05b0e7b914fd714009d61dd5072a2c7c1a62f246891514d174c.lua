-- GitLab: MCP server.

connector {
  api = 2,
  name = "gitlab",
  title = "GitLab",
  about = "Projects, issues, merge requests and pipelines on GitLab",
  mcp = "https://gitlab.com/api/v4/mcp",
  sign_in = oauth {
    authorize = "https://gitlab.com/oauth/authorize",
    token = "https://gitlab.com/oauth/token",
    register = "https://gitlab.com/oauth/register",
    scopes = { "mcp" },
    params = { resource = "https://gitlab.com/api/v4/mcp" },
  },
  setup = [[
Choose **Sign in** below. Your browser opens to authorize GitLab—no developer app or API key is needed.
]],
}
