import { defineTool } from "eve/tools";
import { z } from "zod";

// Grafana Cloud stack earnestsalad2096. The user is the Prometheus instance ID, not a secret.
const prometheusQueryUrl = "https://prometheus-prod-67-prod-us-west-0.grafana.net/api/prom/api/v1/query";
const prometheusUser = "3678847";
const projectRef = "fwlaxjslfaqarfxiuskd";
const bytesPerMiB = 1024 ** 2;
const bytesPerGiB = 1024 ** 3;
// Prometheus keeps the last sample of a series for 5 minutes, so data older than this is not current.
const maxDataAgeMinutes = 5;
const windowMinutes = { "1h": 60, "6h": 360, "24h": 1440 };
// Grafana scrapes once a minute, so allow a little scrape jitter before a peak counts as partial.
const allowedMissingMinutes = 2;

type Labels = Record<string, string | undefined>;
type Sample = { metric: Labels; value: number | null };
type Peak = { value: number | null; coveredMinutes: number | null; complete: boolean | null };
type PrometheusResponse =
  | { status: "success"; data: { result: { metric: Labels; value: [number, string] }[] } }
  | { status: "error"; errorType: string; error: string };

function selector(name: string, matchers = "") {
  return `${name}{supabase_project_ref="${projectRef}"${matchers}}`;
}

function round(value: number | null, decimals: number, unit = 1) {
  return value === null ? null : Number((value / unit).toFixed(decimals));
}

function percent(value: number | null, total: number | null) {
  return value === null || total === null || total <= 0 ? null : round(100 * value / total, 1);
}

function subtract(total: number | null, available: number | null) {
  return total === null || available === null ? null : total - available;
}

function byMountpoint(samples: Sample[]) {
  return new Map(samples.flatMap(({ metric: { mountpoint }, value }) =>
    mountpoint === undefined ? [] : [[mountpoint, value] as const],
  ));
}

function isUp(value: number | null) {
  return value === null ? null : value === 1;
}

