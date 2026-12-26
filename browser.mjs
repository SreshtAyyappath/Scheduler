import { chromium } from "playwright";
import { readFileSync, mkdirSync, mkdtempSync, rmSync } from "node:fs";
import { randomBytes } from "node:crypto";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { execFileSync, spawn } from "node:child_process";
import assert from "node:assert/strict";
import { setTimeout as pause } from "node:timers/promises";

const temp = mkdtempSync(join(tmpdir(), "scheduler-test-"));
const origin = "http://127.0.0.1:18787";
let app, browser;
try {
  browser = await chromium.launch();
  const env = {
    ...process.env,
    DEV_FILE: join(temp, "db"),
    DATABASE_URL: "",
    MASTER_KEY_1: randomBytes(32).toString("hex"),
    KEY_VERSION: "1",
    LISTEN: "127.0.0.1:18787",
    ORIGIN: origin,
    EXECUTE_ORIGIN: "",
  };
  const binary = join(temp, "scheduler");
  execFileSync("go", ["build", "-o", binary, "."]);
  const invites = [0, 1].map(() =>
    execFileSync(binary, ["invite"], { env, encoding: "utf8" }).trim(),
  );
  app = spawn(binary, [], { env, stdio: "ignore" });
  for (let i = 0; i < 100; i++) {
    if (
      await fetch(origin + "/health")
        .then((r) => r.ok)
        .catch(() => false)
    )
      break;
    await pause(100);
  }
  assert.equal(app.exitCode, null);
  mkdirSync("screenshots", { recursive: true });
  for (const mobile of [false, true]) {
    const context = await browser.newContext({
      viewport: mobile
        ? { width: 390, height: 844 }
        : { width: 1440, height: 960 },
      isMobile: mobile,
      hasTouch: mobile,
      timezoneId: "Asia/Kolkata",
    });
    const page = await context.newPage();
    await page.clock.setFixedTime(new Date("2031-02-03T05:00:00Z"));
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.goto(invites[Number(mobile)]);
    await page.getByLabel("Username").fill(mobile ? "Mobile" : "Desktop");
    await page.getByLabel("Password").fill(randomBytes(16).toString("hex"));
    await page.getByText("Accept invitation").click();
    await page.locator(".column").waitFor();
    await page.evaluate(async () => {
      let version = 0;
      for (const [Title, h, m, d, Color, Flexible] of [
        ["Planning", 9, 0, 60, 3, false],
        ["Exercise", 17, 0, 45, 2, true],
        ["Deep work", 10, 0, 90, 1, true],
        ["Team sync", 11, 0, 45, 5, false],
        ["Lunch", 12, 15, 60, 2, false],
        ["Gaming", 15, 20, 60, 4, true],
        ["Reading", 16, 30, 20, 4, true],
        ["Weekend", 9, 0, 90, 8, true],
      ]) {
        const Start = +new Date(2031, 1, Title == "Weekend" ? 8 : 3, h, m);
        const Item = {
          ID: crypto.randomUUID(),
          Kind: "event",
          Start,
          End: Start + d * 60000,
          Zone: "Asia/Kolkata",
          Title,
          Color,
          Flexible,
          Min: 10,
          Minutes: d,
          Priority: 3,
          Frequency: 1,
        };
        const r = await fetch("/api/put", {
          method: "POST",
          headers: { "X-Scheduler": "1", "Content-Type": "application/json" },
          body: JSON.stringify({ Version: version++, Item }),
        });
        if (!r.ok) throw Error(await r.text());
      }
    });
    await page.reload();
    await page.locator(".block").first().waitFor();
    const rect = async (title) =>
      page.locator(".block").filter({ hasText: title }).boundingBox();
    const a = await rect("Deep work"),
      b = await rect("Team sync");
    assert.ok(a.x + a.width <= b.x && a.height > b.height);
    for (const name of ["Day", "Week", "Month"]) {
      await page.locator("nav").getByText(name).click();
      await page.waitForTimeout(150);
      assert.equal(
        await page.evaluate(() => document.body.scrollWidth <= innerWidth),
        true,
      );
      await page.screenshot({
        path:
          "screenshots/" +
          (mobile ? "mobile" : "desktop") +
          "-" +
          name +
          ".png",
      });
    }
    await page.locator("nav").getByText("Day").click();
    const originalTop = await page
      .locator(".block")
      .filter({ hasText: "Exercise" })
      .evaluate((el) => el.style.top);
    // Hold the actual completion frame, leaving the earlier commit readable.
    await page.evaluate(() => {
      const fetch = window.fetch.bind(window);
      window.fetch = async (input, init) => {
        const response = await fetch(input, init);
        if (input !== "/api/chat" || !response.ok) return response;
        const raw = await response.text(),
          split = raw.indexOf("event: assistant.completed");
        window.calendarEvents = raw.slice(0, split);
        if (split <= 0) return new Response(raw, { headers: response.headers });
        return new Response(
          new ReadableStream({
            start(c) {
              const enc = new TextEncoder();
              c.enqueue(enc.encode(raw.slice(0, split)));
              window.releaseCompletion = () => {
                c.enqueue(enc.encode(raw.slice(split)));
                c.close();
                delete window.releaseCompletion;
              };
            },
          }),
          { headers: { "Content-Type": "text/event-stream" } },
        );
      };
    });
    const read = async () =>
      page.evaluate(async () =>
        (
          await fetch("/api/read", {
            method: "POST",
            headers: { "X-Scheduler": "1", "Content-Type": "application/json" },
            body: "{}",
          })
        ).json(),
      );
    const initial = await read();
    const disk = () =>
      JSON.parse(readFileSync(join(temp, "db"), "utf8")).Users[initial.User]
        .Cal;
    const send = async (text) => {
      await page.getByLabel("Message assistant").fill(text);
      await page.getByLabel("Send message").click();
    };
    await page.getByLabel("Toggle assistant").click();
    await send("i have movie at 5 pm bro");
    const movie = page.locator(".block").filter({ hasText: /movie/i });
    await movie.waitFor();
    assert.equal(await movie.evaluate((el) => el.style.top), originalTop);
    const exercise = page.locator(".block").filter({ hasText: "Exercise" });
    assert.notEqual(await exercise.evaluate((el) => el.style.top), originalTop);
    assert.ok(await page.getByLabel("Stop generation").isVisible());
    assert.equal(
      disk().Data.Items.find((x) => /movie/i.test(x.Title)).Start,
      initial.Data.Items.find((x) => x.Title === "Exercise").Start,
    );
    for (const title of ["Gaming", "Reading"])
      assert.deepEqual(
        disk().Data.Items.find((x) => x.Title === title),
        initial.Data.Items.find((x) => x.Title === title),
      );
    await page.evaluate(() => window.releaseCompletion());
    await page.getByLabel("Stop generation").waitFor({ state: "hidden" });
    await send("Undo that.");
    await movie.waitFor({ state: "detached" });
    assert.equal(await exercise.evaluate((el) => el.style.top), originalTop);
    assert.deepEqual(disk().Data.Items, initial.Data.Items);
    await page.evaluate(() => window.releaseCompletion());
    await page.getByLabel("Stop generation").waitFor({ state: "hidden" });
    await send("I have a movie at 11 AM");
    await page.getByLabel("Stop generation").waitFor({ state: "hidden" });
    assert.equal(await page.evaluate(() => window.calendarEvents), "");
    assert.deepEqual(disk().Data.Items, initial.Data.Items);
    assert.equal(await movie.count(), 0);
    await page.getByLabel("Close assistant").click();
    if (mobile) {
      await page.locator(".block").first().tap();
      await page.getByLabel("Title").fill("Updated by touch");
      await page.getByText("Save", { exact: true }).tap();
      await page.locator(".block").getByText("Updated by touch").waitFor();
      const col = await page.locator(".column").boundingBox();
      const midnight = await page.locator(".dayBoundary").nth(3).boundingBox();
      await page.touchscreen.tap(
        col.x + 50,
        midnight.y + midnight.height + 76 * 13.5,
      );
      await page.getByLabel("Title").fill("Touch test");
      await page.getByText("Save", { exact: true }).tap();
      await page.locator(".block").getByText("Touch test").waitFor();
    }
    if (mobile) await page.getByLabel("Toggle sidebar").click();
    await page.getByRole("button", { name: "Goals", exact: true }).click();
    await page
      .getByLabel("What do you want to achieve?")
      .fill(readFileSync("testdata/life.txt", "utf8").trim());
    const size = mobile ? "mobile" : "desktop";
    await page.screenshot({ path: "screenshots/" + size + "-goals.png" });
    await page.getByText("Preview plan", { exact: true }).click();
    await page
      .getByLabel(/When are you thinking/)
      .fill("Probably late January, not booked yet");
    await page.locator("dialog").getByText("Continue", { exact: true }).click();
    await page.locator(".idea").first().waitFor();
    assert.equal(await page.locator(".idea").count(), 6);
    await page.screenshot({ path: "screenshots/" + size + "-review.png" });
    assert.match(
      await page.locator(".idea").first().innerText(),
      /deadline open/,
    );
    await page.locator("dialog").getByText("Accept", { exact: true }).click();
    await page.locator(".composer").waitFor();
    if (mobile) await page.getByLabel("Toggle sidebar").click();
    await page.getByRole("button", { name: "Goals", exact: true }).click();
    await page.locator("dialog .entry").first().waitFor();
    assert.equal(await page.locator("dialog .entry").count(), 6);
    assert.deepEqual(errors, []);
    await context.close();
  }
} finally {
  if (app) app.kill();
  if (browser) await browser.close();
  rmSync(temp, { recursive: true, force: true });
}
