import { google } from "@ai-sdk/google";
import { defineAgent } from "eve";

export default defineAgent({
  model: google("gemini-helium"),
  reasoning: "high",
  defaultTools: false,
  // @platformatic/kafka loads mnemonist with a runtime require(), which the file tracer misses, so ship both unbundled.
  build: { externalDependencies: ["@platformatic/kafka", "mnemonist"] },
});
