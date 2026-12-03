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
    name: "LOG with cron job text",
    input: { minLevel: "LOG", contains: "cron job", minutes: 1440 },
    from: dayStart,
    sql: "select timestamp, log_attributes['parsed.error_severity'] as severity, log_attributes['parsed.sql_state_code'] as code, event_message from logs where source = 'postgres_logs' and event_message ilike '%cron job%' order by timestamp desc limit 51",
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

  await expect(readLogs({ minLevel: "LOG", minutes: 1440 })).resolves.toEqual({
    from: dayStart,
    to: now,
    entries: fixture.result.map(({ severity, code, event_message }, index) => ({
      time: times[index],
      severity,
      code,
      message: event_message,
    })),
    truncated: false,
  });
});

test("keeps the first 50 rows and reports the extra row", async () => {
  const result = Array.from({ length: 51 }, (_, index) => ({
    ...fixture.result[0],
    event_message: `Log line ${index + 1}`,
  }));
  mockResponse(Response.json({ result }));

  const output = await readLogs({ minLevel: "LOG" });

  expect(output.entries).toHaveLength(50);
  expect(output.entries.at(-1)?.message).toBe("Log line 50");
  expect(output.truncated).toBe(true);
});

test("shortens long messages and hides statement and detail text", async () => {
  const hidden = "[hidden: statement or detail text]";
  const messages = [
    "x".repeat(400),
    "statement: select private_value",
    "STATEMENT: select private_value",
    "execute query: select private_value",
    "DETAIL: Key (email) already exists.",
    "context: a local variable",
    "PARAMETERS: $1 = 'value'",
    "normal log message",
  ];
  mockResponse(Response.json({
    result: messages.map((event_message) => ({ ...fixture.result[0], event_message })),
  }));

  const output = await readLogs({ minLevel: "LOG" });

  expect(output.entries.map(({ message }) => message)).toEqual([
    `${"x".repeat(300)}…`, hidden, hidden, hidden, hidden, hidden, hidden, "normal log message",
  ]);
});

test("uses null for an invalid timestamp or missing severity and code", async () => {
  mockResponse(Response.json({ result: [{ timestamp: "invalid", event_message: "A log line" }] }));

  const output = await readLogs();

  expect(output.entries).toEqual([{ time: null, severity: null, code: null, message: "A log line" }]);
});

test("validates the window and text filter and supplies defaults", () => {
  for (const contains of ["'", ";", "%", "\\", "a".repeat(65)]) {
    expect(inputSchema.safeParse({ contains }).success).toBe(false);
  }
  for (const minutes of [0, 1441]) {
    expect(inputSchema.safeParse({ minutes }).success).toBe(false);
  }
  expect(inputSchema.safeParse({ contains: "Cron_job 2.0: starting-now" }).success).toBe(true);
  expect(inputSchema.safeParse({}).data).toEqual({ minutes: 60, minLevel: "WARNING" });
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

test("redacts the token in HTTP errors, query errors, and log messages", async () => {
  mockResponse(Response.json({ message: `Rejected ${token} twice: ${token}` }, { status: 403 }));
  await expect(readLogs()).rejects.toThrow(
    /^Supabase Management API returned HTTP 403: Rejected \[redacted\] twice: \[redacted\]$/,
  );

  mockResponse(Response.json({ error: `Invalid token ${token}` }));
  await expect(readLogs()).rejects.toThrow(/^Supabase logs query failed: Invalid token \[redacted\]$/);

  mockResponse(Response.json({ result: [{ ...fixture.result[0], event_message: `Token: ${token}` }] }));
  const output = await readLogs();
  expect(output.entries[0]?.message).toBe("Token: [redacted]");
});

test("redacts the token if fetch throws it in an error", async () => {
  globalThis.fetch = (async () => {
    throw new Error(`Request failed with ${token}`);
  }) as unknown as typeof fetch;

  await expect(readLogs()).rejects.toThrow(/^Request failed with \[redacted\]$/);
});
