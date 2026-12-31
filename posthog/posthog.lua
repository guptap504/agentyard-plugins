-- PostHog: MCP server.

connector {
  api = 2,
  name = "posthog",
  title = "PostHog",
  about = "Product analytics, insights, feature flags and experiments in PostHog",
  mcp = "https://mcp.posthog.com/mcp",
  sign_in = oauth {
    authorize = "https://oauth.posthog.com/oauth/authorize/",
    token = "https://oauth.posthog.com/oauth/token/",
    register = "https://oauth.posthog.com/oauth/register/",
    scopes = {
      "openid",
      "profile",
      "email",
      "introspection",
      "group.ai_tools:write",
      "group.customers:write",
      "group.data_model:write",
      "group.data_warehouse:write",
      "group.developer_experience:write",
      "group.feature_flags:write",
      "group.llm_analytics:write",
      "group.messaging:write",
      "group.observability:write",
      "group.organization:write",
      "group.product_analytics:write",
      "group.session_replay:write",
      "group.setup:write",
      "group.web_analytics:write",
      "file_system:write",
      "shared_artifact:read",
      "shared_artifact:write",
      "user:write",
    },
    params = { resource = "https://mcp.posthog.com/mcp" },
  },
  setup = [[
Choose **Sign in** below. Your browser opens to authorize PostHog—no developer app or API key is needed.
]],
}
