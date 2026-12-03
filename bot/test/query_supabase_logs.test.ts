import { afterEach, beforeEach, expect, mock, setSystemTime, test } from "bun:test";
import type { ZodType } from "zod";
import fixture from "./fixtures/supabase_postgres_logs.json";

const { default: querySupabaseLogs } = await import("../agent/tools/query_supabase_logs");

type LogsInput = Parameters<typeof querySupabaseLogs.execute>[0];
const inputSchema = querySupabaseLogs.inputSchema as ZodType<LogsInput>;
const execute = querySupabaseLogs.execute as (
  input: LogsInput,
  ctx: { abortSignal: AbortSignal },
) => ReturnType<typeof querySupabaseLogs.execute>;
const ctx = { abortSignal: new AbortController().signal };
const originalFetch = globalThis.fetch;
const token = "supabase-test-token";
const now = "2026-12-03T01:00:00.000Z";
const dayStart = "2026-12-02T01:00:00.000Z";

function mockResponse(response: Response) {
  const fetchMock = mock(async (_url: string | URL | Request, _init?: RequestInit) => response);
  globalThis.fetch = fetchMock as unknown as typeof fetch;
  return fetchMock;
}

function readLogs(input: Partial<LogsInput> = {}) {
  return execute(inputSchema.parse(input), ctx);
}

beforeEach(() => {
  process.env.SUPABASE_BOT_TOKEN = token;
  setSystemTime(new Date(now));
});

afterEach(() => {
  globalThis.fetch = originalFetch;
  delete process.env.SUPABASE_BOT_TOKEN;
  setSystemTime();
});

test.each([
  {
    name: "default WARNING",
    input: {},
    from: "2026-12-03T00:00:00.000Z",
    sql: "select timestamp, log_attributes['parsed.error_severity'] as severity, log_attributes['parsed.sql_state_code'] as code, event_message from logs where source = 'postgres_logs' and log_attributes['parsed.error_severity'] in ('WARNING', 'ERROR', 'FATAL', 'PANIC') order by timestamp desc limit 51",
  },
  {
    name: "LOG with cronOnly",
    input: { minLevel: "LOG", cronOnly: true, minutes: 1440 },
    from: dayStart,
    sql: "select timestamp, log_attributes['parsed.error_severity'] as severity, log_attributes['parsed.sql_state_code'] as code, event_message from logs where source = 'postgres_logs' and event_message like 'cron job %' order by timestamp desc limit 51",
  },
  {
    name: "LOG without text",
    input: { minLevel: "LOG", minutes: 1 },
    from: "2026-12-03T00:59:00.000Z",
    sql: "select timestamp, log_attributes['parsed.error_severity'] as severity, log_attributes['parsed.sql_state_code'] as code, event_message from logs where source = 'postgres_logs' order by timestamp desc limit 51",
  },
] as const)("sends the request for $name", async ({ input, from, sql }) => {
  const fetchMock = mockResponse(Response.json({ result: [] }));

  await readLogs(input);

  expect(fetchMock).toHaveBeenCalledTimes(1);
  const [requestUrl, init] = fetchMock.mock.calls[0]!;
  const url = new URL(String(requestUrl));
  expect(url.origin).toBe("https://api.supabase.com");
  expect(url.pathname).toBe("/v1/projects/fwlaxjslfaqarfxiuskd/analytics/endpoints/logs");
  expect(Object.fromEntries(url.searchParams)).toEqual({ sql, iso_timestamp_start: from, iso_timestamp_end: now });
  expect(init?.method ?? "GET").toBe("GET");
  expect(new Headers(init?.headers).get("Authorization")).toBe(`Bearer ${token}`);
  expect(init?.signal).toBe(ctx.abortSignal);
});

