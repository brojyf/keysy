import { defineTool } from "eve/tools";
import { z } from "zod";
import { aivenCa } from "../lib/aiven_ca";

// Aiven Kafka service keysy-kafka, SASL listener. The host and user are not secrets.
const broker = "keysy-kafka-keysy.i.aivencloud.com:11980";
const username = "keysy-bot";
const consumers = [
  { group: "notify", topic: "keysy.email" },
  { group: "audit", topic: "keysy.audit" },
];

export default defineTool({
  description: `Get the consumer lag of keysy-notify and keysy-audit on Kafka.
keysy-api writes one record to keysy.email for each email. keysy-notify reads the records and sends the emails through Resend.
keysy-api writes one record to keysy.audit for each audit event through its outbox. keysy-audit reads the records and stores them in the audit database.
Use it to answer whether email requests or audit events are stuck.

Output:
- checkedAt: the UTC time of the check.
- consumers: one entry for each consumer, with group and topic.
- partitions: one entry for every partition of the topic, from the topic metadata. For each partition, earliestOffset (the first record Kafka still keeps; older records were deleted), committedOffset (the next record the consumer will read; null if it never committed), endOffset (the offset after the last record), and lag (records the consumer has not read yet, counted from earliestOffset when committedOffset is null or below it, because the consumer then starts at earliestOffset).
- totalLag: the sum of lag over all partitions for the consumer.

How to read it:
- totalLag 0 for notify means keysy-notify read every email request. It does not prove that Resend delivered the emails.
- totalLag 0 for audit means keysy-audit read every audit event.
- A lag above 0 that stays or grows on later checks means the consumer is down or stuck. Check keysy-notify or keysy-audit logs with query_grafana_logs and the machine with query_fly_logs.
- A lag above 0 right after a burst is normal for a short time.`,
  inputSchema: z.object({}),
  label: { start: () => "Query Kafka lag" },
  async execute() {
    const password = process.env.KAFKA_PASSWORD;
    if (!password) throw new Error("KAFKA_PASSWORD is not set");

    const { Admin, ListOffsetTimestamps } = await import("@platformatic/kafka");
    const admin = new Admin({
      clientId: "keysy-bot",
      bootstrapBrokers: [broker],
      tls: { ca: aivenCa },
      sasl: { mechanism: "SCRAM-SHA-512", username, password },
      timeout: 10_000,
    });
    try {
      const results = [];
      for (const { group, topic } of consumers) {
        const metadata = await admin.metadata({ topics: [topic] });
        const partitionCount = metadata.topics.get(topic)?.partitionsCount ?? 0;
        const partitionIndexes = Array.from({ length: partitionCount }, (_, i) => i);

        const readOffsets = async (timestamp: bigint) => {
          const offsets = await admin.listOffsets({
            topics: [{ name: topic, partitions: partitionIndexes.map((partitionIndex) => ({ partitionIndex, timestamp })) }],
          });
          return new Map(offsets.find((t) => t.name === topic)?.partitions.map((p) => [p.partitionIndex, p.offset]) ?? []);
        };

        // Commits before end offsets: the end offset only grows, so it is never below a commit read before it.
        const earliestOffsets = await readOffsets(ListOffsetTimestamps.EARLIEST);
        const commits = await admin.listConsumerGroupOffsets({ groups: [group] });
        const endOffsets = await readOffsets(ListOffsetTimestamps.LATEST);

        const committedOffsets = new Map(
          commits
            .find((g) => g.groupId === group)
            ?.topics.find((t) => t.name === topic)
            ?.partitions.filter((p) => p.committedOffset >= 0n)
            .map((p) => [p.partitionIndex, p.committedOffset]) ?? [],
        );

        const partitions = partitionIndexes.map((partition) => {
          const earliestOffset = earliestOffsets.get(partition) ?? 0n;
          const endOffset = endOffsets.get(partition) ?? 0n;
          const committedOffset = committedOffsets.get(partition);
          // The consumer starts at the earliest offset when it has no commit or its commit was deleted.
          const nextOffset =
            committedOffset === undefined || committedOffset < earliestOffset ? earliestOffset : committedOffset;
          return {
            partition,
            earliestOffset: Number(earliestOffset),
            committedOffset: committedOffset === undefined ? null : Number(committedOffset),
            endOffset: Number(endOffset),
            lag: Number(endOffset - nextOffset),
          };
        });
        results.push({
          group,
          topic,
          partitions,
          totalLag: partitions.reduce((sum, p) => sum + p.lag, 0),
        });
      }
      return { checkedAt: new Date().toISOString(), consumers: results };
    } finally {
      await admin.close();
    }
  },
});
