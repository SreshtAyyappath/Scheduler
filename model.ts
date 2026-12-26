import { DateTime as D } from "luxon";
export const palette = [
  "#E6E3DB",
  "#91AFC5",
  "#A3B69A",
  "#D5BE85",
  "#C99A9D",
  "#B1A2C7",
  "#C49A80",
  "#92989E",
  "#91BDB1",
];
export const names = [
  "Chalk",
  "Dusty blue",
  "Sage",
  "Ochre",
  "Rose",
  "Lavender",
  "Terracotta",
  "Slate",
  "Mint",
];
import type { Item, State, Preferences as Prefs } from "./contract.generated";
export type {
  Item,
  Preferences as Prefs,
  Task,
  State,
} from "./contract.generated";
export function fresh(t: D, n = 60): Item {
  return {
    ID: crypto.randomUUID() as string,
    Source: "",
    Title: "",
    Notes: "",
    Kind: "event",
    Category: "",
    Zone: t.zoneName!,
    Repeat: "",
    Until: "",
    Status: "",
    Task: "",
    Goal: "",
    From: "",
    To: "",
    Preferred: "",
    Deadline: "",
    Except: [] as string[],
    Start: +t,
    End: +t.plus({ minutes: n }),
    Color: 1,
    Priority: 3,
    Min: Math.min(n, 15),
    Minutes: n,
    Actual: 0,
    Frequency: 1,
    Protected: false,
    Flexible: true,
    Split: false,
    AllDay: false,
    Paused: false,
    Work: false,
  };
}
export const dt = (ms: number, zone: string) => D.fromMillis(ms, { zone });
export const iso = (t: D) => t.toISODate()!;
export const range = (n: number) => Array.from({ length: n }, (_, i) => i);
export const first = (t: D, p: Prefs) =>
  t.startOf("day").minus({ days: (t.weekday + 7 - p.First) % 7 });
export function occurrences(items: Item[], d: D, end = d.plus({ days: 1 })) {
  const lo = +d,
    hi = +end;
  return items
    .flatMap((x) => {
      if (x.Kind != "event" || x.Start >= hi) return [];
      if (!x.Repeat) return x.End > lo ? [x] : [];
      const start = dt(x.Start, x.Zone),
        finish = dt(x.End, x.Zone);
      let i = Math.max(0, Math.floor((+d - x.End) / 86400000) - 2),
        result: Item[] = [];
      for (; ; i++) {
        const t = start.plus({ days: i });
        if (t >= end || (x.Until && iso(t) > x.Until)) break;
        if (
          (x.Repeat == "weekly" && i % 7) ||
          (x.Repeat == "weekdays" && t.weekday > 5) ||
          x.Except?.includes(iso(t))
        )
          continue;
        let stop = +finish.plus({ days: i });
        if (stop <= +t) stop = +t + x.End - x.Start;
        if (stop > +d) result.push({ ...x, Start: +t, End: stop });
      }
      return result;
    })
    .sort((a, b) => a.Start - b.Start || b.End - a.End);
}
export function lanes(items: Item[]) {
  const result: { x: Item; lane: number; total: number }[] = [];
  let ends: number[] = [],
    base = 0;
  for (const x of items) {
    if (ends.every((n) => n <= x.Start)) {
      for (let i = base; i < result.length; i++) result[i].total = ends.length;
      base = result.length;
      ends = [];
    }
    let lane = ends.findIndex((n) => n <= x.Start);
    if (lane < 0) lane = ends.length;
    ends[lane] = x.End;
    result.push({ x, lane, total: ends.length });
  }
  for (let i = base; i < result.length; i++) result[i].total = ends.length;
  return result;
}
// Reuse one receipt key only for an ambiguous transport failure. Paid calls,
// external mutations and credential operations are never replayed by the UI.
const retryable = new Set([
  "put",
  "occurrence",
  "delete",
  "prefs",
  "undo",
  "accept",
  "discard",
  "adjust",
]);
export class RequestError extends Error {
  constructor(
    message: string,
    readonly requestId?: string,
    readonly provider?: Record<string, string>,
    readonly code?: string,
  ) {
    super(message);
  }
}
export class ConnectionError extends Error {}
async function calendarStream(
  response: Response,
  account: string,
  update: (state: State) => void,
): Promise<State> {
  const reader = response.body!.getReader(),
    decoder = new TextDecoder();
  let buffer = "",
    latest: State | undefined;
  try {
    for (;;) {
      const { value, done } = await reader.read();
      if (done) throw new ConnectionError("Incomplete calendar response");
      buffer += decoder.decode(value, { stream: true });
      let split: number;
      while ((split = buffer.indexOf("\n\n")) >= 0) {
        const frame = buffer.slice(0, split);
        buffer = buffer.slice(split + 2);
        const [kind, line] = frame.split("\n");
        const payload = JSON.parse(line.slice(6));
        if (payload.state && payload.state.User !== account)
          throw new Error("Account changed");
        if (kind.startsWith("event: calendar.")) {
          if (latest && payload.state.Version <= latest.Version) continue;
          latest = payload.state as State;
          const received = performance.now();
          update(latest);
          if (typeof performance.measure === "function") {
            performance.measure("calendar.delivery", {
              start: Math.max(
                0,
                received - Math.max(0, Date.now() - payload.sent),
              ),
              end: received,
            });
            requestAnimationFrame(() =>
              performance.measure("calendar.nextFrame", { start: received }),
            );
          }
        } else if (kind === "event: assistant.completed") {
          if (payload.state) return payload.state;
          if (latest && latest.Version === payload.revision)
            return { ...latest, Messages: payload.messages };
          throw new ConnectionError("Missed calendar revision");
        }
      }
    }
  } finally {
    reader.releaseLock();
  }
}

export async function api(
  op: string,
  body: object = {},
  cancel?: AbortSignal,
  update?: (state: State) => void,
): Promise<any> {
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
    "X-Scheduler": "1",
  };
  if (update) headers.Accept = "text/event-stream";
  const safe = retryable.has(op);
  if (safe) headers["Idempotency-Key"] = crypto.randomUUID();
  const timeout = AbortSignal.timeout(85000);
  const signal = cancel ? AbortSignal.any([timeout, cancel]) : timeout;
  const request = () =>
    fetch("/api/" + op, {
      method: "POST",
      cache: "no-store",
      headers,
      body: JSON.stringify(body),
      signal,
    });
  let response: Response;
  try {
    response = await request().catch((err) => {
      if (safe && !signal.aborted && navigator.onLine) return request();
      throw err;
    });
  } catch {
    throw new ConnectionError(
      op === "login" || op === "read"
        ? "Couldn’t reach Scheduler. Check your connection and make sure the server is running."
        : "Connection lost. Check the calendar before retrying.",
    );
  }
  if (
    update &&
    response.ok &&
    response.headers.get("Content-Type")?.includes("text/event-stream")
  ) {
    const { Account, Version } = body as { Account: string; Version: number };
    try {
      return await calendarStream(response, Account, update);
    } catch {
      const current: State = await api("read", { Account });
      if (current.User === Account && current.Version > Version) {
        update(current);
        return current;
      }
      throw new ConnectionError(
        "The calendar response was interrupted. Check your schedule before retrying.",
      );
    }
  }
  const data = await response.json().catch(() => null);
  if (!response.ok || !data)
    throw new RequestError(
      data?.error ||
        "Scheduler couldn’t complete the request. Check your connection and try again.",
      data?.request_id,
      data?.provider,
      data?.code,
    );
  return data;
}
