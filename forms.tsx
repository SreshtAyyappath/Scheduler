import { useState } from "react";
import { DateTime as D } from "luxon";
import { dt, palette, names, type Item, type State, type Prefs } from "./model";
export type Run = (
  op: string,
  body?: object,
  close?: boolean,
) => Promise<boolean>;
function Swatch({ value, set }: { value: number; set: (i: number) => void }) {
  return (
    <div className="swatches">
      {palette.map((c, i) => (
        <button
          type="button"
          key={c}
          title={names[i]}
          aria-label={names[i]}
          style={{ background: c }}
          className={value == i ? "chosen" : ""}
          onClick={() => set(i)}
        />
      ))}
    </div>
  );
}
function zone(value: string, set: (z: string) => void) {
  return (
    <label>
      Time zone
      <input
        required
        list="zones"
        value={value}
        onChange={(e) => set(e.target.value)}
      />
      <datalist id="zones">
        {["UTC", ...Intl.supportedValuesOf("timeZone")].map((z) => (
          <option key={z}>{z}</option>
        ))}
      </datalist>
    </label>
  );
}
export function Editor({
  item,
  state,
  run,
  open,
  occ,
  resume,
  remember,
}: {
  item: Item;
  state: State;
  run: Run;
  open: (i: Item) => void;
  occ?: Item;
  resume?: { x: Item; single: boolean };
  remember: (x: Item, single: boolean) => void;
}) {
  const idea = [
    ...(state.Draft?.Ideas || []),
    ...(state.Draft?.Blocked || []),
  ].some((v) => v.Item.ID === item.ID);
  const [single, one] = useState(
    resume?.single ?? !!(!idea && item.Repeat && occ && item.Kind == "event"),
  );
  const detached = () => ({
    ...occ!,
    ID: crypto.randomUUID() as string,
    Repeat: "",
    Until: "",
    Except: [] as string[],
  });
  const [x, set] = useState(resume?.x ?? (single ? detached() : item)),
    edit = (patch: Partial<Item>) => {
      const next = { ...x, ...patch };
      set(next);
      remember(next, single);
    };
  const event = x.Kind == "event",
    goal = x.Kind == "goal",
    draft = !!state.Draft && !idea,
    exists = state.Data.Items.some((v) => v.ID == x.ID);
  const field = (k: keyof Item, label: string, type = "text") => (
    <label>
      {label}
      <input
        type={type}
        value={String(x[k] ?? "")}
        required={k == "Title" || type == "number"}
        min={type == "number" ? (k == "Actual" ? 0 : 1) : undefined}
        max={k == "Priority" ? 5 : k == "Frequency" ? 7 : undefined}
        onChange={(e) =>
          edit({ [k]: type == "number" ? +e.target.value : e.target.value })
        }
      />
    </label>
  );
  const toggle = (k: keyof Item, label: string) => (
    <label className="tick">
      <input
        type="checkbox"
        checked={!!x[k]}
        onChange={(e) => edit({ [k]: e.target.checked })}
      />
      {label}
    </label>
  );
  const tz = dt(x.Start, x.Zone).isValid ? x.Zone : "UTC";
  const when = (key: "Start" | "End") => (
    <label>
      {key}
      {key == "End" && x.AllDay ? " (exclusive)" : ""}
      <input
        type={x.AllDay ? "date" : "datetime-local"}
        required
        step="any"
        value={dt(x[key], tz).toFormat(
          x.AllDay ? "yyyy-MM-dd" : "yyyy-MM-dd'T'HH:mm",
        )}
        onChange={(e) => {
          const t = D.fromISO(e.target.value, { zone: tz });
          if (t.isValid)
            edit(
              key == "Start"
                ? { Start: +t, End: +t + x.End - x.Start }
                : { End: +t },
            );
        }}
      />
    </label>
  );
  const prefs = state.Data.Prefs;
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        run(
          idea ? "revise" : draft ? "adjust" : single ? "occurrence" : "put",
          {
            ID: item.ID,
            Day: single ? dt(occ!.Start, item.Zone).toISODate() : undefined,
            Item: event
              ? { ...x, Minutes: Math.ceil((x.End - x.Start) / 60000) }
              : !exists && x.Min === item.Min && x.Min > x.Minutes
                ? { ...x, Min: x.Minutes }
                : x,
          },
          true,
        );
      }}
    >
      {!idea && item.Repeat && occ && (
        <div className="row">
          <button
            type="button"
            className={single ? "active" : ""}
            onClick={() => {
              one(true);
              const next = detached();
              set(next);
              remember(next, true);
            }}
          >
            This occurrence
          </button>
          <button
            type="button"
            className={single ? "" : "active"}
            onClick={() => {
              one(false);
              set(item);
              remember(item, false);
            }}
          >
            Entire series
          </button>
        </div>
      )}
      {draft ? <h3>{x.Title}</h3> : field("Title", "Title")}
      {event && (
        <>
          <div className="pair">
            {when("Start")}
            {!draft && when("End")}
          </div>
          {!draft && (
            <>
              <div className="pair">
                <label className="tick" hidden={!!idea}>
                  <input
                    disabled={!!idea}
                    type="checkbox"
                    checked={x.AllDay}
                    onChange={() => {
                      let t = dt(x.Start, tz).startOf("day");
                      edit({
                        AllDay: !x.AllDay,
                        Start: +t,
                        End: +t.plus(x.AllDay ? { hours: 1 } : { days: 1 }),
                      });
                    }}
                  />
                  All day
                </label>
              </div>
            </>
          )}
        </>
      )}
      {!draft && (
        <>
          {!event && field("Minutes", "Minutes per session", "number")}
          {goal && !idea && toggle("Paused", "Pause goal")}
          <details>
            <summary>Advanced settings</summary>
            {event &&
              !idea &&
              toggle("Protected", "Protect from automatic changes")}
            {event && zone(x.Zone, (Zone) => edit({ Zone }))}
            {!single && (goal || event) && (
              <div className="pair">
                <label>
                  Repeat
                  <select
                    value={x.Repeat}
                    onChange={(e) => edit({ Repeat: e.target.value })}
                  >
                    {event && <option value="">Once</option>}
                    <option value="daily">Daily</option>
                    <option value="weekly">Weekly</option>
                    {event && <option value="weekdays">Weekdays</option>}
                  </select>
                </label>
                {event && x.Repeat && field("Until", "Through", "date")}
                {goal &&
                  x.Repeat == "weekly" &&
                  field("Frequency", "Times per week", "number")}
              </div>
            )}
            {event && x.Repeat && (
              <>
                <p>
                  Editing this series changes every occurrence. Use an exception
                  for just this date.
                </p>
                {exists && occ && (
                  <button
                    type="button"
                    onClick={() =>
                      run(
                        "put",
                        {
                          Item: {
                            ...item,
                            Except: [
                              ...(item.Except || []),
                              dt(occ.Start, item.Zone).toISODate()!,
                            ],
                          },
                        },
                        true,
                      )
                    }
                  >
                    Skip this occurrence
                  </button>
                )}
              </>
            )}
            {!idea && (
              <>
                <div className="pair">
                  {field("Priority", "Priority (5 highest)", "number")}
                  {field("Min", "Minimum (min)", "number")}
                  {field("Deadline", "Deadline", "date")}
                  {field("From", "Earliest", "time")}
                  {field("To", "Latest finish", "time")}
                  {field("Preferred", "Preferred start", "time")}
                  {toggle("Split", "Allow splitting")}
                  {toggle("Work", "Working hours only")}
                </div>
              </>
            )}
            <label>
              Category
              <select
                value={x.Category}
                onChange={(e) =>
                  edit({
                    Category: e.target.value,
                    Color: prefs.Categories[e.target.value] ?? x.Color,
                  })
                }
              >
                <option value="">None</option>
                {x.Category && !Object.hasOwn(prefs.Categories, x.Category) && (
                  <option>{x.Category}</option>
                )}
                {Object.keys(prefs.Categories).map((c) => (
                  <option key={c}>{c}</option>
                ))}
              </select>
            </label>
            <Swatch value={x.Color} set={(Color) => edit({ Color })} />
            <label>
              Description
              <textarea
                value={x.Notes}
                onChange={(e) => edit({ Notes: e.target.value })}
              />
            </label>
          </details>
          {event && !idea && (exists || x.Status) && (
            <div className="pair">
              <label>
                Status
                <select
                  value={x.Status}
                  onChange={(e) => edit({ Status: e.target.value })}
                >
                  <option value="">Planned</option>
                  <option value="done">Completed</option>
                  <option value="skipped">Skipped</option>
                </select>
              </label>
              {(x.Status === "done" || x.Actual > 0) &&
                field("Actual", "Actual minutes", "number")}
            </div>
          )}
          {x.Task && (
            <p>
              Linked to Execute #{x.Task}. Block status is independent of task
              completion.
            </p>
          )}
        </>
      )}
      <footer>
        {single && (
          <button
            type="button"
            className="danger"
            onClick={() =>
              run(
                "put",
                {
                  Item: {
                    ...item,
                    Except: [
                      ...(item.Except || []),
                      dt(occ!.Start, item.Zone).toISODate()!,
                    ],
                  },
                },
                true,
              )
            }
          >
            Skip date
          </button>
        )}
        {exists && !draft && !single && (
          <button
            type="button"
            className="danger"
            onClick={() => run("delete", { ID: x.ID }, true)}
          >
            {x.Repeat ? "Delete series" : "Delete"}
          </button>
        )}
        {event && !state.Draft && (
          <button
            type="button"
            onClick={() =>
              open({ ...x, ID: crypto.randomUUID(), Status: "", Actual: 0 })
            }
          >
            Duplicate
          </button>
        )}
        <span />
        <button className="primary">
          {idea ? "Update preview" : draft ? "Adjust preview" : "Save"}
        </button>
      </footer>
    </form>
  );
}
export function Settings({
  state,
  run,
  tasks,
}: {
  state: State;
  run: Run;
  tasks: () => Promise<boolean>;
}) {
  const [p, set] = useState(state.Data.Prefs),
    [name, rename] = useState(""),
    [color, paint] = useState(2);
  const [status, report] = useState(""),
    [model, choose] = useState(state.Model);
  const labels = {
    Wake: "Wake up",
    Sleep: "Sleep",
    Office: "Work starts",
    Close: "Work ends",
    Study: "Study",
    Exercise: "Exercise",
    Lunch: "Meal start",
    Meal: "Meal length",
    Break: "Focus break",
    Buffer: "Buffer",
    Max: "Daily focus limit",
    Session: "Session length",
  };
  return (
    <>
      {(["ai", "execute"] as const).map((service) => {
        const ai = service == "ai",
          linked = ai ? state.AI : state.Execute;
        return (
          <details key={service}>
            {" "}
            <summary>
              {ai ? "AI configuration" : "Execute"} ·{" "}
              {linked ? "Configured" : "Off"}
            </summary>
            <form
              onSubmit={async (e) => {
                e.preventDefault();
                const f = e.currentTarget;
                report("");
                if (
                  await run("credentials", {
                    Service: service,
                    Model: model,
                    Key: new FormData(f).get("secret"),
                  })
                ) {
                  f.reset();
                  report(service + " saved");
                }
              }}
            >
              {ai ? (
                <>
                  <div className="pair">
                    <label>
                      Provider
                      <select>
                        <option>OpenAI</option>
                      </select>
                    </label>
                    <label>
                      Model
                      <input
                        list="models"
                        value={model}
                        onChange={(e) => choose(e.target.value)}
                      />
                      <datalist id="models">
                        <option>gpt-4.1-mini</option>
                        <option>gpt-4.1</option>
                      </datalist>
                    </label>
                  </div>
                  <p>
                    {state.Tokens.toLocaleString()} API tokens reported across
                    tests and plans. Testing and AI planning may incur charges.
                    Planning sends scheduling details and titles to OpenAI.
                  </p>
                </>
              ) : state.Origin ? (
                <a
                  href={state.Origin + "/scheduler.html"}
                  target="_blank"
                  rel="noreferrer"
                >
                  Create or revoke an Execute token ↗
                </a>
              ) : (
                <p>Ask your administrator to configure Execute.</p>
              )}
              <label>
                {ai ? "API key" : "Execute token"}
                <input
                  name="secret"
                  required
                  autoComplete="off"
                  type="password"
                  placeholder={
                    linked ? "Enter replacement" : "Paste credential"
                  }
                />
              </label>
              <div className="row">
                <button className="outline">
                  {linked ? "Replace" : ai ? "Save key" : "Connect"}
                </button>
                {linked && (
                  <>
                    <button
                      type="button"
                      onClick={async () => {
                        report("");
                        if (
                          ai &&
                          !confirm(
                            "Send a test request to OpenAI? This may incur charges.",
                          )
                        )
                          return;
                        if (await (ai ? run("test") : tasks()))
                          report(service + " connected");
                      }}
                    >
                      Test connection
                    </button>
                    <button
                      type="button"
                      onClick={async () => {
                        if (
                          await run("credentials", {
                            Service: service,
                            Key: "",
                          })
                        )
                          report(service + " removed");
                      }}
                    >
                      {ai ? "Remove" : "Disconnect"}
                    </button>
                  </>
                )}
              </div>
              {status.startsWith(service) && <p role="status">{status}</p>}
            </form>
          </details>
        );
      })}
      <form
        onSubmit={(e) => {
          e.preventDefault();
          run("prefs", { Prefs: p }, true);
        }}
      >
        <h3>Calendar & routines</h3>
        {zone(p.Zone, (Zone) => set({ ...p, Zone }))}
        <div className="pair">
          <label>
            Week starts
            <select
              value={p.First}
              onChange={(e) => set({ ...p, First: +e.target.value })}
            >
              <option value="1">Monday</option>
              <option value="0">Sunday</option>
            </select>
          </label>
          <label>
            Clock
            <select
              value={+p.Twelve}
              onChange={(e) => set({ ...p, Twelve: !!+e.target.value })}
            >
              <option value="0">24 hours</option>
              <option value="1">12 hours</option>
            </select>
          </label>
        </div>
        <details>
          <summary>Scheduling preferences & categories</summary>
          <div className="pair">
            {Object.entries(labels).map(([key, label]) => {
              const k = key as keyof Prefs,
                num = typeof p[k] == "number";
              return (
                <label key={key}>
                  {label}
                  {num ? " (min)" : ""}
                  <input
                    required
                    type={num ? "number" : "time"}
                    value={String(p[k])}
                    onChange={(e) =>
                      set({ ...p, [k]: num ? +e.target.value : e.target.value })
                    }
                  />
                </label>
              );
            })}
          </div>
          <h3>Categories</h3>
          <div className="row">
            {Object.entries(p.Categories).map(([n, c]) => (
              <button
                type="button"
                key={n}
                style={{ color: palette[c] }}
                onClick={() => {
                  rename(n);
                  paint(c);
                }}
              >
                {n}
              </button>
            ))}
          </div>
          <label>
            Category name
            <input value={name} onChange={(e) => rename(e.target.value)} />
          </label>
          <Swatch value={color} set={paint} />
          <button
            type="button"
            disabled={!name.trim()}
            onClick={() => {
              set({
                ...p,
                Categories: { ...p.Categories, [name.trim()]: color },
              });
              rename("");
            }}
          >
            Add or update category
          </button>
        </details>
        <footer>
          <button className="primary">Save preferences</button>
        </footer>
      </form>
    </>
  );
}