export default defineTool({
  description: `Read Keysy production Supabase database metrics from Grafana Cloud Prometheus.
Grafana scrapes the metrics every minute.
The database runs on a small instance. Read the actual values from the output.

Output fields:
- metricsAt: the UTC time of the last data point in the window. The data can be 1 to 2 minutes old.
- metricsFresh: true when metricsAt is at most 5 minutes old. When it is false or metricsAt is null, the collector delivers old or no data. Then databaseUp, poolerUp, cpu, memory, disks, databaseSizeMiB, connections, and pooler are null. Say that the current state is unknown and give metricsAt. Do not say that the database is up or down.
- databaseUp and poolerUp: whether PostgreSQL and PgBouncer respond.
- cpu: core count, CPU percentages, and load averages. The CPU percentages cover the last 5 minutes.
- memory: total and available memory, percent used, and swap in MiB.
- disks: size, available space, and percent used for the root and data volumes.
- databaseSizeMiB: size of the postgres database in MiB.
- connections: database-side connection counts, limit, percent used, and counts by user.
- pooler: pooled client counts by user and mode, and the number of PgBouncer clients that wait.
- peaks: the highest CPU busy percent, memory used percent, connection count, and PgBouncer waiting client count over window. windowMinutes is the window length. Each peak has its own value, coveredMinutes (the number of minutes that have data for that metric), and complete. When complete is false, that peak covers only its coveredMinutes. Say so. When complete is null, the peak or its coverage is unavailable.
- errors: one line for each failed query, in the form "field: error". The field is the output field that the failed query fills. That field is null. Other null fields have no data, not a failed query. Report the errors.
- A null value means the measurement is unavailable.

How to read it:
- High memory.usedPercent with rising memory.swapUsedMiB means memory pressure.
- If connections.usedPercent is near 100, new connections can fail. At 100, new connections fail.
- A pooler.pgbouncerClientsWaiting value above 0 means clients wait for a connection.
- pooler.supavisorClients counts pooled client connections. connections counts database-side connections.
- If databaseUp is false, the database does not answer.
- If all measurements are unavailable, say that the Grafana scrape of Supabase may be down. Do not guess.`,
  inputSchema: z.object({
    window: z.enum(["1h", "6h", "24h"]).default("1h").describe("The time window for peak values."),
  }),
  label: { start: () => "Query Supabase metrics" },
  async execute({ window }, ctx) {
    const token = process.env.GRAFANA_TOKEN;
    if (!token) throw new Error("GRAFANA_TOKEN is not set");

    const authorization = `Basic ${btoa(`${prometheusUser}:${token}`)}`;
    const errors: string[] = [];
    let queryCount = 0;
    let failedCount = 0;
    let firstFailure = "";
    // A failed query returns no samples, so one failure keeps the other measurements.
    // The field names the output field that the query fills.
    const query = async (field: string, expression: string): Promise<Sample[]> => {
      queryCount++;
      const url = new URL(prometheusQueryUrl);
      url.searchParams.set("query", expression);
      try {
        const response = await fetch(url, {
          headers: { Authorization: authorization },
          signal: ctx.abortSignal,
        });
        const body = (await response.json().catch(() => null)) as PrometheusResponse | null;
        if (body?.status === "error") throw new Error(`${body.errorType}: ${body.error}`);
        if (body?.status !== "success") throw new Error(`Grafana Prometheus returned HTTP ${response.status}`);
        return body.data.result.map(({ metric, value: [, rawValue] }) => {
          const value = Number(rawValue);
          return { metric, value: Number.isFinite(value) ? value : null };
        });
      } catch (error) {
        failedCount++;
        const message = (error instanceof Error ? error.message : String(error)).replaceAll(token, "[redacted]");
        firstFailure ||= message;
        const fieldError = `${field}: ${message}`;
        if (!errors.includes(fieldError)) errors.push(fieldError);
        return [];
      }
    };
    const value = async (field: string, expression: string) => (await query(field, expression))[0]?.value ?? null;
    // The coverage counts the raw samples of each metric. A subquery would count steps that reuse the last sample.
    // "min" needs every series of the metric. "max" needs any series, for metrics whose series come and go.
    const samples = (series: "min" | "max", metric: string) => ({ series, metric });
    const peak = async (
      field: string, expression: string, decimals: number, inputs: ReturnType<typeof samples>[],
    ): Promise<Peak> => {
      const [peakValue, ...sampleCounts] = await Promise.all([
        value(`${field}.value`, `max_over_time((${expression})[${window}:1m])`),
        ...inputs.map(({ series, metric }) =>
          value(`${field}.coveredMinutes`, `${series}(count_over_time(${metric}[${window}]))`)),
      ]);
      const covered = sampleCounts.includes(null) ? null : Math.min(...(sampleCounts as number[]));
      const coveredMinutes = covered === null ? null : Math.min(covered, windowMinutes[window]);
      return {
        value: round(peakValue, decimals),
        coveredMinutes,
        complete: peakValue === null || coveredMinutes === null
          ? null
          : coveredMinutes >= windowMinutes[window] - allowedMissingMinutes,
      };
    };

    const cpuRate = (matchers = "") => `sum(rate(${selector("node_cpu_seconds_total", matchers)}[5m]))`;
    const cpuTotal = cpuRate();
    const cpuBusy = `100 * (1 - ${cpuRate(",mode=~\"idle|iowait\"")} / ${cpuTotal})`;
    const memTotal = selector("node_memory_MemTotal_bytes");
    const memAvailable = selector("node_memory_MemAvailable_bytes");
    const connectionCount = selector("connection_stats_connection_count");
    const clientsWaiting = `sum(${selector("pgbouncer_pools_client_waiting_connections")})`;

    const [
      metricsTime, databaseStatus, poolerStatus,
      cores, busyPercent, iowaitPercent, stealPercent, load1, load5, load15,
      memoryTotal, memoryAvailable, swapTotal, swapFree,
      sizeSamples, availableSamples, databaseSize,
      connectionSamples, max, supavisorSamples, pgbouncerClientsWaiting,
      peakCpuBusy, peakMemoryUsed, peakConnections, peakClientsWaiting,
    ] = await Promise.all([
      // An instant query returns nothing after 5 minutes without data, so read the last sample in the window.
      value("metricsAt", `last_over_time(${selector("node_time_seconds")}[${window}])`),
      value("databaseUp", selector("pg_up")),
      value("poolerUp", selector("pgbouncer_up")),
      value("cpu.cores", `count(count by (cpu) (${selector("node_cpu_seconds_total")}))`),
      value("cpu.busyPercent", cpuBusy),
      value("cpu.iowaitPercent", `100 * ${cpuRate(",mode=\"iowait\"")} / ${cpuTotal}`),
      value("cpu.stealPercent", `100 * ${cpuRate(",mode=\"steal\"")} / ${cpuTotal}`),
      value("cpu.load1", selector("node_load1")),
      value("cpu.load5", selector("node_load5")),
      value("cpu.load15", selector("node_load15")),
      value("memory.totalMiB", memTotal),
      value("memory.availableMiB", memAvailable),
      value("memory.swapTotalMiB", selector("node_memory_SwapTotal_bytes")),
      value("memory.swapUsedMiB", selector("node_memory_SwapFree_bytes")),
      query("disks", selector("node_filesystem_size_bytes")),
      query("disks", selector("node_filesystem_avail_bytes")),
      value("databaseSizeMiB", selector("pg_database_size_bytes", ",datname=\"postgres\"")),
      query("connections.current, connections.byUser", `sum by (username) (${connectionCount})`),
      value("connections.max", selector("max_connections_connection_count")),
      query("pooler.supavisorClients", `sum by (user, mode) (${selector("supavisor_connections_active")})`),
      value("pooler.pgbouncerClientsWaiting", clientsWaiting),
      peak("peaks.cpuBusyPercent", cpuBusy, 1, [samples("min", selector("node_cpu_seconds_total"))]),
      peak("peaks.memoryUsedPercent", `100 * (1 - ${memAvailable} / ${memTotal})`, 1, [samples("max", memAvailable), samples("max", memTotal)]),
      peak("peaks.connections", `sum(${connectionCount})`, 0, [samples("max", connectionCount)]),
      peak("peaks.pgbouncerClientsWaiting", clientsWaiting, 0, [samples("max", selector("pgbouncer_pools_client_waiting_connections"))]),
    ]);
    if (failedCount === queryCount) throw new Error(firstFailure);

    const diskSizes = byMountpoint(sizeSamples);
    const diskAvailable = byMountpoint(availableSamples);
    const mountpoints = [...new Set([...diskSizes.keys(), ...diskAvailable.keys()])].sort();
    const current = connectionSamples.length === 0 ? null : connectionSamples.reduce<number | null>(
      (total, { value }) => total === null || value === null ? null : total + value,
      0,
    );

    const metricsFresh = metricsTime !== null && Date.now() - metricsTime * 1000 <= maxDataAgeMinutes * 60_000;
    const currentMetrics = !metricsFresh ? {
      databaseUp: null,
      poolerUp: null,
      cpu: null,
      memory: null,
      disks: null,
      databaseSizeMiB: null,
      connections: null,
      pooler: null,
    } : {
      databaseUp: isUp(databaseStatus),
      poolerUp: isUp(poolerStatus),
      cpu: {
        cores,
        busyPercent: round(busyPercent, 1),
        iowaitPercent: round(iowaitPercent, 1),
        stealPercent: round(stealPercent, 1),
        load1: round(load1, 2),
        load5: round(load5, 2),
        load15: round(load15, 2),
      },
      memory: {
        totalMiB: round(memoryTotal, 0, bytesPerMiB),
        availableMiB: round(memoryAvailable, 0, bytesPerMiB),
        usedPercent: percent(subtract(memoryTotal, memoryAvailable), memoryTotal),
        swapTotalMiB: round(swapTotal, 0, bytesPerMiB),
        swapUsedMiB: round(subtract(swapTotal, swapFree), 0, bytesPerMiB),
      },
      disks: mountpoints.map((mountpoint) => {
        const size = diskSizes.get(mountpoint) ?? null;
        const available = diskAvailable.get(mountpoint) ?? null;
        return {
          mountpoint,
          sizeGiB: round(size, 2, bytesPerGiB),
          availableGiB: round(available, 2, bytesPerGiB),
          usedPercent: percent(subtract(size, available), size),
        };
      }),
      databaseSizeMiB: round(databaseSize, 1, bytesPerMiB),
      connections: {
        current,
        max,
        usedPercent: percent(current, max),
        byUser: connectionSamples.flatMap(({ metric: { username }, value: count }) =>
          username === undefined ? [] : [{ user: username, count }],
        ).sort((a, b) => (b.count ?? -Infinity) - (a.count ?? -Infinity) || a.user.localeCompare(b.user)),
      },
      pooler: {
        supavisorClients: supavisorSamples.flatMap(({ metric: { user, mode }, value: count }) =>
          user === undefined || mode === undefined ? [] : [{ user, mode, count }],
        ),
        pgbouncerClientsWaiting,
      },
    };

    return {
      metricsAt: metricsTime === null ? null : new Date(metricsTime * 1000).toJSON(),
      metricsFresh,
      ...currentMetrics,
      peaks: {
        window,
        windowMinutes: windowMinutes[window],
        cpuBusyPercent: peakCpuBusy,
        memoryUsedPercent: peakMemoryUsed,
        connections: peakConnections,
        pgbouncerClientsWaiting: peakClientsWaiting,
      },
      ...(errors.length > 0 && { errors }),
    };
  },
});
