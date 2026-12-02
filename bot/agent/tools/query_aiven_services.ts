import { defineTool } from "eve/tools";
import { z } from "zod";

const serviceUrl = "https://api.aiven.io/v1/project/keysy/service";

type AivenService = {
  service_name: string;
  service_type: string;
  plan: string;
  state: string;
  node_states: { name: string; role?: string; state: string }[];
  maintenance: { enabled: boolean; dow: string; time: string; updates: { description: string; start_at: string | null }[] };
};
type AivenMetric = { hints: { title: string }; data: { cols: { label: string }[]; rows: unknown[][] } };
type Point = { time: string; value: number };

export default defineTool({
  description: `Get the state and the host metrics of an Aiven service, such as CPU, disk, load, memory, and network.
Services:
- keysy-kafka: the Kafka cluster (2 nodes). keysy-api writes events to it, and keysy-notify reads them.
- keysy-audit: the PostgreSQL database (1 node) that stores the audit log.

Output:
- checkedAt: the UTC time of the check.
- state: RUNNING is healthy. Other values: REBUILDING, REBALANCING, POWEROFF.
- nodes: the state of each node.
- maintenance: the weekly maintenance window in UTC, and the pending updates. A node can restart when an update is applied. enabled false means automatic maintenance is off. startAt is the scheduled time of an update, or null when Aiven has not scheduled it; then it is applied in a later window.
- metrics: for each metric and node, the latest value, the max with its UTC time, the min, and the average over the period. Units are in the title. Aiven samples every 30 seconds for hour, 1 minute for day, and 5 minutes for week. A spike between samples does not show, so call the max the highest sample, not the peak.
- metricsError: set when the metrics request failed. Then metrics is null, and the state is still valid.

It does not show connections, locks, queries, or Kafka records.`,
  inputSchema: z.object({
    service: z.enum(["keysy-kafka", "keysy-audit"]),
    period: z.enum(["hour", "day", "week"]).describe("The time range of the metrics, ending now."),
  }),
  label: { start: ({ service }) => `Query Aiven ${service}` },
  async execute({ service, period }, ctx) {
    const token = process.env.AIVEN_TOKEN;
    if (!token) throw new Error("AIVEN_TOKEN is not set");

    const request = async <T>(url: string, init?: RequestInit) => {
      const response = await fetch(url, {
        ...init,
        headers: { Authorization: `aivenv1 ${token}`, "Content-Type": "application/json" },
        signal: ctx.abortSignal,
      });
      const body = (await response.json().catch(() => null)) as (T & { message?: string }) | null;
      if (!response.ok || !body) {
        throw new Error(`Aiven API returned HTTP ${response.status}${body?.message ? `: ${body.message}` : ""}`);
      }
      return body;
    };

    const [serviceResult, metricsResult] = await Promise.allSettled([
      request<{ service: AivenService }>(`${serviceUrl}/${service}`),
      request<{ metrics: Record<string, AivenMetric> }>(`${serviceUrl}/${service}/metrics`, {
        method: "POST",
        body: JSON.stringify({ period }),
      }),
    ]);
    if (serviceResult.status === "rejected") throw serviceResult.reason;

    // Pick fields one by one: the service response also carries connection URIs and user credentials.
    const s = serviceResult.value.service;
    return {
      checkedAt: new Date().toISOString(),
      service: s.service_name,
      type: s.service_type,
      plan: s.plan,
      state: s.state,
      nodes: s.node_states.map(({ name, role, state }) => ({ name, role, state })),
      maintenance: {
        enabled: s.maintenance.enabled,
        day: s.maintenance.dow,
        timeUtc: s.maintenance.time,
        pendingUpdates: s.maintenance.updates.map((update) => ({ description: update.description, startAt: update.start_at })),
      },
      metrics:
        metricsResult.status === "fulfilled"
          ? Object.fromEntries(
              Object.entries(metricsResult.value.metrics).map(([name, metric]) => [
                name,
                { title: metric.hints.title, nodes: summarizeNodes(metric) },
              ]),
            )
          : null,
      ...(metricsResult.status === "rejected" && { metricsError: (metricsResult.reason as Error).message }),
    };
  },
});

// Aiven returns a Google Charts table: one row per sample, the first column is the time and the
// other columns are nodes. The first row repeats the column headers.
function summarizeNodes({ data }: AivenMetric) {
  const samples = data.rows.filter((row) => typeof row[0] === "string");
  return Object.fromEntries(
    data.cols.slice(1).map(({ label }, i) => {
      const points: Point[] = samples
        .filter((row) => typeof row[i + 1] === "number")
        .map((row) => ({ time: toUtc(row[0] as string), value: row[i + 1] as number }));
      if (points.length === 0) return [label, null];
      const values = points.map((point) => point.value);
      return [
        label,
        {
          latest: points.at(-1),
          max: points.reduce((max, point) => (point.value > max.value ? point : max)),
          min: Math.min(...values),
          avg: values.reduce((sum, value) => sum + value, 0) / values.length,
        },
      ];
    }),
  );
}

// "Date(2026,11,2,22,50,30)" is a UTC time with a zero-based month.
function toUtc(time: string) {
  const [year, month, day, hour, minute, second] = time.slice(5, -1).split(",").map(Number);
  return new Date(Date.UTC(year!, month!, day, hour, minute, second)).toISOString();
}
