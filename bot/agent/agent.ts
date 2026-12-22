import { google } from "@ai-sdk/google";
import { defineAgent } from "eve";

export default defineAgent({
  model: google("gemini-helium"),
  reasoning: "high",
  defaultTools: false,
  build: { externalDependencies: ["@platformatic/kafka", "mnemonist"] },
});
