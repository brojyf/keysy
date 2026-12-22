# bot

This is an [eve](https://eve.dev) agent bootstrapped with [`eve init`](https://eve.dev/docs/reference/cli#eve-init).

## Getting started

First, run the development server:

```bash
eve dev
```

The development TUI opens an interactive session where you can send messages to your agent.

Start by editing `agent/instructions.md` to define the agent's identity, purpose, tone, and response guidelines. Configure its model and runtime behavior in `agent/agent.ts`.

Add capabilities under `agent/`, including tools, connections, channels, skills, subagents, and schedules. eve reloads your changes as you work.

## Learn more

To learn more about eve, explore these resources:

- [eve documentation](https://eve.dev/docs) — learn about eve's features and authoring APIs.
- [eve on GitHub](https://github.com/vercel/eve) — view the source and contribute.

## Deploy on Vercel

Set `GOOGLE_GENERATIVE_AI_API_KEY` in the Vercel Production environment. The agent uses this key to call the Gemini API directly through the AI SDK.

Set `DISCORD_GUILD_ID` to the Discord server ID in the same environment. The bot accepts slash commands and interactive responses only from that server.

Set `FLY_API_TOKEN` to the full output of `fly tokens create readonly -o personal`, including the `FlyV1 ` prefix. The `query_fly_metrics` and `query_fly_logs` tools use it to read Fly.io metrics and logs.

Set `GRAFANA_TOKEN` to a token of the `keysy-bot` Grafana Cloud access policy, which has only the `logs:read` and `metrics:read` scopes on the `earnestsalad2096` stack. The `query_grafana_logs` and `query_grafana_metrics` tools use it to read Loki logs and Prometheus metrics.

The `query_supabase_metrics` tool also uses this token. It needs a Grafana Cloud Metrics Endpoint scrape job that scrapes the Supabase project metrics every minute.

Set `CLOUDFLARE_TOKEN` to a Cloudflare API token that has only the `Account Analytics: Read` and `Zone Analytics: Read` permissions, scoped to the Keysy account and the `keysy.net` zone. The `query_cloudflare_analytics` tool uses it to read HTTP request analytics and Web Analytics page loads through the GraphQL Analytics API.

Set `KAFKA_PASSWORD` to the password of the `keysy-bot` user on the `keysy-kafka` Aiven service. Its only permissions are the Kafka-native ACLs Describe on the `keysy.email` and `keysy.audit` topics and Describe on the `notify` and `audit` groups, so it can read offsets but not records. The `query_kafka_lag` tool uses it to read the consumer lag of keysy-notify and keysy-audit.

Set `AIVEN_TOKEN` to a token of the `keysy-bot` Aiven application user, which has only the `project:services:read` and `service:metrics:read` permissions on the `keysy` project. The `query_aiven_services` tool uses it to read the state and metrics of `keysy-kafka` and `keysy-audit`.

Set `SUPABASE_BOT_TOKEN` to a fine-grained Supabase access token scoped to the `keysy` project. Set only the Logs capability to Read only. The `query_supabase_logs` tool uses it to read the Postgres logs.

Deploy your agent to [Vercel](https://vercel.com) from the project root:

```bash
eve deploy
```

`eve deploy` links a Vercel project if needed and deploys the agent to production. See the [eve deployment documentation](https://eve.dev/docs/guides/deployment/vercel) for authentication, environment variables, and deployment options.
