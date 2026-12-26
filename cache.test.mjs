import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";
import assert from "node:assert/strict";
import test from "node:test";

test("navigation prefers current HTML, falls back offline and ignores API traffic", async () => {
  const origin = "http://localhost:8787";
  const self = {};
  let offline = false;
  runInNewContext(readFileSync("dist/sw.js", "utf8"), {
    self,
    URL,
    location: { origin },
    caches: {
      match: async (key) => {
        assert.equal(key, "/");
        return "installed";
      },
    },
    fetch: async (_, options) => {
      assert.equal(options.cache, "no-store");
      if (offline) throw Error("offline");
      return "latest";
    },
  });
  function request(path, method = "GET", mode = "navigate") {
    let result;
    self.onfetch({
      request: { url: origin + path, method, mode },
      respondWith: (value) => {
        result = value;
      },
    });
    return result;
  }
  assert.equal(await request("/"), "latest");
  assert.equal(await request("/?goals=latest"), "latest");
  offline = true;
  assert.equal(await request("/"), "installed");
  assert.equal(request("/api/read", "POST", "cors"), undefined);
  assert.equal(request("/health"), undefined);
});
