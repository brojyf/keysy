import { afterEach, expect, mock, test } from "bun:test";
import querySupabaseMetrics from "../agent/tools/query_supabase_metrics";

type Input = { window: "1h" | "6h" | "24h" };
const inputSchema = querySupabaseMetrics.inputSchema as unknown as { parse(input: unknown): Input };
const execute = querySupabaseMetrics.execute as (
  input: Input,
  ctx: { abortSignal: AbortSignal },
) => Promise<unknown>;
const ctx = { abortSignal: new AbortController().signal };
const originalFetch = globalThis.fetch;
const token = "glc_supabase_test_token";
const queryUrl = "https://prometheus-prod-67-prod-us-west-0.grafana.net/api/prom/api/v1/query";
const projectMatcher = "supabase_project_ref=\"fwlaxjslfaqarfxiuskd\"";
const selector = `{${projectMatcher}}`;
const cpuTotal = `sum(rate(node_cpu_seconds_total${selector}[5m]))`;
const cpuBusy = `100 * (1 - sum(rate(node_cpu_seconds_total{${projectMatcher},mode=~"idle|iowait"}[5m])) / ${cpuTotal})`;
const memoryUsed = `100 * (1 - node_memory_MemAvailable_bytes${selector} / node_memory_MemTotal_bytes${selector})`;
const connections = `sum(connection_stats_connection_count${selector})`;
const clientsWaiting = `sum(pgbouncer_pools_client_waiting_connections${selector})`;

afterEach(() => {
  globalThis.fetch = originalFetch;
  delete process.env.GRAFANA_TOKEN;
});

function sample(value: number | string, metric: Record<string, string> = {}) {
  return { metric, value: [1795817848.471, String(value)] };
}

function mockQueries(respond: (query: string) => Response) {
  process.env.GRAFANA_TOKEN = token;
  const fetchMock = mock(async (url: string | URL | Request, _init?: RequestInit) =>
    respond(new URL(String(url)).searchParams.get("query")!),
  );
  globalThis.fetch = fetchMock as unknown as typeof fetch;
  return fetchMock;
}

function vector(result: ReturnType<typeof sample>[] = []) {
  return Response.json({ status: "success", data: { resultType: "vector", result } });
}

test("queries the production project in Grafana with basic auth and returns the metric summary", async () => {
  const results = new Map([
    [cpuBusy, [sample(30.04)]],
    [`100 * sum(rate(node_cpu_seconds_total{${projectMatcher},mode="iowait"}[5m])) / ${cpuTotal}`, [sample(10.02)]],
    [`100 * sum(rate(node_cpu_seconds_total{${projectMatcher},mode="steal"}[5m])) / ${cpuTotal}`, [sample(5.01)]],
    [`count(count by (cpu) (node_cpu_seconds_total${selector}))`, [sample(2)]],
    [`node_load1${selector}`, [sample(0.1)]],
    [`node_load5${selector}`, [sample(0.034)]],
    [`node_load15${selector}`, [sample(0.011)]],
    [`node_memory_MemTotal_bytes${selector}`, [sample(452853760)]],
    [`node_memory_MemAvailable_bytes${selector}`, [sample(210501632)]],
    [`node_memory_SwapTotal_bytes${selector}`, [sample(1073737728)]],
    [`node_memory_SwapFree_bytes${selector}`, [sample(757878784)]],
    [`node_filesystem_size_bytes${selector}`, [sample(2077073408, { mountpoint: "/data" }), sample(10461904896, { mountpoint: "/" })]],
    [`node_filesystem_avail_bytes${selector}`, [sample(2890149888, { mountpoint: "/" }), sample(1790386176, { mountpoint: "/data" })]],
    [`pg_database_size_bytes{${projectMatcher},datname="postgres"}`, [sample(12170931)]],
    [`sum by (username) (connection_stats_connection_count${selector})`, [
      sample(2, { username: "supabase_admin" }), sample(2, { username: "authenticator" }), sample(3, { username: "other" }),
    ]],
    [`max_connections_connection_count${selector}`, [sample(60)]],
    [`sum by (user, mode) (supavisor_connections_active${selector})`, [sample(1, { user: "keysy_api", mode: "session" })]],
    [clientsWaiting, [sample(0)]],
    [`pg_up${selector}`, [sample(1)]],
    [`pgbouncer_up${selector}`, [sample(1)]],
    [`node_time_seconds${selector}`, [sample(1795817780)]],
    [`max_over_time((${cpuBusy})[1h:1m])`, [sample(42.16)]],
    [`max_over_time((${memoryUsed})[1h:1m])`, [sample(58.94)]],
    [`max_over_time((${connections})[1h:1m])`, [sample(12)]],
    [`max_over_time((${clientsWaiting})[1h:1m])`, [sample(2)]],
  ]);
  const fetchMock = mockQueries((query) => {
    const result = results.get(query);
    if (!result) throw new Error(`Unexpected PromQL: ${query}`);
    return vector(result);
  });
  const input = inputSchema.parse({});
  const pending = execute(input, ctx);
  const initialRequestCount = fetchMock.mock.calls.length;
  const output = await pending;

  expect(output).toEqual({
    metricsAt: "2026-11-27T22:16:20.000Z",
    databaseUp: true,
    poolerUp: true,
    cpu: { cores: 2, busyPercent: 30, iowaitPercent: 10, stealPercent: 5, load1: 0.1, load5: 0.03, load15: 0.01 },
    memory: { totalMiB: 432, availableMiB: 201, usedPercent: 53.5, swapTotalMiB: 1024, swapUsedMiB: 301 },
    disks: [
      { mountpoint: "/", sizeGiB: 9.74, availableGiB: 2.69, usedPercent: 72.4 },
      { mountpoint: "/data", sizeGiB: 1.93, availableGiB: 1.67, usedPercent: 13.8 },
    ],
    databaseSizeMiB: 11.6,
    connections: {
      current: 7,
      max: 60,
      usedPercent: 11.7,
      byUser: [{ user: "other", count: 3 }, { user: "authenticator", count: 2 }, { user: "supabase_admin", count: 2 }],
    },
    pooler: { supavisorClients: [{ user: "keysy_api", mode: "session", count: 1 }], pgbouncerClientsWaiting: 0 },
    peaks: { window: "1h", cpuBusyPercent: 42.2, memoryUsedPercent: 58.9, connections: 12, pgbouncerClientsWaiting: 2 },
  });

  expect(initialRequestCount).toBe(results.size);
  const queries = fetchMock.mock.calls.map(([url, init]) => {
    expect(String(url)).toStartWith(`${queryUrl}?query=`);
    expect(new Headers(init?.headers).get("Authorization")).toBe(`Basic ${btoa(`3678847:${token}`)}`);
    expect(init?.signal).toBe(ctx.abortSignal);
    const query = new URL(String(url)).searchParams.get("query")!;
    expect(query).toContain(projectMatcher);
    return query;
  });
  expect(queries.sort()).toEqual([...results.keys()].sort());
});

