import { defineTool } from "eve/tools";
import { z } from "zod";

const projectRef = "fwlaxjslfaqarfxiuskd";
const maxEntries = 50;

type SupabaseLogsResponse = {
  result?: {
    timestamp: string;
    severity?: string | null;
    code?: string | null;
    event_message: string;
  }[];
  error?: unknown;
  message?: unknown;
};

function redactToken(message: string, token: string) {
  return message.replaceAll(token, "[redacted]");
}

function formatLogMessage(message: string, token: string) {
  if (/^(statement:|execute |detail:|context:|parameters:)/i.test(message)) {
    return "[hidden: statement or detail text]";
  }
  const redacted = redactToken(message, token);
  return redacted.length > 300 ? `${redacted.slice(0, 300)}…` : redacted;
}

export default defineTool({
  description: `Read Postgres logs of the Keysy production Supabase database through the Supabase Management API.
Use it to find database problems and check scheduled pg_cron jobs.

Inputs:
- minutes is how far back to read. The default is 60. The API allows at most 24 hours (1440 minutes) per call.
- minLevel defaults to WARNING. This returns WARNING, ERROR, FATAL, and PANIC lines. Use LOG to read all levels.
- contains keeps only messages that include this text, ignoring case. It is optional.

Output:
- from and to give the requested time window. All times are UTC.
- entries holds up to 50 lines, newest first. Each line has time, severity, code, and message.
- truncated is true when the query found more lines than the tool returned.

How to read it:
- With the default inputs, empty entries means no problems appeared in the logs for the window.
- For pg_cron, use minLevel LOG and contains "cron job".
- Each run writes "cron job N starting: <command>" and then "cron job N completed: <result>" or a failure line. "cron job N COMMAND completed: <result>" also shows completion.
- A start without a completion can mean the run failed or is still running. A WARNING or ERROR that names the job can indicate failure.
- Job 1 is delete-idle-sessions and runs daily at about 04:00 UTC.
- Job 2 is delete-old-invitations and runs daily at about 05:00 UTC.
- Job 3 is purge-deleted-accounts and runs daily at about 03:00 UTC.
- The log shows only the job number. The number changes if someone recreates the job.
- Checkpoint lines at LOG level are normal.
- Log retention can be shorter than the requested window. If the oldest returned line is newer than from, report the gap. Do not claim that a job never ran.
- If the API returns HTTP 429, tell the user to retry later. Do not retry in a loop.`,
  inputSchema: z.object({
    minutes: z.number().int().min(1).max(1440).default(60).describe("How far back to read, in minutes. The maximum is 1440 (24 hours)."),
    minLevel: z.enum(["WARNING", "LOG"]).default("WARNING").describe(
      "WARNING returns WARNING, ERROR, FATAL, and PANIC lines. LOG returns all lines, including pg_cron runs and checkpoints.",
    ),
    contains: z.string().regex(/^[\w .:-]{1,64}$/).optional().describe(
      "Keep only messages that include this text, ignoring case. Use 1 to 64 letters, digits, spaces, underscores, dots, colons, or dashes.",
    ),
  }),
  label: { start: () => "Query Supabase logs" },
  async execute({ minutes, minLevel, contains }, ctx) {
    const token = process.env.SUPABASE_BOT_TOKEN;
    if (!token) throw new Error("SUPABASE_BOT_TOKEN is not set");

    const now = Date.now();
    const from = new Date(now - minutes * 60_000).toISOString();
    const to = new Date(now).toISOString();
    let sql = "select timestamp, log_attributes['parsed.error_severity'] as severity, log_attributes['parsed.sql_state_code'] as code, event_message from logs where source = 'postgres_logs'";
    if (minLevel === "WARNING") {
      sql += " and log_attributes['parsed.error_severity'] in ('WARNING', 'ERROR', 'FATAL', 'PANIC')";
    }
    if (contains) sql += ` and event_message ilike '%${contains}%'`;
    sql += ` order by timestamp desc limit ${maxEntries + 1}`;

    const url = new URL(`https://api.supabase.com/v1/projects/${projectRef}/analytics/endpoints/logs`);
    url.searchParams.set("sql", sql);
    url.searchParams.set("iso_timestamp_start", from);
    url.searchParams.set("iso_timestamp_end", to);
    const response = await fetch(url, {
      headers: { Authorization: `Bearer ${token}` },
      signal: ctx.abortSignal,
    }).catch((error: unknown) => {
      const message = error instanceof Error ? error.message : String(error);
      if (message.includes(token)) throw new Error(redactToken(message, token));
      throw error;
    });

    const body = (await response.json().catch(() => null)) as SupabaseLogsResponse | null;
    if (!response.ok) {
      const message = typeof body?.message === "string" ? `: ${redactToken(body.message, token)}` : "";
      throw new Error(`Supabase Management API returned HTTP ${response.status}${message}`);
    }
    // Query errors can arrive with HTTP 200.
    if (typeof body?.error === "string") {
      throw new Error(`Supabase logs query failed: ${redactToken(body.error, token)}`);
    }
    if (!Array.isArray(body?.result)) throw new Error("Supabase logs response has no result array");

    const entries = body.result.slice(0, maxEntries).map(({ timestamp, severity, code, event_message }) => {
      const time = new Date(`${timestamp}Z`);
      return {
        time: Number.isNaN(time.getTime()) ? null : time.toISOString(),
        severity: severity == null ? null : redactToken(severity, token),
        code: code == null ? null : redactToken(code, token),
        message: formatLogMessage(event_message, token),
      };
    });
    return { from, to, entries, truncated: body.result.length > maxEntries };
  },
});
