import { afterEach, expect, mock, test } from "bun:test";

const { default: queryAivenServices } = await import("../agent/tools/query_aiven_services");

const execute = queryAivenServices.execute as (
  input: { service: string; period: string },
  ctx: { abortSignal: AbortSignal },
) => Promise<unknown>;
const ctx = { abortSignal: new AbortController().signal };
const originalFetch = globalThis.fetch;

afterEach(() => {
  globalThis.fetch = originalFetch;
  delete process.env.AIVEN_TOKEN;
});

const serviceBody = {
  service: {
    service_name: "keysy-audit",
    service_type: "pg",
    plan: "free-1-1gb",
    state: "RUNNING",
    node_states: [{ name: "keysy-audit-1", role: "master", state: "running", availability_zone: "sfo3" }],
    maintenance: { dow: "monday", time: "02:38:22", enabled: true, updates: [{ description: "Upgrade PostgreSQL", start_at: "2026-12-07T02:38:22Z" }] },
    service_uri: "postgres://avnadmin:secret@host:1/defaultdb",
    users: [{ username: "avnadmin", password: "secret" }],
  },
};

const node = "keysy-audit-1 (master)";
const metricsBody = {
  metrics: {
    mem_usage: {
      hints: { title: "Memory usage %" },
      data: {
        cols: [
          { label: "time", type: "date" },
          { label: node, type: "number" },
        ],
        rows: [
          [
            { label: "time", type: "date" },
            { label: node, type: "number" },
          ],
          ["Date(2026,11,2,22,50,0)", 80],
          ["Date(2026,11,2,22,50,30)", 90],
          ["Date(2026,11,2,22,51,0)", 70],
        ],
      },
    },
  },
};

test("returns the state and a summary of each metric per node, without credentials", async () => {
  process.env.AIVEN_TOKEN = "aiven_token";
  const fetchMock = mock(async (url: string | URL | Request, _init?: RequestInit) =>
    Response.json(String(url).endsWith("/metrics") ? metricsBody : serviceBody),
  );
  globalThis.fetch = fetchMock as unknown as typeof fetch;

  const output = (await execute({ service: "keysy-audit", period: "hour" }, ctx)) as Record<string, unknown>;

  const [serviceCall, metricsCall] = fetchMock.mock.calls;
  expect(String(serviceCall![0])).toBe("https://api.aiven.io/v1/project/keysy/service/keysy-audit");
  expect(new Headers(serviceCall![1]?.headers).get("Authorization")).toBe("aivenv1 aiven_token");
  expect(String(metricsCall![0])).toBe("https://api.aiven.io/v1/project/keysy/service/keysy-audit/metrics");
  expect(metricsCall![1]?.method).toBe("POST");
  expect(metricsCall![1]?.body).toBe(JSON.stringify({ period: "hour" }));

  const { checkedAt, ...rest } = output;
  expect(checkedAt).toEqual(expect.any(String));
  expect(rest).toEqual({
    service: "keysy-audit",
    type: "pg",
    plan: "free-1-1gb",
    state: "RUNNING",
    nodes: [{ name: "keysy-audit-1", role: "master", state: "running" }],
    maintenance: {
      enabled: true,
      day: "monday",
      timeUtc: "02:38:22",
      pendingUpdates: [{ description: "Upgrade PostgreSQL", startAt: "2026-12-07T02:38:22Z" }],
    },
    metrics: {
      mem_usage: {
        title: "Memory usage %",
        nodes: {
          [node]: {
            latest: { time: "2026-12-02T22:51:00.000Z", value: 70 },
            max: { time: "2026-12-02T22:50:30.000Z", value: 90 },
            min: 70,
            avg: 80,
          },
        },
      },
    },
  });
  expect(JSON.stringify(output)).not.toContain("secret");
});

test("keeps the service state when the metrics request fails", async () => {
  process.env.AIVEN_TOKEN = "aiven_token";
  globalThis.fetch = (async (url: string | URL | Request) =>
    String(url).endsWith("/metrics")
      ? Response.json({ message: "Service unavailable" }, { status: 503 })
      : Response.json({ service: { ...serviceBody.service, state: "POWEROFF" } })) as unknown as typeof fetch;

  const output = (await execute({ service: "keysy-audit", period: "hour" }, ctx)) as Record<string, unknown>;

  expect(output.state).toBe("POWEROFF");
  expect(output.metrics).toBeNull();
  expect(output.metricsError).toBe("Aiven API returned HTTP 503: Service unavailable");
});

test("returns a null startAt when Aiven omits start_at", async () => {
  process.env.AIVEN_TOKEN = "aiven_token";
  const maintenance = { dow: "friday", time: "17:47:35", enabled: false, updates: [{ description: "Fix Kafka ACLs" }] };
  globalThis.fetch = (async (url: string | URL | Request) =>
    Response.json(
      String(url).endsWith("/metrics") ? metricsBody : { service: { ...serviceBody.service, maintenance } },
    )) as unknown as typeof fetch;

  const output = (await execute({ service: "keysy-kafka", period: "hour" }, ctx)) as Record<string, unknown>;

  expect(output.maintenance).toEqual({
    enabled: false,
    day: "friday",
    timeUtc: "17:47:35",
    pendingUpdates: [{ description: "Fix Kafka ACLs", startAt: null }],
  });
});

test("passes the Aiven error message to the model", async () => {
  process.env.AIVEN_TOKEN = "wrong";
  globalThis.fetch = (async () =>
    Response.json({ errors: [{ message: "Invalid token", status: 401 }], message: "Invalid token" }, { status: 401 })) as unknown as typeof fetch;

  await expect(execute({ service: "keysy-kafka", period: "day" }, ctx)).rejects.toThrow(
    "Aiven API returned HTTP 401: Invalid token",
  );
});

test("fails when AIVEN_TOKEN is not set", async () => {
  await expect(execute({ service: "keysy-kafka", period: "day" }, ctx)).rejects.toThrow("AIVEN_TOKEN is not set");
});
