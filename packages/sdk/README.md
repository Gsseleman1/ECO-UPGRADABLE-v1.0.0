# @popdeploy/sdk

Zero-dependency TypeScript/JavaScript SDK for **PopDeploy BaaS** — End-User Auth, Auto-Generated Postgres REST API, Visual Row-Level Security (RLS), and Realtime Change Streams.

## Quickstart

```ts
import { createClient } from "@popdeploy/sdk";

const popdeploy = createClient(
  "https://api.popdeploy.dev/api/v1/baas/proj_YOUR_PROJECT_ID",
  "pk_live_YOUR_ANON_KEY"
);

// 1. End-User Authentication
await popdeploy.auth.signUp({ email: "ada@example.com", password: "secret123", name: "Ada" });
const { data: user } = await popdeploy.auth.getUser();

// 2. Auto-Generated REST API (with RLS enforcement)
await popdeploy.from("orders").insert({ item: "Pro Plan", total: 25000, status: "paid" });
const { data: orders } = await popdeploy
  .from("orders")
  .select("id,item,total,status")
  .eq("status", "paid")
  .order("created_at", { ascending: false })
  .limit(20);

// 3. Realtime Postgres Changes (SSE)
const sub = popdeploy
  .channel("orders")
  .on("postgres_changes", (event) => {
    console.log(event.event_type, event.record);
  })
  .subscribe();
```
