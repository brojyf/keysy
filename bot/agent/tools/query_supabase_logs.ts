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

// Log messages can hold SQL text and user input, so the tool never returns them.
// It returns only pg_cron facts that match a fixed pattern.
// A job name appears only for these commands, which come from supabase/migrations.
const cronJobNames = new Map([
  ["select public.delete_idle_sessions()", "delete-idle-sessions"],
  ["delete from public.invitations where started_at < now() - interval '37 days'", "delete-old-invitations"],
  ["select public.purge_deleted_accounts()", "purge-deleted-accounts"],
]);
const cronLinePattern = /^cron job (\d+) (starting: |(?:COMMAND )?completed: )?/;
// The failure formats of pg_cron.c: "failed", a fixed reason, or the SQL error text.
const cronFailurePattern = new RegExp(
  "^(?:failed|connection failed|connection lost|job startup timeout|job canceled|COPY not supported)$" +
    "|^(?:could not start background process|unable to create a DSM segment); more details may be available in the server log$" +
    "|^(?:ERROR|FATAL|PANIC): ",
);

// pg_cron.c writes "starting: <command>" and "completed: <result>" for a run.
// A line in no known format returns null, so a normal log line is never called a failure.
function summarizeCronLine(message: string) {
  const match = cronLinePattern.exec(message);
  if (!match) return null;
  const job = Number(match[1]);
  const rest = message.slice(match[0].length);
  if (match[2] === undefined) return cronFailurePattern.test(rest) ? { job, status: "failed" } : null;
  if (match[2] !== "starting: ") return { job, status: "completed" };
  const name = cronJobNames.get(rest);
  return name ? { job, status: "starting", name } : { job, status: "starting" };
}

export default defineTool({
  description: `Read Postgres logs of the Keysy production Supabase database through the Supabase Management API.
Use it to find database problems and check scheduled pg_cron jobs.

Inputs:
- minutes is how far back to read. The default is 60. The API allows at most 24 hours (1440 minutes) per call.
- minLevel defaults to WARNING. This returns WARNING, ERROR, FATAL, and PANIC lines. Use LOG to read all levels.
- cronOnly keeps only pg_cron job lines. The default is false.

Output:
- from and to give the requested time window. All times are UTC.
- entries holds up to 50 lines, newest first. Each line has time, severity, code (the SQLSTATE), and cron.
- The tool never returns log message text, because it can hold SQL and user data. A WARNING or ERROR line shows only its severity and SQLSTATE. Say so when the user asks for the text.
- cron is null for lines that are not pg_cron job lines. For a pg_cron line, cron has job (the number) and status (starting, completed, or failed). A failed status covers the known pg_cron failure lines, and the tool does not return the reason. A cron line in an unknown format has cron null. A starting line also has name when its command is one of the known jobs.
- truncated is true when the query found more lines than the tool returned.

How to read it:
- With the default inputs, empty entries means no WARNING or higher lines appeared in the returned logs for the window.
- For pg_cron, use minLevel LOG and cronOnly true.
- Each run writes a starting line and then a completed or failed line with the same job number.
- A start without a completion can mean the run failed or is still running.
- The completed and failed lines show only the job number, and the number changes if someone recreates the job. Identify a job by the name in the starting line of the same run. If the starting line has no name, or the window has no starting line for that number, report only the number. A starting line without a name means the job runs a command the tool does not know.
- The expected jobs run daily: purge-deleted-accounts (select public.purge_deleted_accounts()) at about 03:00 UTC, delete-idle-sessions (select public.delete_idle_sessions()) at about 04:00 UTC, and delete-old-invitations (a delete from public.invitations) at about 05:00 UTC.
- Checkpoint lines at LOG level are normal.
- Report the requested window (from and to), the number of entries, and truncated. When entries are empty or the oldest one is newer than from, that only means no matching line was logged. Do not report a retention gap or claim that a job never ran, unless you have separate evidence about log coverage.
- If the API returns HTTP 429, tell the user to retry later. Do not retry in a loop.`,
  inputSchema: z.object({
    minutes: z.number().int().min(1).max(1440).default(60).describe("How far back to read, in minutes. The maximum is 1440 (24 hours)."),
    minLevel: z.enum(["WARNING", "LOG"]).default("WARNING").describe(
      "WARNING returns WARNING, ERROR, FATAL, and PANIC lines. LOG returns all lines, including pg_cron runs and checkpoints.",
    ),
    cronOnly: z.boolean().default(false).describe("Keep only pg_cron job lines."),
  }),
  label: { start: () => "Query Supabase logs" },
  async execute({ minutes, minLevel, cronOnly }, ctx) {
    const token = process.env.SUPABASE_BOT_TOKEN;
    if (!token) throw new Error("SUPABASE_BOT_TOKEN is not set");

    const now = Date.now();
    const from = new Date(now - minutes * 60_000).toISOString();
    const to = new Date(now).toISOString();
    let sql = "select timestamp, log_attributes['parsed.error_severity'] as severity, log_attributes['parsed.sql_state_code'] as code, event_message from logs where source = 'postgres_logs'";
    if (minLevel === "WARNING") {
      sql += " and log_attributes['parsed.error_severity'] in ('WARNING', 'ERROR', 'FATAL', 'PANIC')";
    }
    if (cronOnly) sql += " and event_message like 'cron job %'";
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
        cron: summarizeCronLine(event_message),
      };
    });
    return { from, to, entries, truncated: body.result.length > maxEntries };
  },
});
