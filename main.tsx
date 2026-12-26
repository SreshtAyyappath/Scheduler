import { useMemo, useState, useEffect, useRef } from "react";
import { flushSync } from "react-dom";
import { createRoot } from "react-dom/client";
import { motion, MotionConfig } from "motion/react";
import { DateTime as D } from "luxon";
import {
  ArrowUp,
  ChevronLeft,
  ChevronRight,
  Plus,
  Menu,
  Settings2,
  Undo2,
  RefreshCw,
  Target,
  ListChecks,
  LogOut,
  Sparkles,
  X,
  PanelLeft,
} from "lucide-react";
import {
  api,
  ConnectionError,
  RequestError,
  fresh,
  iso,
  dt,
  occurrences,
  palette,
  type Item,
  type State,
  type Task,
} from "./model";
import { Calendar, Mini } from "./calendar";
import { Editor, Settings, type Run } from "./forms";
import "./style.css";
import { Assistant } from "./Assistant";
const invitation =
  new URLSearchParams(location.hash.slice(1)).get("invite") || "";
const brand = (
  <div className="brand">
    <img src="/192.png" /> Scheduler
  </div>
);
function messageFor(error: unknown) {
  if (!(error instanceof RequestError) || !error.requestId)
    return error instanceof Error ? error.message : "Please try again.";
  const rejected = error.code === "invalid_timetable";
  return (
    <div>
      {rejected
        ? "Your calendar is unchanged. Check the details or try again."
        : error.message}
      <details className="technical">
        <summary>Technical details</summary>Request ID ·{" "}
        <code>{error.requestId}</code>
        {rejected && <div>{error.message}</div>}
        {Object.entries(error.provider ?? {}).map(([field, value]) => (
          <div key={field}>
            {field} · <code>{value}</code>
          </div>
        ))}
      </details>
    </div>
  );
}
function App() {
  const [state, set] = useState<State>(),
    [offline, disconnected] = useState(false),
    [checking, check] = useState(false),
    [ready, init] = useState(false),
    [err, warn] = useState<React.ReactNode>("");
  function report(error: unknown) {
    disconnected(error instanceof ConnectionError);
    warn(messageFor(error));
  }
  async function load() {
    check(true);
    warn("");
    disconnected(false);
    try {
      set(await api("read"));
    } catch (e) {
      if ((e as Error).message != "Sign in required") report(e);
    } finally {
      check(false);
      init(true);
    }
  }
  useEffect(() => {
    load();
  }, []);
  if (state) return <Home initial={state} />;
  if (!ready) return null;
  return (
    <main className="auth">
      <form
        onSubmit={async (e) => {
          e.preventDefault();
          check(true);
          warn("");
          try {
            await api("login", {
              ...Object.fromEntries(new FormData(e.currentTarget)),
              Invite: invitation,
              Zone: D.local().zoneName,
            });
            history.replaceState({}, "", "/");
            await load();
          } catch (e) {
            check(false);
            report(e);
          }
        }}
      >
        {brand}
        <h1>{invitation ? "Create account" : "Sign in"}</h1>
        <label>
          Username
          <input name="Username" autoComplete="username" required />
        </label>
        <label>
          Password
          <input
            name="Password"
            type="password"
            autoComplete={invitation ? "new-password" : "current-password"}
            placeholder="12 characters minimum"
            minLength={12}
            required
          />
        </label>
        {err && <div role="alert">{err}</div>}
        {offline ? (
          <button type="button" className="primary" onClick={load}>
            Retry connection
          </button>
        ) : (
          <button disabled={checking} className="primary">
            {invitation ? "Accept invitation" : "Continue"}
            <ArrowUp />
          </button>
        )}
      </form>
    </main>
  );
}
function Home({ initial }: { initial: State }) {
  const [s, set] = useState(initial),
    [tick, clock] = useState(Date.now()),
    [date, setDate] = useState(initial.Draft?.Day || ""),
    [navigation, navigate] = useState(0),
    [view, show] = useState("Day"),
    [panel, pane] = useState(""),
    [item, write] = useState<Item>(),
    [occ, instance] = useState<Item>(),
    [tasks, list] = useState<Task[]>([]),
    [busy, wait] = useState(false),
    [error, warn] = useState<React.ReactNode>(""),
    [network, online] = useState(navigator.onLine),
    [chat, talk] = useState(false),
    [goalText, describe] = useState(""),
    [answer, reply] = useState(""),
    [prompt, type] = useState(""),
    [local, mode] = useState(!s.AI),
    [mobile, small] = useState(innerWidth < 760),
    [side, toggle] = useState(innerWidth >= 1000),
    [sync, problem] = useState<React.ReactNode>("");
  const [optimistic, pending] = useState<Item | null>(null);
  const p = s.Data.Prefs,
    items = s.Data.Items,
    r = s.Draft,
    now = dt(tick, p.Zone);
  const actionable =
    !!r &&
    !r.Question &&
    !r.Blocked?.length &&
    !!(
      r.SkipGoals?.length ||
      r.Changes?.length ||
      r.Remove?.length ||
      r.Deferred?.length ||
      r.Ideas?.some((v) => v.Item.Kind !== "activity")
    );
  const selected = date || iso(now);
  const day = useMemo(
    () => D.fromISO(selected, { zone: p.Zone }).startOf("day"),
    [selected, p.Zone],
  );
  const { plans, ids, visible } = useMemo(() => {
    const plans = [
        ...(r?.Changes || []),
        ...(r?.Ideas || [])
          .map((v) => v.Item)
          .filter((v) => v.Kind === "event"),
      ],
      ids = plans.map((x) => x.ID);
    const hidden = new Set([
      ...ids,
      ...(r?.Remove || []),
      ...(r?.Deferred || []),
    ]);
    return {
      plans,
      ids,
      visible: [
        ...items
          .filter((x) => !hidden.has(x.ID))
          .map((x) => (x.ID === optimistic?.ID ? optimistic : x)),
        ...plans,
      ],
    };
  }, [items, r, optimistic]);
  const today = useMemo(() => occurrences(visible, day), [visible, day]);
  const goals = useMemo(() => items.filter((v) => v.Kind == "goal"), [items]);
  const active = useMemo(() => tasks.filter((t) => !t.completed_at), [tasks]);
  const [drawer, draw] = useState(false);
  const seq = useRef(0),
    lock = useRef(false),
    dialog = useRef<HTMLDialogElement>(null);
  type PendingEdit = {
    item: Item;
    occ?: Item;
    x: Item;
    single: boolean;
    version: number;
  };
  const editing = useRef<PendingEdit | undefined>(undefined);
  const [saved, stash] = useState<PendingEdit>();
  function dismissEditor() {
    if (item && editing.current) stash(editing.current);
    close();
  }
  function close() {
    editing.current = undefined;
    pane("");
    write(undefined);
    warn("");
  }
  function open(x: Item, o?: Item) {
    editing.current = undefined;
    instance(o);
    write(x);
    pane("Editor");
  }
  function go(value: string) {
    setDate(value);
    navigate((n) => n + 1);
  }
  function select(t: D) {
    go(iso(t));
    show("Day");
    if (innerWidth < 1000) toggle(false);
  }
  async function refresh() {
    const id = ++seq.current;
    try {
      const data = await api("tasks", { Account: s.User });
      if (id == seq.current) {
        list(data);
        problem("");
      }
      return true;
    } catch (e) {
      if (id == seq.current) problem(messageFor(e));
      return false;
    }
  }
  useEffect(() => {
    seq.current++;
    list([]);
    problem("");
    if (!s.Execute) return;
    refresh();
    window.addEventListener("focus", refresh);
    return () => window.removeEventListener("focus", refresh);
  }, [s.Execute, s.Version]);
  useEffect(() => {
    const timer = setInterval(() => clock(Date.now()), 15000);
    function resize() {
      small(innerWidth < 760);
      if (innerWidth < 1000) {
        draw(false);
        toggle(false);
      }
    }
    function status() {
      online(navigator.onLine);
    }
    window.addEventListener("resize", resize);
    window.addEventListener("online", status);
    window.addEventListener("offline", status);
    return () => {
      clearInterval(timer);
      window.removeEventListener("resize", resize);
      window.removeEventListener("online", status);
      window.removeEventListener("offline", status);
    };
  }, []);
  useEffect(() => {
    if (panel) dialog.current?.showModal();
    else dialog.current?.close();
  }, [panel]);
  useEffect(() => {
    function protect(e: BeforeUnloadEvent) {
      e.preventDefault();
      e.returnValue = true;
    }
    if (item || panel == "Settings" || prompt)
      window.addEventListener("beforeunload", protect);
    return () => window.removeEventListener("beforeunload", protect);
  }, [item, panel, prompt]);
  const generation = useRef<AbortController | null>(null);
  const run: Run = async (op, data = {}, dismiss = false) => {
    if (lock.current) return false;
    const started = performance.now();
    wait(true);
    lock.current = true;
    warn("");
    try {
      if (op === "chat") {
        generation.current = new AbortController();
        if (!panel) talk(true);
      }
      const result = await api(
        op,
        {
          Account: s.User,
          Version: s.Version,
          ...data,
        },
        generation.current?.signal,
        ["chat", "undo", "redo"].includes(op)
          ? (incoming) => {
              flushSync(() =>
                set((previous) =>
                  incoming.User === previous.User &&
                  incoming.Version > previous.Version
                    ? {
                        ...incoming,
                        Messages: incoming.Messages ?? previous.Messages,
                      }
                    : previous,
                ),
              );
            }
          : undefined,
      );
      if (op === "chat" && typeof performance.measure === "function")
        performance.measure("assistant.turn", { start: started });
      if (op == "logout") {
        location.replace("/");
        return true;
      }
      if (op == "complete") {
        list(result);
        refresh();
      } else {
        set((previous) =>
          result.User === previous.User && result.Version >= previous.Version
            ? result
            : previous,
        );
        if (op == "credentials" && "Service" in data && data.Service == "ai")
          mode(!result.AI);
      }
      if (op == "plan" || op == "revise") {
        if (op == "plan") {
          reply("");
          if ("GoalMode" in data && data.GoalMode) describe("");
          else type("");
        }
        go(result.Draft.Day);

        show(
          result.Draft.Ideas?.length ||
            result.Draft.Changes.some(
              (x: Item) => iso(dt(x.Start, p.Zone)) != result.Draft.Day,
            )
            ? "Week"
            : "Day",
        );
      }
      if (dismiss && (op !== "chat" || panel)) close();
      if (op === "chat") {
        type("");
        reply("");
        if ("GoalMode" in data && data.GoalMode) describe("");
        talk(true);
        if (innerWidth < 1100) toggle(false);
        if (result.Draft?.Day) go(result.Draft.Day);
      }
      if (op === "accept" && r?.Later?.length) {
        describe(r.Later.join("\n"));
        mode(r.Local);
        pane("Goals");
      }
      if (op === "discard") {
        reply("");
        if (r?.GoalMode) describe(r.Request);
        else if (r?.Request) type(r.Request);
      }
      if (
        op === "revise" ||
        (op === "adjust" && result.Draft.Ideas?.length) ||
        (op == "plan" &&
          (result.Draft.Ideas?.length ||
            result.Draft.Preferences?.length ||
            result.Draft.Question ||
            result.Draft.Remove?.length ||
            result.Draft.Warnings?.length ||
            !result.Draft.Changes.length))
      )
        pane("Preview");
      return true;
    } catch (e) {
      if (generation.current?.signal.aborted) {
        try {
          set(await api("read", { Account: s.User }));
          warn("Stopped. Check the latest calendar before retrying.");
        } catch {
          warn("Stopped. Reconnect to check the latest calendar.");
        }
        return false;
      }
      warn(messageFor(e));
      // Usage can advance even when a proposal fails validation. Do not
      // replace an open editor or its revision with a newer remote calendar.
      if (
        (op === "plan" || op === "test") &&
        s.AI &&
        e instanceof RequestError
      ) {
        try {
          const latest: State = await api("read", { Account: s.User });
          if (latest.User === s.User)
            set((previous) => ({ ...previous, Tokens: latest.Tokens }));
        } catch {
          /* Keep the original diagnostic visible. */
        }
      }
      if (op == "complete") refresh();
      return false;
    } finally {
      generation.current = null;
      wait(false);
      lock.current = false;
    }
  };
  function slot(t: D, id?: string) {
    if (r) {
      pane("Preview");
      return;
    }
    const task = active.find((v) => v.id == id);
    if (id && !task) return;
    const meta = items.find((v) => v.Kind == "task" && v.Task == id);
    const x = fresh(t, meta?.Minutes || p.Session);
    open(
      task
        ? {
            ...x,
            ...meta,
            ID: x.ID,
            Kind: "event",
            Task: task.id,
            Title: task.title,
            Flexible: true,
            Start: x.Start,
            End: x.End,
          }
        : x,
    );
  }
  function edit(x: Item) {
    if (r && !ids.includes(x.ID)) {
      pane("Preview");
      return;
    }
    open(
      r?.Ideas?.find((v) => v.Item.ID === x.ID)?.Item ??
        (r ? x : items.find((v) => v.ID == x.ID)!),
      x,
    );
  }
  function addTime() {
    return iso(day) == iso(now)
      ? now.startOf("hour").plus({ hours: 1 })
      : day.set({ hour: 9 });
  }
  function step(n: number) {
    go(
      iso(
        day.plus(
          view == "Month"
            ? { months: n }
            : { days: n * (view == "Week" ? 7 : 1) },
        ),
      ),
    );
  }
  function nav(name: string) {
    if (name == "Execute" && innerWidth >= 1000) {
      draw(!drawer);
      toggle(false);
      return;
    }
    if (name === "Goals" && !goalText && s.Continuation?.length)
      describe(s.Continuation.join("\n"));
    pane(name == "Goals" && r ? "Preview" : name);
    if (innerWidth < 1000) toggle(false);
  }
  const errorBar = (error || !network || sync) && (
    <div role="alert" className="error">
      {!network ? "Offline · reconnect to save" : error || sync}
      <button
        onClick={() => {
          warn("");
          if (sync) refresh();
        }}
      >
        {sync ? "Retry" : "×"}
      </button>
    </div>
  );
  const send = (text: string) =>
    run("chat", { Prompt: text, Day: selected, Local: local }, true);
  const taskPanel = (
    <Tasks
      {...{ s, active, tasks, items, run, refresh, open, slot, addTime, close }}
      connect={() => pane("Settings")}
      plan={() =>
        run(
          "chat",
          { Prompt: "Plan my pending tasks", Day: iso(day), Local: local },
          true,
        )
      }
    />
  );
  const tabs = (
    <nav>
      {["Day", "Week", "Month"].map((v) => (
        <button
          aria-pressed={view == v}
          className={view == v ? "active" : ""}
          key={v}
          onClick={() => show(v)}
        >
          {v}
        </button>
      ))}
    </nav>
  );
  const todayButton = (
    <button className="outline" onClick={() => go("")}>
      Today
    </button>
  );
  const add = (
    <button
      aria-label="New event"
      className="primary"
      onClick={() => slot(addTime())}
    >
      <Plus /> {mobile ? "" : "New event"}
    </button>
  );
  return (
    <div className="app">
      {drawer && innerWidth >= 1000 && (
        <aside className="drawer">
          <div className="row title">
            <h2>Execute</h2>
            <span />
            <button
              onClick={() => {
                draw(false);
                toggle(true);
              }}
            >
              <X />
            </button>
          </div>
          {taskPanel}
        </aside>
      )}
      {side && innerWidth < 1000 && (
        <div className="shade" onClick={() => toggle(false)} />
      )}
      {side && (
        <aside>
          {brand}
          <Mini {...{ day, now, p, items: visible, select }} />
          <div className="links">
            <button aria-label="Goals" onClick={() => nav("Goals")}>
              <Target />
              Goals <span />
              {goals.length || ""}
            </button>
            <button onClick={() => nav("Execute")}>
              <ListChecks />
              Execute <span />
              {active.length || ""}
            </button>
            <button
              onClick={() => {
                talk(true);
                if (innerWidth < 1100) toggle(false);
              }}
            >
              <Sparkles />
              Assistant
            </button>
            <button onClick={() => nav("Settings")}>
              <Settings2 />
              Settings
            </button>
          </div>
          <section className="summary">
            <small>
              {iso(day) == iso(now)
                ? "TODAY"
                : day.toFormat("LLL d").toUpperCase()}
            </small>
            <h3>
              {today.filter((x) => x.Status == "done").length}{" "}
              <small>/ {today.length} completed</small>
            </h3>
            {today.some((x) => x.Actual || x.Status == "skipped") && (
              <p>
                {today.filter((x) => x.Status == "skipped").length} skipped ·{" "}
                {today.reduce((n, x) => n + x.Actual, 0)} min logged
              </p>
            )}
            {today.map((x) => (
              <button key={x.ID + x.Start} onClick={() => edit(x)}>
                <i style={{ background: palette[x.Color] }} />
                {x.Title}
              </button>
            ))}
          </section>
          <div className="row user">
            <b>{s.User.slice(0, 1).toUpperCase()}</b>
            {s.User}
            <span />
            <button aria-label="Sign out" onClick={() => run("logout")}>
              <LogOut />
            </button>
          </div>
        </aside>
      )}
      <main aria-busy={busy}>
        <span className="sr" role="status">
          {busy ? "Saving or planning…" : view + " view " + day.toFormat("DDD")}
        </span>
        <header>
          <div className="row">
            <button
              aria-label="Toggle sidebar"
              onClick={() => {
                draw(false);
                toggle(!side);
              }}
            >
              {mobile ? <Menu /> : <PanelLeft />}
            </button>
            <h1>
              {day.toFormat(
                view == "Month" ? "LLLL" : mobile ? "LLL d" : "LLLL d",
              )}{" "}
              <span>{day.year}</span>
            </h1>
            <button aria-label="Previous" onClick={() => step(-1)}>
              <ChevronLeft />
            </button>
            <button aria-label="Next" onClick={() => step(1)}>
              <ChevronRight />
            </button>
            {!mobile && todayButton}
            <span />
            {s.Redo && !r && (
              <button title="Redo" onClick={() => run("redo")}>
                Redo
              </button>
            )}
            {s.Undo && !r && (
              <button title="Undo" onClick={() => run("undo")}>
                <Undo2 />
              </button>
            )}
            {!mobile && tabs}
            {add}
          </div>
          {mobile && (
            <div className="row">
              {todayButton}
              <span />
              {tabs}
            </div>
          )}
        </header>
        {!panel && errorBar}
        {!panel && saved && saved.version === s.Version && (
          <div className="resume row">
            <button
              onClick={() => {
                open(saved.item, saved.occ);
                editing.current = saved;
                stash(undefined);
              }}
            >
              Resume edit · {saved.x.Title || "Untitled"}
            </button>
            <button aria-label="Dismiss edit" onClick={() => stash(undefined)}>
              <X />
            </button>
          </div>
        )}
        <Calendar
          {...{
            day,
            now,
            p,
            view,
            mobile,
            navigation,
            visibleDay: setDate,
            items: visible,
            select,
            slot,
            edit,
            save: async (x: Item) => {
              if (lock.current) return;
              pending(x);
              try {
                await run("put", {
                  Item: { ...x, Minutes: Math.ceil((x.End - x.Start) / 60000) },
                });
              } finally {
                pending(null);
              }
            },
            preview: ids,
            locked: !!r || busy,
          }}
        />
        {r ? (
          <div className="review row">
            <button onClick={() => pane("Preview")}>
              {r.Question
                ? "Answer question"
                : "Preview · " + plans.length + " blocks"}{" "}
              {r.Remove?.length ? " · " + r.Remove.length + " removed" : ""}{" "}
              {r.Warnings?.length ? "⚠" : ""}
            </button>
            <span />
            <button aria-label="Discuss plan" onClick={() => talk(!chat)}>
              <Sparkles />
            </button>
            <button onClick={() => run("discard")}>Discard</button>
            {!r.Question && (
              <button
                disabled={!actionable}
                className="primary"
                onClick={() => run("accept")}
              >
                Accept
              </button>
            )}
          </div>
        ) : (
          <form
            className="composer"
            onSubmit={(e) => {
              e.preventDefault();
              run(
                "chat",
                {
                  Prompt: prompt || "Plan my day",
                  Day: iso(day),
                  Local: local,
                },
                true,
              );
            }}
          >
            <button
              type="button"
              aria-label="Toggle assistant"
              onClick={() => talk(!chat)}
            >
              <Sparkles />
            </button>
            <input
              aria-label="Planner"
              value={prompt}
              onChange={(e) => type(e.target.value)}
              title={
                local
                  ? "Local commands include Plan my day, Plan my week, Plan tomorrow and Schedule 45 minutes of reading"
                  : "Ask OpenAI to plan your day"
              }
              placeholder={
                busy ? "Working…" : "Describe goals, commitments or tasks…"
              }
              disabled={busy}
            />
            <button
              type="button"
              title="Planning mode"
              onClick={() => (s.AI ? mode(!local) : pane("Settings"))}
            >
              {local ? "Local" : "OpenAI"}
            </button>
            <button className="primary" aria-label="Plan now" disabled={busy}>
              <ArrowUp />
            </button>
          </form>
        )}
      </main>
      {chat && (
        <Assistant
          {...{ s, run, busy, local, send }}
          sending={prompt}
          stop={
            generation.current ? () => generation.current?.abort() : undefined
          }
          close={() => talk(false)}
          review={() => pane("Preview")}
        />
      )}
      <dialog
        aria-label={panel}
        ref={dialog}
        onCancel={(e) => {
          e.preventDefault();
          dismissEditor();
        }}
      >
        {panel && (
          <motion.div
            initial={{ opacity: 0, y: 8 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.16 }}
          >
            <div className="row title">
              <h2>
                {panel == "Editor"
                  ? item?.Kind == "goal"
                    ? "Goal"
                    : item?.Kind == "task"
                      ? "Task preferences"
                      : r
                        ? "Adjust time"
                        : "Event"
                  : panel}
              </h2>
              <span />
              <button
                aria-label="Close"
                onClick={() => {
                  dismissEditor();
                }}
              >
                <X />
              </button>
            </div>
            {errorBar}
            <fieldset disabled={busy}>
              {item && (
                <Editor
                  key={item.ID}
                  item={item}
                  state={s}
                  run={(op, data, dismiss) => {
                    if (
                      occ &&
                      !r &&
                      JSON.stringify(items.find((x) => x.ID === item.ID)) !==
                        JSON.stringify(item)
                    ) {
                      warn(
                        "This event changed while the editor was open. Reopen it before saving.",
                      );
                      return Promise.resolve(false);
                    }
                    return run(op, data, dismiss);
                  }}
                  open={open}
                  occ={occ}
                  resume={editing.current}
                  remember={(x, single) => {
                    editing.current = {
                      item,
                      occ,
                      x,
                      single,
                      version: s.Version,
                    };
                  }}
                />
              )}
              {panel == "Settings" && (
                <Settings state={s} run={run} tasks={refresh} />
              )}
              {panel == "Goals" && (
                <>
                  <form
                    className="goalInput"
                    onSubmit={(e) => {
                      e.preventDefault();
                      run(
                        "chat",
                        {
                          Day: selected,
                          Local: local,
                          Prompt: goalText,
                          GoalMode: true,
                        },
                        true,
                      );
                    }}
                  >
                    <label>
                      What do you want to achieve?
                      <textarea
                        autoFocus
                        rows={3}
                        maxLength={24000}
                        required
                        value={goalText}
                        onChange={(e) => describe(e.target.value)}
                        placeholder="I want to prepare for the GRE, exercise three times a week and read more."
                      />
                    </label>
                    <div className="row">
                      <button
                        type="button"
                        onClick={() =>
                          open({
                            ...fresh(day, p.Session),
                            Kind: "goal",
                            Flexible: true,
                            Start: 0,
                            End: 0,
                            Repeat: "daily",
                            Color: 2,
                          })
                        }
                      >
                        Add manually
                      </button>
                      <span />
                      <button
                        type="button"
                        title="Planning mode"
                        disabled={!s.AI}
                        onClick={() => mode(!local)}
                      >
                        {local ? "Local" : "OpenAI"}
                      </button>
                      <button
                        type="button"
                        disabled={!goalText.trim()}
                        onClick={() =>
                          run(
                            "plan",
                            {
                              Day: selected,
                              Local: local,
                              Prompt: goalText,
                              GoalMode: true,
                            },
                            true,
                          )
                        }
                      >
                        Preview plan
                      </button>
                      <button disabled={!goalText.trim()} className="primary">
                        Plan now
                      </button>
                    </div>
                  </form>
                  {goals.map((x) => (
                    <button
                      className="entry"
                      key={x.ID}
                      onClick={() => open(x)}
                      style={{ color: palette[x.Color] }}
                    >
                      {x.Title}
                      <span />
                      {x.Paused ? "Paused" : x.Minutes + " min · " + x.Repeat}
                    </button>
                  ))}
                </>
              )}
              {panel == "Preview" && r?.Question && (
                <form
                  onSubmit={(e) => {
                    e.preventDefault();
                    run(
                      "plan",
                      { Day: r.Day, Answer: answer, GoalMode: r.GoalMode },
                      true,
                    );
                  }}
                >
                  <p>{r.Request}</p>
                  {r.Conversation?.map((t, i) => (
                    <p key={i}>
                      {t.Question} · {t.Answer}
                    </p>
                  ))}
                  <label>
                    {r.Question.startsWith(
                      "When is your GRE? Enter the exam date",
                    )
                      ? "When are you thinking of taking the GRE? A rough idea is fine."
                      : r.Question}
                    <input
                      autoFocus
                      value={answer}
                      maxLength={2000}
                      placeholder={
                        /GRE|date|deadline|when/i.test(r.Question)
                          ? "In six weeks, around January, or not sure yet…"
                          : "A rough idea is fine…"
                      }
                      onChange={(e) => reply(e.target.value)}
                    />
                  </label>
                  <footer>
                    <button
                      type="button"
                      onClick={() => run("discard", {}, true)}
                    >
                      Discard
                    </button>
                    <span />
                    <button
                      type="button"
                      onClick={() =>
                        run(
                          "plan",
                          { Day: r.Day, Answer: "Skip", GoalMode: r.GoalMode },
                          true,
                        )
                      }
                    >
                      Skip for now
                    </button>
                    <button className="primary" disabled={!answer.trim()}>
                      Continue
                    </button>
                  </footer>
                </form>
              )}
              {panel == "Preview" && r && !r.Question && (
                <>
                  {!!r.Conversation?.length && (
                    <details>
                      <summary>Your answers</summary>
                      {r.Conversation.map((t, i) => (
                        <p key={i}>
                          {t.Question} · {t.Answer}
                        </p>
                      ))}
                    </details>
                  )}
                  {!!r.Preferences?.length && (
                    <p>
                      Preferences for this plan · {r.Preferences.join(" · ")}
                    </p>
                  )}
                  {!!r.Later?.length && (
                    <div className="warning">
                      I’ve split this into manageable previews. After you
                      accept, the rest will open for review.
                      <details>
                        <summary>Still to plan</summary>
                        {r.Later.map((v, i) => (
                          <p key={i}>{v}</p>
                        ))}
                      </details>
                    </div>
                  )}
                  {!!r.Ideas?.length && (
                    <>
                      <p>Your request · “{r.Request}”</p>
                      {r.Ideas.map(({ Item: x, Why, Milestone, Purpose }) => (
                        <section className="idea" key={x.ID}>
                          <div className="row">
                            <strong style={{ color: palette[x.Color] }}>
                              {x.Title}
                            </strong>
                            <span />
                            {!r.Adjusted && (
                              <>
                                <button onClick={() => open(x)}>Adjust</button>
                                <button
                                  className="danger"
                                  onClick={() =>
                                    run("revise", { ID: x.ID }, true)
                                  }
                                >
                                  Remove
                                </button>
                              </>
                            )}
                          </div>
                          <p>
                            {Purpose || "Suggested"} ·{" "}
                            {x.Kind === "event"
                              ? dt(x.Start, p.Zone).toFormat(
                                  p.Twelve
                                    ? "ccc d LLL h:mm a"
                                    : "ccc d LLL HH:mm",
                                ) +
                                " – " +
                                dt(x.End, p.Zone).toFormat(
                                  p.Twelve ? "h:mm a" : "HH:mm",
                                ) +
                                (x.Repeat
                                  ? " · " + x.Repeat + " through " + x.Until
                                  : "")
                              : x.Minutes +
                                " min" +
                                (x.Kind === "activity"
                                  ? " once"
                                  : x.Repeat === "daily"
                                    ? " daily"
                                    : " × " + x.Frequency + " per week") +
                                (x.Preferred ? " · around " + x.Preferred : "")}
                            {x.Deadline && " · by " + x.Deadline}
                          </p>
                          {x.Notes && <p>{x.Notes}</p>}
                          {Milestone && <p>First step · {Milestone}</p>}
                          <p>{Why}</p>
                        </section>
                      ))}
                      {r.Adjusted && (
                        <p>
                          Suggestions are locked to preserve your manual time
                          adjustments.
                        </p>
                      )}
                    </>
                  )}
                  {r.Blocked?.map((v) => (
                    <button
                      key={v.Item.ID}
                      className="outline"
                      onClick={() => open(v.Item)}
                    >
                      Change time · {v.Item.Title}
                    </button>
                  ))}
                  {!actionable && !r.Warnings?.length && (
                    <p>
                      No changes to make. Try a different day or tell me which
                      activity to prioritize.
                    </p>
                  )}
                  {r.Reasons?.map((v, i) => (
                    <p key={i}>{v}</p>
                  ))}
                  {r.Warnings?.map((v, i) => (
                    <p key={i} className="warning">
                      {v}
                    </p>
                  ))}
                  {r.Remove?.map((id) => (
                    <p key={id}>
                      Remove {items.find((x) => x.ID == id)?.Title}
                    </p>
                  ))}
                  <details
                    key={r.Ideas?.length || 0}
                    open={
                      !r.Ideas?.length ||
                      !!r.Ideas?.some((v) => v.Item.Kind === "event")
                    }
                  >
                    <summary>Schedule · {plans.length} blocks</summary>
                    {plans.map((x) => (
                      <button
                        key={x.ID}
                        className="entry"
                        onClick={() => edit(x)}
                      >
                        <div>
                          {items.some((y) => y.ID == x.ID) ? "Move" : "Add"} ·{" "}
                          {x.Title}
                          <p>
                            {items
                              .filter((y) => y.ID == x.ID)
                              .map(
                                (y) =>
                                  dt(y.Start, p.Zone).toFormat(
                                    p.Twelve ? "ccc h:mm a" : "ccc HH:mm",
                                  ) + " → ",
                              )}
                            {dt(x.Start, p.Zone).toFormat(
                              p.Twelve ? "ccc h:mm a" : "ccc HH:mm",
                            )}{" "}
                            · {x.Minutes} min
                          </p>
                        </div>
                        <span />
                        <ChevronRight />
                      </button>
                    ))}
                  </details>
                  <footer>
                    <button onClick={() => run("discard", {}, true)}>
                      Discard
                    </button>
                    <span />
                    <button onClick={close}>View calendar</button>
                    <button
                      className="primary"
                      disabled={!actionable}
                      onClick={() => run("accept", {}, true)}
                    >
                      Accept
                    </button>
                  </footer>
                </>
              )}
              {panel == "Execute" && taskPanel}
            </fieldset>
          </motion.div>
        )}
      </dialog>
    </div>
  );
}
type TaskProps = {
  s: State;
  active: Task[];
  tasks: Task[];
  items: Item[];
  run: Run;
  refresh: () => void;
  open: (x: Item) => void;
  slot: (t: D, id: string) => void;
  addTime: () => D;
  close: () => void;
  connect: () => void;
  plan: () => void;
};
function Tasks({
  s,
  active,
  tasks,
  items,
  run,
  refresh,
  open,
  slot,
  addTime,
  close,
  connect,
  plan,
}: TaskProps) {
  if (!s.Execute)
    return (
      <button className="outline" onClick={connect}>
        Connect in settings
      </button>
    );
  return (
    <>
      <div className="row">
        <a target="_blank" rel="noreferrer" href={s.Origin}>
          Open Execute ↗
        </a>
        <span />
        <button aria-label="Refresh" onClick={refresh}>
          <RefreshCw />
        </button>
      </div>
      {active.map((t, i) => {
        const meta = items.find((x) => x.Kind == "task" && x.Task == t.id),
          blocks = items.filter((x) => x.Kind == "event" && x.Task == t.id);
        return (
          <section
            key={t.id}
            className="task"
            draggable
            onDragStart={(e) => {
              e.dataTransfer.setData("text/plain", t.id);
            }}
          >
            <b>
              {i + 1}.　{t.title}
            </b>
            <p>
              {blocks.length ? blocks.length + " blocks" : "Unscheduled"} ·{" "}
              {meta?.Minutes || s.Data.Prefs.Session} min
            </p>
            <div className="row">
              <button onClick={() => slot(addTime(), t.id)}>Schedule</button>
              <button
                onClick={() =>
                  open(
                    meta || {
                      ...fresh(addTime(), s.Data.Prefs.Session),
                      Kind: "task",
                      Task: t.id,
                      Title: t.title,
                      Flexible: true,
                      Start: 0,
                      End: 0,
                    },
                  )
                }
              >
                Estimate
              </button>
              <button
                onClick={() => {
                  if (confirm("Mark the entire task complete in Execute?"))
                    run("complete", { ID: t.id, Updated: t.updated_at });
                }}
              >
                Complete task
              </button>
            </div>
          </section>
        );
      })}
      {!active.length && <p>No pending tasks loaded.</p>}
      {[
        ...new Set(
          items
            .filter((x) => x.Task && !active.some((t) => t.id == x.Task))
            .map((x) => x.Task),
        ),
      ].map((id) => (
        <p key={id}>
          #{id} ·{" "}
          {tasks.some((t) => t.id == id)
            ? "Completed"
            : "Missing or unavailable"}
        </p>
      ))}
      <button className="primary" onClick={plan}>
        Plan my pending tasks
      </button>
    </>
  );
}
createRoot(document.getElementById("root")!).render(
  <MotionConfig reducedMotion="user">
    <App />
  </MotionConfig>,
);
if ("serviceWorker" in navigator) navigator.serviceWorker.register("/sw.js");
