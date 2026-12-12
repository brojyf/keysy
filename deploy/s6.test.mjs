// Run on Linux with the s6 package from deploy/Dockerfile.
import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import { cp, mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

test("keeps restarting the api while it exits during startup", async () => {
  const directory = await mkdtemp(join(tmpdir(), "s6-test-"));
  const attemptsFile = join(directory, "attempts");
  const failingApi = join(directory, "failing-api");
  await writeFile(failingApi, `#!/bin/sh\necho attempt >> ${attemptsFile}\nexit 1\n`, { mode: 0o755 });

  const serviceDirectory = join(directory, "api");
  await mkdir(serviceDirectory);
  const run = await readFile(new URL("s6/api/run", import.meta.url), "utf8");
  await writeFile(join(serviceDirectory, "run"), run.replace("/usr/local/bin/keysy-api", failingApi), { mode: 0o755 });

  const supervise = spawn("s6-supervise", [serviceDirectory], { stdio: "ignore" });
  try {
    // s6 waits one second between restarts. Five attempts prove it does not give up after the first few.
    const deadline = Date.now() + 20_000;
    let attempts = 0;
    while (attempts < 5 && Date.now() < deadline) {
      await new Promise((resolve) => setTimeout(resolve, 500));
      attempts = (await readFile(attemptsFile, "utf8").catch(() => "")).split("\n").length - 1;
    }
    assert.ok(attempts >= 5, `expected at least 5 attempts, got ${attempts}`);
  } finally {
    supervise.kill("SIGKILL");
    await rm(directory, { recursive: true, force: true });
  }
});

// audit has no public route, so only processes in this machine may reach its port.
test("starts audit on loopback only", async () => {
  const script = (await readFile(new URL("s6/audit/run", import.meta.url), "utf8")).replace("exec /usr/local/bin/keysy-audit", 'printf %s "$HOST"');
  assert.equal(execFileSync("sh", ["-c", script], { encoding: "utf8", env: { PATH: process.env.PATH } }), "127.0.0.1");
});

// nginx forwards /health/kms to kms on port 8083.
test("starts kms on loopback port 8083", async () => {
  const script = (await readFile(new URL("s6/kms/run", import.meta.url), "utf8")).replace("exec /usr/local/bin/keysy-kms", 'printf %s "$HOST:$PORT"');
  assert.equal(execFileSync("sh", ["-c", script], { encoding: "utf8", env: { PATH: process.env.PATH, PORT: "9999" } }), "127.0.0.1:8083");
});

test("stops kms after api and the collector after api, auth, notify, audit, and kms flush telemetry, even when nginx hangs", { timeout: 20_000 }, async () => {
  const directory = await mkdtemp(join(tmpdir(), "s6-test-"));
  const scanDirectory = join(directory, "s6");
  const collectorUp = join(directory, "collector-up");
  const flushLog = join(directory, "flushes");
  const apiDown = join(directory, "api-down");
  await cp(new URL("s6", import.meta.url), scanDirectory, { recursive: true });

  const fakeCollector = join(directory, "otelcol");
  await writeFile(fakeCollector, `#!/bin/sh\ntouch ${collectorUp}\ntrap 'rm ${collectorUp}; exit 0' TERM\nwhile :; do sleep 0.1; done\n`, { mode: 0o755 });
  // Like api, auth, notify, audit, and kms, the fake stops serving first and sends buffered telemetry after.
  // kms records whether api was already down when kms was told to stop.
  const fakeService = (name) => `#!/bin/sh
trap '${name === "kms" ? `test -e ${apiDown} && echo kms-after-api >> ${flushLog} || echo kms-before-api >> ${flushLog}; ` : ""}sleep 0.5; test -e ${collectorUp} && echo ${name}-flushed >> ${flushLog} || echo ${name}-lost >> ${flushLog}; ${name === "api" ? `touch ${apiDown}; ` : ""}exit 0' TERM
while :; do sleep 0.1; done
`;
  const replaceRun = async (service, from, to) => {
    const runFile = join(scanDirectory, service, "run");
    await writeFile(runFile, (await readFile(runFile, "utf8")).replace(from, to), { mode: 0o755 });
  };
  await replaceRun("otelcol", "/usr/local/bin/otelcol", fakeCollector);
  for (const [service, binary] of [["api", "/usr/local/bin/keysy-api"], ["auth", "/usr/local/bin/keysy-auth"], ["notify", "/usr/local/bin/keysy-notify"], ["audit", "/usr/local/bin/keysy-audit"], ["kms", "/usr/local/bin/keysy-kms"]]) {
    const fake = join(directory, service);
    await writeFile(fake, fakeService(service), { mode: 0o755 });
    await replaceRun(service, binary, fake);
  }
  await writeFile(join(scanDirectory, "nginx/run"), "#!/bin/sh\ntrap '' TERM\nwhile :; do sleep 0.1; done\n", { mode: 0o755 });

  // The image's CMD; Fly's init sends it SIGTERM on stop.
  const svscan = spawn("s6-svscan", [scanDirectory], { stdio: "ignore" });
  const exited = new Promise((resolve) => svscan.once("exit", resolve));
  const collectorRunning = () => readFile(collectorUp).then(() => true, () => false);
  try {
    let deadline = Date.now() + 10_000;
    while (!(await collectorRunning()) && Date.now() < deadline) {
      await new Promise((resolve) => setTimeout(resolve, 100));
    }
    await new Promise((resolve) => setTimeout(resolve, 500));

    svscan.kill("SIGTERM");
    // Fly sends SIGKILL 15 seconds after SIGTERM; the collector needs part of that to export.
    deadline = Date.now() + 12_000;
    while ((await collectorRunning()) && Date.now() < deadline) {
      await new Promise((resolve) => setTimeout(resolve, 100));
    }
    assert.equal(await collectorRunning(), false, "the collector did not stop within the shutdown window");
    const flushes = (await readFile(flushLog, "utf8")).trim().split("\n").sort();
    assert.deepEqual(flushes, ["api-flushed", "audit-flushed", "auth-flushed", "kms-after-api", "kms-flushed", "notify-flushed"]);
  } finally {
    execFileSync("s6-svc", ["-k", join(scanDirectory, "nginx")]);
    svscan.kill("SIGKILL");
    await rm(directory, { recursive: true, force: true });
  }
});