test("uses the selected peak window in all four peak queries", async () => {
  const fetchMock = mockQueries(() => vector());
  const input = inputSchema.parse({ window: "6h" });

  await expect(execute(input, ctx)).resolves.toMatchObject({
    peaks: { window: "6h", cpuBusyPercent: null, memoryUsedPercent: null, connections: null, pgbouncerClientsWaiting: null },
  });
  const peaks = fetchMock.mock.calls
    .map(([url]) => new URL(String(url)).searchParams.get("query")!)
    .filter((query) => query.startsWith("max_over_time("));
  expect(peaks.sort()).toEqual(
    [cpuBusy, memoryUsed, connections, clientsWaiting].map((expr) => `max_over_time((${expr})[6h:1m])`).sort(),
  );
});

test("returns null for empty vectors and non-finite samples", async () => {
  mockQueries((query) => {
    switch (query) {
      case `pgbouncer_up${selector}`: return vector([sample(0)]);
      case `node_load1${selector}`: return vector([sample("NaN")]);
      case `node_load5${selector}`: return vector([sample("+Inf")]);
      case `node_filesystem_size_bytes${selector}`: return vector([sample(10461904896, { mountpoint: "/" })]);
      case `node_filesystem_avail_bytes${selector}`: return vector([sample("-Inf", { mountpoint: "/" })]);
      case `sum by (username) (connection_stats_connection_count${selector})`:
        return vector([sample("NaN", { username: "other" }), sample(2, { username: "authenticator" })]);
      default: return vector();
    }
  });

  await expect(execute({ window: "1h" }, ctx)).resolves.toMatchObject({
    metricsAt: null,
    databaseUp: null,
    poolerUp: false,
    cpu: { load1: null, load5: null, load15: null },
    disks: [{ mountpoint: "/", sizeGiB: 9.74, availableGiB: null, usedPercent: null }],
    connections: {
      current: null,
      max: null,
      usedPercent: null,
      byUser: [{ user: "authenticator", count: 2 }, { user: "other", count: null }],
    },
    pooler: { supavisorClients: [], pgbouncerClientsWaiting: null },
  });
});

test("passes Prometheus query errors to the model", async () => {
  mockQueries(() => Response.json(
    { status: "error", errorType: "bad_data", error: "invalid expression" },
    { status: 400 },
  ));

  await expect(execute({ window: "1h" }, ctx)).rejects.toThrow("bad_data: invalid expression");
});

test("reports the HTTP status for a non-Prometheus body", async () => {
  mockQueries(() => new Response(`invalid token: ${token}`, { status: 401 }));

  await expect(execute({ window: "1h" }, ctx)).rejects.toEqual(new Error("Grafana Prometheus returned HTTP 401"));
});

test("fails without GRAFANA_TOKEN", async () => {
  const fetchMock = mockQueries(() => {
    throw new Error("Unexpected fetch");
  });
  delete process.env.GRAFANA_TOKEN;

  await expect(execute({ window: "1h" }, ctx)).rejects.toThrow(/^GRAFANA_TOKEN is not set$/);
  expect(fetchMock).not.toHaveBeenCalled();
});

test("removes the token from Prometheus and fetch errors", async () => {
  mockQueries(() => Response.json(
    { status: "error", errorType: "bad_data", error: `invalid token: ${token}` },
    { status: 400 },
  ));
  await expect(execute({ window: "1h" }, ctx)).rejects.toEqual(new Error("bad_data: invalid token: [redacted]"));

  mockQueries(() => {
    throw new Error(`fetch failed: ${token}`);
  });
  await expect(execute({ window: "1h" }, ctx)).rejects.toEqual(new Error("fetch failed: [redacted]"));
});
