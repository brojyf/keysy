import { afterEach, expect, mock, test } from "bun:test";
import { aivenCa } from "../agent/lib/aiven_ca";

type Committed = { partitionIndex: number; committedOffset: bigint }[];

const adminOptions: unknown[] = [];
const closed: boolean[] = [];
let committed: Record<string, Committed> = { notify: [], audit: [] };
let earliest: Record<string, bigint[]> = { "keysy.email": [0n, 0n], "keysy.audit": [0n] };
const endOffsets: Record<string, bigint[]> = { "keysy.email": [8n, 5n], "keysy.audit": [12n] };
let failGroup: string | undefined;
// Simulates notify committing between two Kafka reads.
let afterEndOffsetsRead: (() => void) | undefined;

mock.module("@platformatic/kafka", () => ({
  ListOffsetTimestamps: { LATEST: -1n, EARLIEST: -2n },
  Admin: class {
    constructor(options: unknown) {
      adminOptions.push(options);
    }
    async metadata(options: { topics: string[] }) {
      return { topics: new Map(options.topics.map((topic) => [topic, { partitionsCount: endOffsets[topic].length }])) };
    }
    async listOffsets(options: { topics: { name: string; partitions: { timestamp: bigint }[] }[] }) {
      const { name, partitions } = options.topics[0];
      const isEarliest = partitions[0].timestamp === -2n;
      if (!isEarliest && name === "keysy.email") afterEndOffsetsRead?.();
      const offsets = isEarliest ? earliest[name] : endOffsets[name];
      return [{ name, partitions: offsets.map((offset, partitionIndex) => ({ partitionIndex, offset })) }];
    }
    async listConsumerGroupOffsets(options: { groups: string[] }) {
      const groupId = options.groups[0];
      if (groupId === failGroup) throw new Error("Kafka call failed");
      const name = groupId === "notify" ? "keysy.email" : "keysy.audit";
      await Promise.resolve();
      return [{ groupId, topics: [{ name, partitions: committed[groupId] }] }];
    }
    async close() {
      closed.push(true);
    }
  },
}));

const { default: queryKafkaLag } = await import("../agent/tools/query_kafka_lag");
const execute = queryKafkaLag.execute as (input: object) => Promise<unknown>;

afterEach(() => {
  adminOptions.length = 0;
  closed.length = 0;
  committed = { notify: [], audit: [] };
  earliest = { "keysy.email": [0n, 0n], "keysy.audit": [0n] };
  failGroup = undefined;
  afterEndOffsetsRead = undefined;
  delete process.env.KAFKA_PASSWORD;
});

test("returns the lag of both consumers over SASL and the Aiven CA, and closes the client", async () => {
  process.env.KAFKA_PASSWORD = "kafka_password";
  committed.notify = [
    { partitionIndex: 0, committedOffset: 8n },
    { partitionIndex: 1, committedOffset: 2n },
  ];
  committed.audit = [{ partitionIndex: 0, committedOffset: 10n }];

  const output = await execute({});

  expect(adminOptions).toEqual([
    {
      clientId: "keysy-bot",
      bootstrapBrokers: ["keysy-kafka-keysy.i.aivencloud.com:11980"],
      tls: { ca: aivenCa },
      sasl: { mechanism: "SCRAM-SHA-512", username: "keysy-bot", password: "kafka_password" },
      timeout: 10_000,
    },
  ]);
  expect(output).toMatchObject({
    consumers: [
      {
        group: "notify", topic: "keysy.email",
        partitions: [
          { partition: 0, earliestOffset: 0, committedOffset: 8, endOffset: 8, lag: 0 },
          { partition: 1, earliestOffset: 0, committedOffset: 2, endOffset: 5, lag: 3 },
        ],
        totalLag: 3,
      },
      {
        group: "audit", topic: "keysy.audit",
        partitions: [{ partition: 0, earliestOffset: 0, committedOffset: 10, endOffset: 12, lag: 2 }],
        totalLag: 2,
      },
    ],
  });
  expect((output as { checkedAt: string }).checkedAt).toMatch(/^\d{4}-\d{2}-\d{2}T.*Z$/);
  expect(closed).toEqual([true]);
});

test("reports a null committed offset when notify never committed on a partition", async () => {
  process.env.KAFKA_PASSWORD = "kafka_password";
  committed.notify = [{ partitionIndex: 0, committedOffset: -1n }];

  const output = await execute({}) as { consumers: unknown[] };

  expect(output.consumers[0]).toMatchObject({
    partitions: [
      { partition: 0, committedOffset: null, endOffset: 8, lag: 8 },
      { partition: 1, committedOffset: null, endOffset: 5, lag: 5 },
    ],
    totalLag: 13,
  });
});

test("reads the committed offsets before the end offsets so a commit between reads cannot give a negative lag", async () => {
  process.env.KAFKA_PASSWORD = "kafka_password";
  committed.notify = [
    { partitionIndex: 0, committedOffset: 8n },
    { partitionIndex: 1, committedOffset: 2n },
  ];
  afterEndOffsetsRead = () => {
    committed.notify = [
      { partitionIndex: 0, committedOffset: 10n },
      { partitionIndex: 1, committedOffset: 2n },
    ];
  };

  const output = await execute({}) as { consumers: unknown[] };

  expect(output.consumers[0]).toMatchObject({
    partitions: [
      { partition: 0, committedOffset: 8, endOffset: 8, lag: 0 },
      { partition: 1, committedOffset: 2, endOffset: 5, lag: 3 },
    ],
    totalLag: 3,
  });
});

test("counts the lag from the earliest offset when records before it were deleted", async () => {
  process.env.KAFKA_PASSWORD = "kafka_password";
  committed.notify = [
    { partitionIndex: 0, committedOffset: -1n },
    { partitionIndex: 1, committedOffset: 1n },
  ];
  earliest["keysy.email"] = [3n, 4n];

  const output = await execute({}) as { consumers: unknown[] };

  expect(output.consumers[0]).toMatchObject({
    partitions: [
      { partition: 0, earliestOffset: 3, committedOffset: null, endOffset: 8, lag: 5 },
      { partition: 1, earliestOffset: 4, committedOffset: 1, endOffset: 5, lag: 1 },
    ],
    totalLag: 6,
  });
});

test("keeps the notify lag and reports the audit error when only the audit query fails", async () => {
  process.env.KAFKA_PASSWORD = "kafka_password";
  committed.notify = [
    { partitionIndex: 0, committedOffset: 8n },
    { partitionIndex: 1, committedOffset: 2n },
  ];
  failGroup = "audit";

  const output = await execute({}) as { consumers: unknown[] };

  expect(output.consumers).toEqual([
    expect.objectContaining({ group: "notify", topic: "keysy.email", totalLag: 3 }),
    { group: "audit", topic: "keysy.audit", error: "Kafka call failed" },
  ]);
  expect(adminOptions).toHaveLength(1);
  expect(closed).toEqual([true]);
});

test("fails without KAFKA_PASSWORD", async () => {
  await expect(execute({})).rejects.toThrow("KAFKA_PASSWORD is not set");
});
