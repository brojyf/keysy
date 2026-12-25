## Working Principles

- Use English for all repository content (including UI copy, documentation, comments, and test descriptions), commit messages, PR titles, and PR descriptions. Write replies in ASD-STE100 (Simplified Technical English) style.
- Before proposing architecture, research online how major tech companies handle similar cases and explain options, trade-offs, and your recommendation. Implement only after I finalize or approve the architecture.
- If anything is unclear, uncertain, questionable, or disputed, stop and ask me. Never make assumptions on my behalf.
- Use minimal code and change only what the task requires; avoid premature abstractions, unrequested features, unused configuration, and unrelated refactoring or formatting. Abstract only when code is reused. Clean up only what you introduced. Suggest simpler alternatives.
- Never write comments in source code, including doc comments, unless they mark an upstream issue; then leave only its URL. This rule does not cover tool directives or config files such as workflows. Put rationale in the PR description and lasting invariants in the nearest `AGENTS.md`.
- When designing, reference the design tokens in `design/tokens`. Do not add unnecessary or redundant UI elements. Every element must serve a clear, distinct purpose.
- Separate responsibilities, use clear domain-specific names and appropriate directories, and split large files or functions when needed.
- Define success criteria first and a verification check for each plan step; support correctness claims with tests, logs, or results.
- For bugs, write a failing test before fixing. Verify new features with tests as you go.

## Tech Stack

- Use Bun and TypeScript 7 for web applications.
- Use Go with Gin for backend services, GORM for database access, and Air for automatic rebuilds and restarts during development.

## Git Workflow

0. Never run destructive Git operations unless explicitly requested.
1. Branch from the latest `origin/main` and open a draft PR that targets `main` and has a `WIP: ` title prefix. Never commit directly to `main`.
2. Commit and push on your own when you complete a feature. Use `<type>(<scope>): <description>` for all commit messages (including squash commits) and PR titles, excluding the temporary `WIP: ` prefix.
3. After review, remove the `WIP: ` prefix and draft status. Squash-merge only after CI passes and explicit human confirmation, and append the PR number to the squash merge commit message, for example `(#123)`. After squash merge, delete the remote branch and the local branch or worktree.

## CI/CD

- GitHub Actions applies production Supabase migrations after CI passes on the same `main` commit. Set the `SUPABASE_ACCESS_TOKEN` and `SUPABASE_DB_PASSWORD` repository secrets and the `SUPABASE_PROJECT_ID` repository variable. Scope the token to the production project with Read access to Project Settings, API Keys, API Key Secrets, and Connection Pooling. Keep preview branches enabled, but disable Supabase's native Deploy to production option to avoid duplicate migration runners.
- GitHub Actions deploys `web/`, `wiki/`, and `dashboard/` to Cloudflare Workers after CI passes on the same `main` commit. The dashboard deploys after the same commit's Fly deployment succeeds. Each deployment job runs one at a time and skips commits that are no longer the tip of `main`. Set the `CLOUDFLARE_API_TOKEN` repository secret and `CLOUDFLARE_ACCOUNT_ID` repository variable. Disable Cloudflare Git builds to prevent duplicate production deployments. See `.github/workflows/deploy.yml`.
- GitHub Actions deploys `bot/` (an eve agent) to Vercel after CI passes on the same `main` commit, with the same one-at-a-time and tip-of-`main` checks. Set the `VERCEL_TOKEN` repository secret and the `VERCEL_ORG_ID` and `VERCEL_PROJECT_ID` repository variables. Set the Vercel project Root Directory to `bot` and disconnect Vercel Git builds. See `.github/workflows/deploy.yml`.
- Fly CD deploys the Fly app `keysy` (api, auth, notify, and OTel collector in one machine) after CI and the same commit's Supabase migration job pass on `main`. Migrations and Fly deployments each run one at a time and check the tip of `main` before making changes. Failure of the migration blocks Fly deployment. Discord reports Supabase migration, backend, web and wiki, dashboard, and bot results separately. See `.github/workflows/deploy.yml`.
- On SIGTERM, `deploy/s6/.s6-svscan/SIGTERM` gives api, auth, notify, and kms 10 s in all and stops the OTel collector last. Keep this below the Fly `kill_timeout` (15 s), so that the collector can send its buffered telemetry. Never pass `-t 0` to `s6-svwait`; it waits with no limit.

## CLI tools

- Use `fly` to manage Fly.io deployments.
- Use `wrangler` (Cloudflare's CLI) to manage Workers deployments, including `docs/` and `wiki/`.
- Use `supabase` to manage Supabase resources.
- Use `gcx` (Grafana's CLI) to query telemetry and manage Grafana resources.
- Use `vercel` to manage Vercel resources, such as the environment variables of `bot/`.
- Use `resend` to manage Resend resources, such as email templates and sending domains.