test("maps the Postgres log fixture to UTC entries, newest first", async () => {
  mockResponse(Response.json(fixture));
  const times = [
    "2026-12-03T00:45:05.785Z",
    "2026-12-03T00:45:03.221Z",
    "2026-12-02T23:10:01.709Z",
    "2026-12-02T05:00:00.238Z",
    "2026-12-02T05:00:00.134Z",
    "2026-12-02T04:00:00.232Z",
    "2026-12-02T04:00:00.080Z",
    "2026-12-02T03:00:00.395Z",
    "2026-12-02T03:00:00.157Z",
  ];

  const cronSummaries = [
    null,
    null,
    null,
    { job: 2, status: "completed" },
    { job: 2, status: "starting", name: "delete-old-invitations" },
    { job: 1, status: "completed" },
    { job: 1, status: "starting", name: "delete-idle-sessions" },
    { job: 3, status: "completed" },
    { job: 3, status: "starting", name: "purge-deleted-accounts" },
  ];

  await expect(readLogs({ minLevel: "LOG", minutes: 1440 })).resolves.toEqual({
    from: dayStart,
    to: now,
    entries: fixture.result.map(({ severity, code }, index) => ({
      time: times[index],
      severity,
      code,
      cron: cronSummaries[index],
    })),
    truncated: false,
  });
});

test("keeps the first 50 rows and reports the extra row", async () => {
  const result = Array.from({ length: 51 }, (_, index) => ({
    ...fixture.result[0],
    event_message: `cron job ${index + 1} completed: 1 row`,
  }));
  mockResponse(Response.json({ result }));

  const output = await readLogs({ minLevel: "LOG" });

  expect(output.entries).toHaveLength(50);
  expect(output.entries.at(-1)?.cron).toEqual({ job: 50, status: "completed" });
  expect(output.truncated).toBe(true);
});

test("never returns message text, only time, severity, SQLSTATE, and recognized cron status", async () => {
  const messages = [
    "duration: 0.5 ms  statement: select * from profiles where email = 'person@example.com'",
    "statement: select private_value",
    'invalid input syntax for type uuid: "private-value"',
    "DETAIL: Key (email)=(person@example.com) already exists.",
    "PARAMETERS: $1 = 'private-value'",
    "cron job 4 ERROR:  duplicate key value for person@example.com",
    "cron job x starting: select 1",
    "normal log message",
  ];
  mockResponse(Response.json({
    result: messages.map((event_message) => ({ ...fixture.result[0], event_message })),
  }));

  const output = await readLogs({ minLevel: "LOG" });

  expect(output.entries.map(({ cron }) => cron)).toEqual([
    null, null, null, null, null, { job: 4, status: "failed" }, null, null,
  ]);
  for (const entry of output.entries) {
    expect(Object.keys(entry).sort()).toEqual(["code", "cron", "severity", "time"]);
  }
  expect(JSON.stringify(output)).not.toMatch(/private|person@example|profiles/);
});

test("names a known cron command and returns only the number for an unknown one", async () => {
  const messages = [
    "cron job 7 starting: select public.delete_idle_sessions()",
    "cron job 8 starting: select private_function('private-value')",
    "cron job 8 starting: constructor",
    "cron job 7 completed: 1 row",
    "cron job 7 COMMAND completed: DELETE 0 0",
  ];
  mockResponse(Response.json({
    result: messages.map((event_message) => ({ ...fixture.result[0], event_message })),
  }));

  const output = await readLogs({ minLevel: "LOG" });

  expect(output.entries.map(({ cron }) => cron)).toEqual([
    { job: 7, status: "starting", name: "delete-idle-sessions" },
    { job: 8, status: "starting" },
    { job: 8, status: "starting" },
    { job: 7, status: "completed" },
    { job: 7, status: "completed" },
  ]);
  expect(JSON.stringify(output)).not.toContain("private");
});

test("maps every pg_cron failure line to the failed status without its text", async () => {
  // Formats from pg_cron.c: a bare "failed", a fixed reason, and the SQL error text.
  const messages = [
    "cron job 9 failed",
    "cron job 9 connection failed",
    "cron job 9 connection lost",
    "cron job 9 job startup timeout",
    "cron job 9 job canceled",
    "cron job 9 COPY not supported",
    "cron job 9 could not start background process; more details may be available in the server log",
    "cron job 9 unable to create a DSM segment; more details may be available in the server log",
    "cron job 9 ERROR:  duplicate key value violates unique constraint\nDETAIL:  Key (email)=(person@example.com) already exists.\n",
  ];
  mockResponse(Response.json({
    result: messages.map((event_message) => ({ ...fixture.result[0], event_message })),
  }));

  const output = await readLogs({ minLevel: "LOG" });

  expect(output.entries.map(({ cron }) => cron)).toEqual(messages.map(() => ({ job: 9, status: "failed" })));
  expect(JSON.stringify(output)).not.toMatch(/person@example|duplicate/);
});

