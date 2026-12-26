import { AnimatePresence, motion, useReducedMotion } from "motion/react";
import { DateTime as D } from "luxon";
import {
  Fragment,
  useLayoutEffect,
  useMemo,
  useRef,
  useEffect,
  useState,
} from "react";
import {
  ChevronLeft,
  ChevronRight,
  LockKeyhole,
  Check,
  Repeat2,
} from "lucide-react";
import {
  dt,
  first,
  iso,
  lanes,
  occurrences,
  palette,
  range,
  type Item,
  type Prefs,
} from "./model";
type Props = {
  day: D;
  now: D;
  p: Prefs;
  items: Item[];
  select: (t: D) => void;
};
export function Mini({ day, now, p, items, select }: Props) {
  const [month, set] = useState(day);
  useEffect(() => set(day), [day]);
  const start = first(month.startOf("month"), p);
  const occupied = useMemo(
    () =>
      range(42).map(
        (i) => occurrences(items, start.plus({ days: i })).length > 0,
      ),
    [items, +start, p.Zone],
  );
  return (
    <section className="mini">
      <div className="row">
        <b>{month.toFormat("MMMM yyyy")}</b>
        <span />
        <button
          aria-label="Previous month"
          onClick={() => set(month.minus({ months: 1 }))}
        >
          <ChevronLeft />
        </button>
        <button
          aria-label="Next month"
          onClick={() => set(month.plus({ months: 1 }))}
        >
          <ChevronRight />
        </button>
      </div>
      <div className="dates">
        {range(7).map((i) => (
          <small key={i}>{start.plus({ days: i }).toFormat("ccccc")}</small>
        ))}
        {range(42).map((i) => {
          const t = start.plus({ days: i });
          return (
            <button
              key={i}
              aria-label={t.toFormat("DDD")}
              aria-current={iso(t) == iso(now) ? "date" : undefined}
              className={[
                t.month !== month.month ? "dim" : "",
                iso(t) == iso(day)
                  ? "picked"
                  : iso(t) == iso(now)
                    ? "today"
                    : "",
                occupied[i] ? "has" : "",
              ].join(" ")}
              onClick={() => select(t)}
            >
              {t.day}
            </button>
          );
        })}
      </div>
    </section>
  );
}
type Grid = Props & {
  navigation: number;
  visibleDay: (date: string) => void;
  view: string;
  mobile: boolean;
  edit: (x: Item) => void;
  slot: (d: D, id?: string) => void;
  save: (x: Item) => void;
  preview: string[];
  locked: boolean;
};
export function Calendar({
  day,
  now,
  p,
  items,
  select,
  view,
  navigation,
  visibleDay,
  mobile,
  edit,
  slot,
  save,
  preview,
  locked,
}: Grid) {
  const start =
    view == "Day"
      ? day
      : first(view == "Month" ? day.startOf("month") : day, p);
  const days = range(view == "Day" ? 1 : view == "Week" ? 7 : 42).map((i) =>
    start.plus({ days: i }),
  );
  const reduce = useReducedMotion();
  const scroll = useRef<HTMLDivElement>(null);
  const [ghost, setGhost] = useState<Item | null>(null);
  const drag = useRef<{
    x: Item;
    y: number;
    instant: number;
    resize: boolean;
    scrolling: boolean;
    top: number;
    active: boolean;
    timer: number;
  } | null>(null);
  const moved = useRef(false);
  const fmt = p.Twelve ? "h:mm a" : "HH:mm",
    hour = 76;
  const stamp = (n: number) => dt(n, p.Zone).toFormat(fmt);
  const continuous = view === "Day";
  // The store already contains the calendar. Expand recurrences once per
  // rolling window, so a crossing event owns just one button and one lane.
  const [center, setCenter] = useState(day);
  const origin = continuous ? center.minus({ days: 3 }) : start;
  const end = origin.plus({ days: 7 });
  const columns = continuous ? [origin] : days;
  const byDay = useMemo(() => {
    const effective = ghost
      ? [...items.filter((v) => v.ID !== ghost.ID), ghost]
      : items;
    return new Map(
      columns.map((d) => [
        +d,
        occurrences(effective, d, continuous ? end : undefined),
      ]),
    );
  }, [items, ghost, +origin, p.Zone, days.length]);
  const list = (d: D) => byDay.get(+d) || [];
  const allDay = (d: D) =>
    list(continuous ? origin : d).filter(
      (x) => x.AllDay && x.Start < +d.plus({ days: 1 }) && x.End > +d,
    );
  // Each local day has a non-time heading and a grid sized by elapsed
  // hours. These offsets also drive pointer hit testing and scroll rebasing.
  const band = continuous ? 38 : 0;
  const pixels = hour / 3600000;
  const dayTop = (date: D) =>
    (+date - +origin) * pixels +
    Math.round(date.diff(origin, "days").days) * band;
  const sheets = useMemo(
    () =>
      range(continuous ? 7 : 1).map((i) => {
        const date = origin.plus({ days: i }),
          until = +date.plus({ days: 1 });
        const top = (+date - +origin) * pixels + i * band;
        return {
          date,
          until,
          top,
          grid: top + band,
          height: (until - +date) * pixels,
        };
      }),
    [+origin, p.Zone, continuous],
  );
  function sheetAt(y: number) {
    return (
      sheets.find((sheet) => y < sheet.grid + sheet.height) ??
      sheets[sheets.length - 1]
    );
  }
  function instantAt(y: number) {
    const sheet = sheetAt(y);
    return +sheet.date + Math.round(Math.max(0, y - sheet.grid) / pixels);
  }
  const pointerTime = (y: number) =>
    instantAt(
      y -
        (scroll.current?.getBoundingClientRect().top || 0) +
        (scroll.current?.scrollTop || 0),
    );
  const pendingTop = useRef<number | null>(null);
  const frame = useRef<number | null>(null);
  useLayoutEffect(() => {
    const el = scroll.current;
    if (!el) return;
    const target = continuous ? occurrences(items, day) : days.flatMap(list);
    const event =
      target.find((x) => preview.includes(x.ID)) ||
      target.find((x) => !x.AllDay);
    const focus = days.some((t) => iso(t) === iso(now))
      ? now.minus({ hours: 2 })
      : event
        ? dt(Math.max(+day, event.Start), p.Zone).minus({ hours: 1 })
        : day.plus({ hours: 7 });
    if (continuous) {
      setCenter(day);
      pendingTop.current =
        (+day - +day.minus({ days: 3 })) * pixels +
        3 * band +
        (+focus > +day ? band + (+focus - +day) * pixels : 0);
    } else el.scrollTop = Math.max(0, focus.hour * hour);
    return () => {
      if (frame.current !== null) cancelAnimationFrame(frame.current);
      frame.current = null;
    };
  }, [view, navigation, mobile, p.Zone]);
  useLayoutEffect(() => {
    if (continuous && scroll.current && pendingTop.current !== null) {
      scroll.current.scrollTop = pendingTop.current;
      pendingTop.current = null;
    }
  }, [+origin, continuous, navigation, mobile, p.Zone]);
  function followScroll() {
    const el = scroll.current;
    if (!continuous || !el || frame.current !== null) return;
    frame.current = requestAnimationFrame(() => {
      frame.current = null;
      const date = sheetAt(el.scrollTop + 0.5).date;
      visibleDay(iso(date));
      if (Math.abs(date.diff(center, "days").days) >= 2) {
        // Rebase by elapsed hours, including 23/25-hour civil days.
        const shift = dayTop(date.minus({ days: 3 }));
        pendingTop.current = el.scrollTop - shift;
        if (drag.current) drag.current.top -= shift;
        setCenter(date);
      }
    });
  }
  if (view == "Month" || (view == "Week" && mobile))
    return (
      <div className={view == "Month" ? "month" : "agenda"}>
        {view == "Month" &&
          days
            .slice(0, 7)
            .map((t) => <small key={+t}>{t.toFormat("ccc")}</small>)}
        {days.map((t) => (
          <div
            key={+t}
            className={
              (view == "Month" && t.month != day.month ? "dim " : "") +
              (iso(t) == iso(now) ? "today" : "")
            }
          >
            <button onClick={() => select(t)}>
              {view == "Month" ? t.day : t.toFormat("cccc, LLL d")}
            </button>
            {list(t).map((x) => (
              <button
                key={x.ID + x.Start}
                className="strip"
                style={{ color: palette[x.Color] }}
                onClick={() => edit(x)}
              >
                {!x.AllDay &&
                  (!mobile || view == "Week") &&
                  stamp(x.Start) + " "}
                {x.Title}
              </button>
            ))}
            {view == "Week" && !list(t).length && (
              <button onClick={() => slot(t.set({ hour: 9 }))}>
                ＋ Free day
              </button>
            )}
          </div>
        ))}
      </div>
    );
  const longest = continuous
    ? end.diff(origin, "hours").hours
    : Math.max(...days.map((t) => t.plus({ days: 1 }).diff(t, "hours").hours));
  function begin(e: React.PointerEvent<HTMLButtonElement>, x: Item) {
    moved.current = false;
    if (locked || x.Repeat || e.button !== 0) return;
    e.currentTarget.setPointerCapture(e.pointerId);
    const state = {
      x,
      y: e.clientY,
      instant: continuous ? pointerTime(e.clientY) : 0,
      scrolling: false,
      top: scroll.current?.scrollTop || 0,
      resize: (e.target as HTMLElement).tagName == "I",
      active: e.pointerType != "touch",
      timer: 0,
    };
    state.timer = window.setTimeout(() => {
      if (drag.current === state) state.active = true;
    }, 300);
    drag.current = state;
  }
  function move(e: React.PointerEvent) {
    const g = drag.current;
    if (!g) return;
    if (!g.active && Math.abs(e.clientY - g.y) > 5) {
      g.scrolling = true;
      clearTimeout(g.timer);
    }
    if (g.scrolling && scroll.current) {
      scroll.current.scrollTop = g.top + g.y - e.clientY;
      moved.current = true;
      return;
    }
    if (!g.active) return;
    const t = continuous
      ? 0
      : Number(
          document
            .elementFromPoint(e.clientX, e.clientY)
            ?.closest<HTMLElement>("[data-day]")?.dataset.day,
        );
    const elapsed = continuous
      ? pointerTime(e.clientY) - g.instant
      : (e.clientY - g.y) / pixels;
    const delta = Math.round(elapsed / 900000) * 900000;
    const d = dt(g.x.Start, p.Zone);
    const shift =
      !continuous && t ? dt(t, p.Zone).diff(d.startOf("day"), "days").days : 0;
    const diff = g.resize
      ? 0
      : +d.plus({ days: Math.round(shift) }) - g.x.Start;
    if (!delta && !diff && !moved.current) return;
    if (!moved.current) scroll.current?.setPointerCapture(e.pointerId);
    moved.current = true;
    setGhost({
      ...g.x,
      Start: g.x.Start + (g.resize ? 0 : delta + diff),
      End: g.x.End + delta + diff,
    });
  }
  function release(cancel = false) {
    if (drag.current) clearTimeout(drag.current.timer);
    if (!cancel && ghost && ghost.End > ghost.Start) save(ghost);
    drag.current = null;
    setGhost(null);
  }
  return (
    <div
      className={"schedule " + view}
      style={{ "--cols": days.length } as React.CSSProperties}
    >
      <div className="line headings">
        <small>{day.toFormat("ZZZZ")}</small>
        {days.map((t) => (
          <button
            className={iso(t) == iso(now) ? "today" : ""}
            key={+t}
            onClick={() => select(t)}
          >
            {t.toFormat(view == "Day" ? "cccc" : "ccc d")}
          </button>
        ))}
      </div>
      <div className="line all">
        <small>All day</small>
        {days.map((d) => (
          <div key={+d}>
            {allDay(d).map((x) => (
              <button
                className="strip"
                key={x.ID + x.Start}
                style={{ color: palette[x.Color] }}
                onClick={() => edit(x)}
              >
                {x.Title}
              </button>
            ))}
          </div>
        ))}
      </div>
      <div
        className="scroll"
        ref={scroll}
        onScroll={followScroll}
        onPointerMove={move}
        onPointerUp={() => release()}
        onPointerCancel={() => release(true)}
      >
        <div
          className="line"
          style={{ height: continuous ? dayTop(end) : longest * hour }}
        >
          <div className="axis">
            {sheets.map((sheet) =>
              range(Math.ceil(continuous ? sheet.height / hour : longest)).map(
                (i) => {
                  const tick = sheet.date.plus({ hours: i });
                  if (
                    continuous &&
                    (i === 0 || Math.abs(+now - +tick) * pixels < 23)
                  )
                    return null;
                  return (
                    <small key={+tick} style={{ top: sheet.grid + i * hour }}>
                      {continuous || i
                        ? tick.toFormat(p.Twelve ? "h a" : "HH:mm")
                        : ""}
                    </small>
                  );
                },
              ),
            )}
          </div>
          {columns.map((d) => {
            const height = continuous
              ? dayTop(end)
              : d.plus({ days: 1 }).diff(d, "hours").hours * hour;
            const parts = continuous
              ? sheets
              : [
                  {
                    date: d,
                    until: +d.plus({ days: 1 }),
                    top: 0,
                    grid: 0,
                    height,
                  },
                ];
            const time = (e: React.MouseEvent) => {
              const y = e.clientY - e.currentTarget.getBoundingClientRect().top;
              const elapsed = continuous ? instantAt(y) - +d : y / pixels;
              return d.plus({ minutes: Math.floor(elapsed / 900000) * 15 });
            };
            const current = parts.find(
              (sheet) => +sheet.date <= +now && +now < sheet.until,
            );
            const clockY = current ? (+now - +current.date) * pixels : 0;
            return (
              <div
                className="column"
                tabIndex={0}
                role="group"
                aria-label={
                  (continuous ? day : d).toFormat("DDD") +
                  ". Enter to add an event at 9 AM"
                }
                onKeyDown={(e) => {
                  if (e.target === e.currentTarget && e.key === "Enter") {
                    e.preventDefault();
                    slot((continuous ? day : d).set({ hour: 9 }));
                  }
                }}
                data-day={+d}
                key={continuous ? "timeline" : +d}
                style={{ height }}
                onClick={(e) => {
                  if (e.target == e.currentTarget) slot(time(e));
                }}
                onDragOver={(e) => e.preventDefault()}
                onDrop={(e) => {
                  e.preventDefault();
                  slot(time(e), e.dataTransfer.getData("text/plain"));
                }}
              >
                {continuous &&
                  sheets.map((sheet) => (
                    <Fragment key={iso(sheet.date)}>
                      <div
                        className="daySheet"
                        style={{ top: sheet.grid, height: sheet.height }}
                      />
                      <div
                        className="dayBoundary"
                        style={{ top: sheet.top, height: band }}
                        onClick={(e) => e.stopPropagation()}
                      >
                        <time dateTime={iso(sheet.date)}>
                          {sheet.date.toFormat("cccc, LLL d")}
                        </time>
                      </div>
                    </Fragment>
                  ))}
                <AnimatePresence initial={false}>
                  {lanes(list(d).filter((x) => !x.AllDay)).flatMap(
                    ({ x, lane, total }) =>
                      parts
                        .filter(
                          (sheet) =>
                            x.Start < sheet.until && x.End > +sheet.date,
                        )
                        .map((sheet) => {
                          const from = Math.max(+sheet.date, x.Start),
                            to = Math.min(sheet.until, x.End);
                          const top =
                              sheet.grid + (from - +sheet.date) * pixels,
                            h = (to - from) * pixels;
                          const continued = continuous && x.Start < from;
                          const continues = continuous && x.End > to;
                          const color = palette[x.Color],
                            brief = h < 54,
                            endLabel =
                              (iso(dt(x.End, p.Zone)) !==
                              iso(dt(x.Start, p.Zone))
                                ? dt(x.End, p.Zone).toFormat("LLL d ")
                                : "") + stamp(x.End);
                          return (
                            <motion.button
                              initial={reduce ? false : { opacity: 0 }}
                              animate={{ opacity: 1 }}
                              exit={{ opacity: 0 }}
                              transition={{ duration: reduce ? 0 : 0.09 }}
                              key={JSON.stringify([
                                x.ID,
                                x.Repeat ? x.Start : 0,
                                +sheet.date,
                              ])}
                              data-event={x.ID}
                              data-continuation={continued || undefined}
                              title={
                                x.Title +
                                " · " +
                                stamp(x.Start) +
                                " – " +
                                endLabel
                              }
                              aria-label={
                                x.Title +
                                " · " +
                                dt(x.Start, p.Zone).toFormat("LLL d " + fmt) +
                                " – " +
                                endLabel
                              }
                              className={
                                "block " +
                                (continued ? "continued " : "") +
                                (continues ? "continues " : "") +
                                (brief ? "brief " : "") +
                                (h < 18 ? "tiny " : "") +
                                (locked || x.Repeat ? "static " : "") +
                                (x.Status ? "done " : "") +
                                (preview.includes(x.ID) ? "proposed" : "")
                              }
                              style={{
                                top,
                                height: continuous ? h : h < 20 ? h : h - 2,
                                paddingInline: h < 20 ? 2 : undefined,
                                color,
                                backgroundColor: color + "22",
                                left:
                                  "calc(" + (lane * 100) / total + "% + 4px)",
                                width: "calc(" + 100 / total + "% - 8px)",
                              }}
                              onPointerDown={(e) => begin(e, x)}
                              onClick={(e) => {
                                e.stopPropagation();
                                if (!moved.current || !e.detail) edit(x);
                                moved.current = false;
                              }}
                            >
                              <span
                                className="blockLabel"
                                style={
                                  h < 18
                                    ? {
                                        transform:
                                          "translateY(" +
                                          (Math.max(
                                            sheet.grid + 9,
                                            Math.min(
                                              sheet.grid + sheet.height - 9,
                                              top + h / 2,
                                            ),
                                          ) -
                                            (top + h / 2)) +
                                          "px)",
                                      }
                                    : undefined
                                }
                              >
                                <b>
                                  {continued && (
                                    <span aria-hidden="true">↳ </span>
                                  )}
                                  {x.Status == "done" && <Check />}
                                  {x.Title}
                                  {continues && (
                                    <span aria-hidden="true"> ↘</span>
                                  )}
                                </b>
                                <small>
                                  {stamp(x.Start)} – {endLabel}
                                  {x.Category && view == "Day"
                                    ? "   ·   " + x.Category
                                    : ""}
                                </small>
                              </span>
                              <em>
                                {x.Repeat && <Repeat2 />}
                                {x.Protected && <LockKeyhole />}
                              </em>
                              {!locked && !x.Repeat && !continues && (
                                <i title="Resize" />
                              )}
                            </motion.button>
                          );
                        }),
                  )}
                </AnimatePresence>
                {current && (
                  <div className="now" style={{ top: current.grid + clockY }}>
                    {continuous && (
                      <span
                        style={{
                          top:
                            Math.max(
                              13,
                              Math.min(current.height - 13, clockY),
                            ) - clockY,
                        }}
                      >
                        {now.toFormat(fmt)}
                      </span>
                    )}
                  </div>
                )}
              </div>
            );
          })}
        </div>
      </div>
    </div>
  );
}
