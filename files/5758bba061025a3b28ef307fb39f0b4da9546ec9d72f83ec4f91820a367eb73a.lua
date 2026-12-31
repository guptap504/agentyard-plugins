-- Airtable: MCP server.

connector {
  api = 2,
  name = "airtable",
  title = "Airtable",
  about = "Bases, tables, records and comments in Airtable: search, read and update",
  mcp = "https://mcp.airtable.com/mcp",
  sign_in = oauth {
    authorize = "https://airtable.com/oauth2/v1/authorize",
    token = "https://airtable.com/oauth2/v1/token",
    register = "https://airtable.com/oauth2/v1/register",
    scopes = {
      "data.records:read",
      "data.records:write",
      "schema.bases:read",
      "schema.bases:write",
      "data.recordComments:read",
      "data.recordComments:write",
      "workspacesAndBases:read",
    },
    params = { resource = "https://mcp.airtable.com" },
  },
  setup = [[
Choose **Sign in** below. Your browser opens to authorize Airtable and pick the bases to share—no developer app or API key is needed.
]],
}
