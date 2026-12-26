const { JSDOM } = require("jsdom"),
  fs = require("fs"),
  assert = require("node:assert/strict");
const pause = (ms) => new Promise((r) => setTimeout(r, ms));
async function wait(f) {
  for (let n = 0; n < 150; n++) {
    if (f()) return;
    await pause(15);
  }
  assert.ok(f(), f.toString());
}
const lines = require("node:readline")
  .createInterface({ input: process.stdin })
  [Symbol.asyncIterator]();
async function run(width) {
  const w = new JSDOM('<div id="root"></div>', {
    url: "https://scheduler.test/",
    runScripts: "outside-only",
    pretendToBeVisual: true,
  }).window;

  const games = process.env.SATURDAY_GAMES === "1";
  if (games) w.Date.now = () => Date.parse("2026-12-26T14:00Z");
  const change = process.env.CHANGE_PLAN === "1";
  let tick;
  if (change) {
    w.Date.now = () => Date.parse("2026-12-25T23:48:26Z");
    const interval = w.setInterval.bind(w);
    w.setInterval = (fn, n, ...args) => {
      if (n === 15000) tick = fn;
      return interval(fn, n, ...args);
    };
  }
  const night = process.env.NIGHT_REPLAN === "1";
  if (night) w.Date.now = () => Date.parse("2026-12-25T23:26:37Z");
  w.innerWidth = width;
  w.HTMLDialogElement.prototype.showModal = function () {
    this.setAttribute("open", "");
  };
  w.HTMLDialogElement.prototype.close = function () {
    this.removeAttribute("open");
  };
  w.matchMedia = () => ({
    matches: false,
    addListener() {},
    addEventListener() {},
    removeEventListener() {},
    removeListener() {},
  });
  w.crypto.randomUUID = require("crypto").randomUUID;
  w.AbortSignal = AbortSignal;
  w.AbortController = AbortController;
  let confirmations = 0;
  w.confirm = () => {
    confirmations++;
    return false;
  };
  w.TextDecoder = TextDecoder;
  let finish,
    received,
    held = 0;
  w.fetch = async (path, opt) => {
    const op = path.split("/").pop();
    process.stdout.write(
      JSON.stringify({
        op,
        accept: opt.headers?.Accept,
        body: JSON.parse(opt.body),
      }) + "\n",
    );
    const { value } = await lines.next();
    if (op === "test" && value?.startsWith("502 "))
      return Response.json(JSON.parse(value.slice(4)), { status: 502 });
    if (!value || !value.startsWith("200 "))
      throw Error("handler " + op + " " + value);
    const data = JSON.parse(value.slice(4));
    if (typeof data === "string" && data.startsWith("event: ")) {
      const split = data.indexOf("event: assistant.completed");
      if (held++ === 2 && !games)
        return new Response(data.slice(0, 10), {
          headers: { "Content-Type": "text/event-stream" },
        });
      if ((held > 2 && !games) || split === 0)
        return new Response(data, {
          headers: { "Content-Type": "text/event-stream" },
        });
      assert.ok(split > 0);
      return new Response(
        new ReadableStream({
          start(c) {
            const bytes = new TextEncoder().encode(data.slice(0, split));
            console.error(
              "commit frame to DOM bridge ms",
              Date.now() - JSON.parse(data.split("\n")[1].slice(6)).sent,
            );
            received = performance.now();
            c.enqueue(bytes.slice(0, 21));
            c.enqueue(bytes.slice(21));
            c.enqueue(bytes);
            const stale = JSON.parse(data.split("\n")[1].slice(6));
            stale.state.Version--;
            stale.state.Data.Items = [];
            c.enqueue(
              new TextEncoder().encode(
                "event: calendar.updated\ndata: " +
                  JSON.stringify(stale) +
                  "\n\n",
              ),
            );
            finish = () => {
              c.enqueue(new TextEncoder().encode(data.slice(split)));
              c.close();
            };
          },
        }),
        { headers: { "Content-Type": "text/event-stream" } },
      );
    }
    return Response.json(data);
  };
  const $ = (q) => w.document.querySelector(q),
    all = (q) => Array.from(w.document.querySelectorAll(q));
  const button = (label) =>
    all("button").find(
      (b) =>
        b.textContent.trim() == label || b.getAttribute("aria-label") == label,
    );
  const click = async (b) => {
    await wait(() => button(b));
    button(b).click();
    await pause(35);
  };
  const set = (el, value) => {
    Object.getOwnPropertyDescriptor(
      Object.getPrototypeOf(el),
      "value",
    ).set.call(el, value);
    el.dispatchEvent(new w.Event("input", { bubbles: true }));
  };
  const bridge = w.fetch;
  if (process.env.LARGE_CALENDAR !== "1")
    w.fetch = async () => {
      throw new TypeError("offline");
    };
  const boot = performance.now();
  w.eval(
    fs.readFileSync(
      "dist/assets/" +
        fs.readdirSync("dist/assets").find((n) => n.endsWith(".js")),
      "utf8",
    ),
  );
  if (process.env.LARGE_CALENDAR === "1") {
    await wait(() => $(".column"));
    const day = performance.now();
    button("Month").click();
    await wait(() => all(".month>div").length === 42);
    const month = performance.now();
    console.error({
      width,
      bootToDayMs: Math.round(day - boot),
      switchToMonthMs: Math.round(month - day),
      heapMiB: Math.round(process.memoryUsage().heapUsed / 1048576),
    });
    w.close();
    return;
  }
  await wait(() => button("Retry connection"));
  assert.match($('[role="alert"]').textContent, /reach Scheduler/);
  w.fetch = bridge;
  await click("Retry connection");
  if (change || games) {
    const read = async () => (await bridge("/api/read", { body: "{}" })).json();
    const plans = (id) => all(".block").filter((el) => el.dataset.event === id);
    const before = await read();
    await click("Toggle assistant");
    if (games) {
      const original = plans("Exercise")[0].style.top;
      set(
        $(".assistant textarea[aria-label]"),
        "dude want to play video games at 5 pm dude pls",
      );
      await click("Send message");
      await wait(() =>
        all(".block").some((el) => el.textContent.includes("Video games")),
      );
      const saved = await read();
      assert.equal(saved.Version, before.Version + 1);
      const game = saved.Data.Items.find((x) => x.Title === "Video games");
      assert.equal(game.Start, Date.parse("2026-12-26T17:00Z"));
      assert.equal(game.End, Date.parse("2026-12-26T18:00Z"));
      assert.equal(saved.Messages.length, 1);
      assert.doesNotMatch(
        saved.Messages[0].Answer,
        /positive interval|Uncommitted first attempt/,
      );
      assert.equal(plans(game.ID)[0].style.top, original);
      assert.equal(
        saved.Data.Items.find((x) => x.ID === "Exercise").Start,
        game.End,
      );
      assert.notEqual(plans("Exercise")[0].style.top, original);
      assert.ok(button("Stop generation"));
      finish();
      await wait(() => button("Send message"));
      assert.ok(
        $(".assistant article").textContent.includes(
          "Enjoy the games at five. Your workout is at six.",
        ),
      );
      await click("Close assistant");
      $("button[title=Undo]").click();
      await wait(() => !plans(game.ID).length);
      assert.deepEqual((await read()).Data, before.Data);
      finish();
      await wait(() => $("main").getAttribute("aria-busy") === "false");
      await click("Toggle assistant");
      set(
        $(".assistant textarea[aria-label]"),
        "actually missed exercise, move it to 8 tomorrow morning",
      );
      await click("Send message");
      await wait(
        () =>
          plans("Exercise").length === 1 &&
          plans("Exercise")[0].style.top !== original,
      );
      assert.ok(button("Stop generation"));
      const moved = (await read()).Data.Items.find((x) => x.ID === "Exercise");
      assert.equal(moved.Start, Date.parse("2026-12-27T08:00Z"));
      assert.equal(moved.End - moved.Start, 45 * 60000);
      assert.equal(moved.Notes, before.Data.Items[0].Notes);
      finish();
      await wait(() =>
        $(".assistant").textContent.includes("Tomorrow at 8 works."),
      );
      console.error(
        "Saturday games, exercise, undo and missed workout passed",
        width,
      );
      w.close();
      return;
    }
    set(
      $(".assistant textarea[aria-label]"),
      "na sleep at like 2 am today, gonna play some games actually maybe now",
    );
    await click("Send message");
    await wait(() => plans("Gaming").length === 2 && !plans("Movie").length);
    assert.ok(button("Stop generation"));
    const saved = await read();
    assert.equal(saved.Version, before.Version + 1);
    assert.equal(
      saved.Data.Items.find((x) => x.ID === "Gaming").Start,
      Date.parse("2026-12-25T23:48Z"),
    );
    assert.equal(
      saved.Data.Items.find((x) => x.ID === "Exercise").End,
      Date.parse("2026-12-25T23:48Z"),
    );
    finish();
    await wait(() => button("Send message"));
    await click("Close assistant");
    const divider = all(".dayBoundary")[4],
      top = parseFloat(divider.style.top),
      bottom = top + parseFloat(divider.style.height);
    for (const [when, side] of [
      ["2026-12-25T23:59:00Z", -1],
      ["2026-12-26T00:01:00Z", 1],
    ]) {
      w.Date.now = () => Date.parse(when);
      tick();
      await pause(55);
      const line = parseFloat($(".now").style.top);
      assert.ok(
        Math.abs(line - (side === -1 ? top : bottom) - (side * 76) / 60) < 0.01,
      );
      const label = line + parseFloat($(".now span").style.top);
      assert.ok(side === -1 ? label <= top - 12 : label >= bottom + 12);
    }
    $("button[title=Undo]").click();
    await wait(
      () => plans("Movie").length === 2 && plans("Gaming").length === 1,
    );
    assert.deepEqual((await read()).Data, before.Data);
    finish();
    console.error("change of mind and midnight clock passed", width);
    w.close();
    return;
  }
  if (!night) await click("Next");
  $("header .primary").click();
  await wait(() => $("dialog input"));
  set($("dialog input"), "Exercise");
  const start = $('dialog input[type="datetime-local"]');
  set(start, (night ? "2026-12-25T" : start.value.slice(0, 11)) + "17:00");
  set(
    all('dialog input[type="datetime-local"]')[1],
    start.value.slice(0, 11) + (night ? "19:00" : "17:45"),
  );
  assert.ok(
    !w.document.querySelector("dialog").textContent.includes("Flexible"),
  );
  await click("Save");
  await wait(() => $(".block"));
  for (const [title, begin, end] of [
    ["Gaming", "15:20", "16:20"],
    ["Reading", "16:30", "16:50"],
  ]) {
    $("header .primary").click();
    await wait(() => $("dialog input"));
    set($("dialog input"), title);
    const [a, b] = all('dialog input[type="datetime-local"]');
    set(a, (night ? "2026-12-25T" : a.value.slice(0, 11)) + begin);
    set(b, a.value.slice(0, 11) + end);
    await click("Save");
    await wait(() => !$("dialog[open]"));
  }
  const block = (title) =>
    all(".block").find((el) => el.textContent.includes(title));
  const originalTop = block("Exercise").style.top;
  const before = await (await bridge("/api/read", { body: "{}" })).json();
  await click("Toggle assistant");
  const viewport = $(".scroll");
  const midnight = Number.parseFloat(all(".dayBoundary")[3].style.top);
  const initialScroll = midnight + (night ? 22 * 76 : 720);
  viewport.scrollTop = initialScroll;
  set(
    $(".assistant textarea[aria-label]"),
    night
      ? "hey so i want to watch like a 2 hour movie and study a bit and exercise a bit and sleep at 2 am"
      : "dude i had to watch a movie at 5 pm",
  );
  const rendered = new Promise((resolve) => {
    const observer = new w.MutationObserver(() => {
      if (block("Movie")) {
        observer.disconnect();
        resolve(performance.now() - received);
      }
    });
    observer.observe(w.document.body, { childList: true, subtree: true });
  });
  await click("Send message");
  await wait(() => block("Movie"));
  console.error(
    "calendar event to React DOM ms",
    width,
    (await rendered).toFixed(1),
  );
  assert.ok(button("Stop generation"));
  assert.equal(viewport.scrollTop, initialScroll);
  if (night) {
    assert.ok(block("GRE study") && block("Sleep"));
    assert.notEqual(block("Exercise").style.top, originalTop);
    const saved = await (await bridge("/api/read", { body: "{}" })).json();
    assert.equal(saved.Version, before.Version + 1);
    const movie = saved.Data.Items.find((x) => x.Title === "Movie");
    assert.equal(movie.Start, Date.parse("2026-12-25T23:46Z"));
    assert.equal(movie.End, Date.parse("2026-12-26T01:46Z"));
    finish();
    await wait(() =>
      $(".assistant").textContent.includes(
        "You can sleep at 2 and study tomorrow.",
      ),
    );
    const article = $(".assistant article").cloneNode(true);
    article.querySelector("details").remove();
    assert.doesNotMatch(
      article.textContent,
      /Unverified claim|test diagnostic|Moved Exercise|Added Movie/,
    );
    await click("Close assistant");
    const crossing = block("Movie");
    assert.equal(crossing.dataset.event, movie.ID);
    const segments = all(".block").filter(
      (el) => el.dataset.event === movie.ID,
    );
    const divider = all(".dayBoundary")[4];
    assert.equal(divider.textContent, "Saturday, Dec 26");
    assert.equal(segments.length, 2);
    const position = (el) => parseFloat(el.style.top),
      height = (el) => parseFloat(el.style.height);
    assert.ok(Math.abs(height(segments[0]) + height(segments[1]) - 152) < 0.01);
    assert.ok(
      Math.abs(
        position(segments[0]) + height(segments[0]) - position(divider),
      ) < 0.01,
    );
    assert.equal(position(segments[1]), position(divider) + height(divider));
    assert.equal(segments[1].dataset.continuation, "true");
    assert.ok(
      !segments[0].querySelector("i") && segments[1].querySelector("i"),
    );
    assert.equal(
      all(".block").filter((el) => el.dataset.event === movie.ID).length,
      2,
    );
    assert.match(crossing.title, /Dec 26/);
    const scrollToDay = async (index, date) => {
      viewport.scrollTop =
        Number.parseFloat(all(".dayBoundary")[index].style.top) + 10;
      viewport.dispatchEvent(new w.Event("scroll"));
      await wait(() => $("header h1").textContent.includes(date));
    };
    await scrollToDay(4, "26");
    assert.equal(block("Movie"), crossing);
    await scrollToDay(5, "27");
    await wait(() => Math.abs(viewport.scrollTop - midnight - 10) < 1);
    await scrollToDay(1, "25");
    assert.equal(block("Movie"), crossing);
    await scrollToDay(4, "26");
    $("button[title=Undo]").click();
    await wait(() => !block("Movie") && !block("Wind down"));
    await click("Previous");
    await wait(() => block("Exercise")?.style.top === originalTop);
    finish();
    await wait(() => block("Exercise")?.querySelector("i"));
    // Drag the end across the separator. Only elapsed time changes duration.
    w.HTMLElement.prototype.setPointerCapture = () => {};
    const pointer = async (el, name, y) => {
      el.dispatchEvent(
        new w.MouseEvent(name, { bubbles: true, clientY: y, button: 0 }),
      );
      await pause(45);
    };
    viewport.scrollTop = midnight + height(divider) + 16 * 76;
    await pointer(
      block("Exercise").querySelector("i"),
      "pointerdown",
      3 * 76 - 2,
    );
    await pointer(viewport, "pointermove", 8.25 * 76 + height(divider) - 2);
    await pointer(viewport, "pointerup", 8.25 * 76 + height(divider) - 2);
    await wait(
      () =>
        all(".block").filter((el) => el.textContent.includes("Exercise"))
          .length === 2,
    );
    const resized = (
      await (await bridge("/api/read", { body: "{}" })).json()
    ).Data.Items.find((x) => x.Title === "Exercise");
    assert.equal(resized.End, Date.parse("2026-12-26T00:15Z"));
    await pointer(block("Exercise"), "pointerdown", 76 + 5);
    await pointer(viewport, "pointermove", 8.5 * 76 + height(divider) + 5);
    await pointer(viewport, "pointerup", 8.5 * 76 + height(divider) + 5);
    const moved = (
      await (await bridge("/api/read", { body: "{}" })).json()
    ).Data.Items.find((x) => x.Title === "Exercise");
    assert.equal(moved.Start, Date.parse("2026-12-26T00:30Z"));
    assert.equal(moved.End - moved.Start, resized.End - resized.Start);
    console.error("overnight, undo, drag and resize passed", width);
    w.close();
    return;
  }
  assert.equal(block("Movie").style.top, originalTop);
  assert.notEqual(block("Exercise").style.top, originalTop);
  const saved = await (await bridge("/api/read", { body: "{}" })).json();
  for (const x of before.Data.Items.filter((x) => x.Title !== "Exercise"))
    assert.deepEqual(
      saved.Data.Items.find((y) => x.ID === y.ID),
      x,
    );
  assert.equal(
    saved.Data.Items.find((x) => x.Title === "Movie").Start,
    before.Data.Items[0].Start,
  );
  finish();
  await wait(() => $(".assistant").textContent.includes("made room for Movie"));
  set($(".assistant textarea[aria-label]"), "Undo that.");
  await click("Send message");
  await wait(() => !block("Movie"));
  assert.equal(block("Exercise").style.top, originalTop);
  assert.ok(button("Stop generation"));
  finish();
  await wait(() => button("Send message"));
  await click("Expand assistant");
  await click("New conversation");
  await wait(() => $(".assistant select[aria-label]"));
  const history = $(".assistant select[aria-label]");
  history.selectedIndex = 1;
  history.dispatchEvent(new w.Event("change", { bubbles: true }));
  await wait(() => $(".assistant").textContent.includes("made room for Movie"));
  await click("Close assistant");
  await click("OpenAI");
  for (const name of ["Exercise", "Reading", "Gaming"]) {
    block(name).click();
    await click("Delete");
    await wait(() => !block(name));
  }
  for (const name of ["Review", "Study"]) {
    $("header .primary").click();
    await wait(() => $("dialog input"));
    set($("dialog input"), name);
    await click("Save");
    await wait(() => !$("dialog[open]"));
  }
  await wait(() => all(".block").length === 2);
  assert.notEqual(all(".block")[0].style.left, all(".block")[1].style.left);
  assert.equal($(".block").style.height, "76px");
  $(".block").click();
  await wait(() => button("Delete"));
  assert.ok(button("Delete").classList.contains("danger"));
  set($("dialog input"), "Unfinished edit");
  await click("Close");
  assert.equal(confirmations, 0);
  assert.ok(!$("dialog[open]"));
  await click("Resume edit · Unfinished edit");
  assert.equal($("dialog input").value, "Unfinished edit");
  $("dialog").dispatchEvent(new w.Event("cancel", { cancelable: true }));
  await wait(() => !$("dialog[open]"));
  assert.equal(confirmations, 0);
  await click("Dismiss edit");
  await click("Week");
  assert.equal(all(width == 390 ? ".agenda>div" : ".column").length, 7);
  await click("Month");
  assert.equal(all(".month>div").length, 42);
  await click("Day");
  set($(".composer input"), "Schedule 45 minutes of reading");
  await click("Plan now");
  await click("Close assistant");
  await wait(() => all(".block").length === 3);
  $("button[title=Undo]").click();
  await wait(() => all(".block").length === 2);
  if (width === 390) await click("Toggle sidebar");
  await click("Goals");
  assert.ok($(".goalInput textarea"));
  assert.equal(all("dialog input").length, 0);
  set(
    $(".goalInput textarea"),
    "I have my GRE next month and want to exercise five times a week",
  );
  await click("Preview plan");
  await click("Skip for now");
  await wait(() => all(".idea").length === 2);
  await click("Adjust");
  assert.ok(!$("dialog details").open);
  set($('dialog input[type="number"]'), "35");
  await click("Update preview");
  await wait(() => $(".idea")?.textContent.includes("35 min"));
  await click("Remove");
  await wait(() => all(".idea").length === 1);
  await click("View calendar");
  await click("Accept");
  await wait(() => $(".composer"));
  $("button[title=Undo]").click();
  await pause(90);
  await click("Day");
  if (width === 390) await click("Toggle sidebar");
  await click("Goals");
  const original = fs.readFileSync("testdata/life.txt", "utf8").trim();
  set($(".goalInput textarea"), original);
  await click("Preview plan");
  await wait(() => button("Skip for now"));
  assert.ok($("dialog").textContent.includes(original));
  set($("dialog input"), "Probably late January, not booked yet");
  const send = w.fetch;
  w.fetch = async () =>
    Response.json(
      { error: "Please try again.", request_id: "584d260d12345678" },
      { status: 503 },
    );
  await click("Continue");
  await wait(() => $(".technical"));
  assert.equal($(".technical").open, false);
  assert.equal($(".technical code").textContent, "584d260d12345678");
  assert.equal(
    $("dialog input").value,
    "Probably late January, not booked yet",
  );
  w.fetch = send;
  await click("Continue");
  await wait(() => all(".idea").length === 6);
  assert.ok($("dialog").textContent.includes(original));
  assert.match($(".idea").textContent, /deadline open/);
  assert.ok(!$(".technical"));
  await click("Adjust");
  await click("Update preview");
  await wait(() => all(".idea").length === 6);
  assert.ok($("dialog").textContent.includes("Probably late January"));
  await click("View calendar");
  await click("Accept");
  await wait(() => $(".composer"));
  if (width === 390) await click("Toggle sidebar");
  await click("Goals");
  assert.equal(all("dialog .entry").length, 6);
  await click("Close");
  $("button[title=Undo]").click();
  await pause(100);
  await click("Day");
  if (width === 390) await click("Toggle sidebar");
  await click("Settings");
  assert.ok($("input[type=password]"));
  $("dialog summary").click();
  set(all("input[type=password]")[0], w.crypto.randomUUID());
  await click("Replace");
  w.confirm = () => true;
  await click("Test connection");
  await wait(() => $(".technical"));
  assert.ok(!$(".technical").open);
  assert.match($(".error").textContent, /exhausted API quota/);
  assert.match($(".technical").textContent, /req_example/);
  await click("Test connection");
  await wait(() => $("dialog").textContent.includes("82 API tokens"));
  assert.ok(!$(".technical"));
  set(all("input[type=password]")[1], w.crypto.randomUUID());
  await click("Connect");
  await wait(() => button("Disconnect"));
  await click("Close");
  if (width === 390) await click("Toggle sidebar");
  $(".links button:nth-child(2)").click();
  await click("Schedule");
  await wait(() => $("dialog input")?.value === "Ship release");
  await click("Save");
  await wait(() => all(".block").length === 3);
  assert.ok(all(".block b").some((b) => b.textContent === "Ship release"));
  w.close();
  console.error("passed width", width);
}
run(+process.env.WIDTH)
  .then(() => process.exit())
  .catch((e) => {
    console.error(e);
    process.exit(1);
  });