test("returns null for a cron-like line that has no known status", async () => {
  const messages = [
    "cron job 9 scheduler is ready",
    "cron job 9 failed over to the standby",
    "cron job 9 connection failed again",
    "cron job 9",
  ];
  mockResponse(Response.json({
    result: messages.map((event_message) => ({ ...fixture.result[0], event_message })),
  }));

  const output = await readLogs({ minLevel: "LOG" });

  expect(output.entries.map(({ cron }) => cron)).toEqual(messages.map(() => null));
});

test("uses null for an invalid timestamp or missing severity and code", async () => {
  mockResponse(Response.json({ result: [{ timestamp: "invalid", event_message: "A log line" }] }));

  const output = await readLogs();

  expect(output.entries).toEqual([{ time: null, severity: null, code: null, cron: null }]);
});

test("validates the window and supplies defaults", () => {
  expect(inputSchema.safeParse({ contains: "cron job" }).data).toEqual({ minutes: 60, minLevel: "WARNING", cronOnly: false });
  for (const minutes of [0, 1441]) {
    expect(inputSchema.safeParse({ minutes }).success).toBe(false);
  }
  expect(inputSchema.safeParse({ cronOnly: "yes" }).success).toBe(false);
  expect(inputSchema.safeParse({}).data).toEqual({ minutes: 60, minLevel: "WARNING", cronOnly: false });
});

test("returns no entries when no lines match", async () => {
  mockResponse(Response.json({ result: [] }));

  await expect(readLogs()).resolves.toEqual({
    from: "2026-12-03T00:00:00.000Z",
    to: now,
    entries: [],
    truncated: false,
  });
});

test("reports a query error in an HTTP 200 response", async () => {
  const error = "sql parser error: Expected: identifier, found: EOF";
  mockResponse(Response.json({ error }));

  await expect(readLogs()).rejects.toThrow(`Supabase logs query failed: ${error}`);
});

test("reports HTTP 429 without retrying", async () => {
  const fetchMock = mockResponse(Response.json({ message: "ThrottlerException: Too Many Requests" }, { status: 429 }));

  await expect(readLogs()).rejects.toThrow(
    "Supabase Management API returned HTTP 429: ThrottlerException: Too Many Requests",
  );
  expect(fetchMock).toHaveBeenCalledTimes(1);
});

test("reports only the status for a non-JSON HTTP error", async () => {
  mockResponse(new Response("Bad gateway", { status: 502 }));

  await expect(readLogs()).rejects.toThrow(/^Supabase Management API returned HTTP 502$/);
});

test("reports a malformed success response instead of returning no entries", async () => {
  mockResponse(Response.json({}));

  await expect(readLogs()).rejects.toThrow("Supabase logs response has no result array");
});

test("requires a token before making a request", async () => {
  delete process.env.SUPABASE_BOT_TOKEN;
  const fetchMock = mockResponse(Response.json({ result: [] }));

  await expect(readLogs()).rejects.toThrow("SUPABASE_BOT_TOKEN is not set");
  expect(fetchMock).not.toHaveBeenCalled();
});

test("redacts the token in HTTP errors and query errors, and never returns log messages", async () => {
  mockResponse(Response.json({ message: `Rejected ${token} twice: ${token}` }, { status: 403 }));
  await expect(readLogs()).rejects.toThrow(
    /^Supabase Management API returned HTTP 403: Rejected \[redacted\] twice: \[redacted\]$/,
  );

  mockResponse(Response.json({ error: `Invalid token ${token}` }));
  await expect(readLogs()).rejects.toThrow(/^Supabase logs query failed: Invalid token \[redacted\]$/);

  mockResponse(Response.json({ result: [{ ...fixture.result[0], event_message: `Token: ${token}` }] }));
  const output = await readLogs();
  expect(JSON.stringify(output)).not.toContain(token);
});

test("redacts the token if fetch throws it in an error", async () => {
  globalThis.fetch = (async () => {
    throw new Error(`Request failed with ${token}`);
  }) as unknown as typeof fetch;

  await expect(readLogs()).rejects.toThrow(/^Request failed with \[redacted\]$/);
});
