import assert from "node:assert/strict";
import test from "node:test";
import { bad, esc, flag, land, size, why } from "../static/js/format.js";

test("what strangers write is not HTML", () => {
  assert.equal(esc(`<img src=x onerror="a('b')">&`), "&#60;img src=x onerror=&#34;a(&#39;b&#39;)&#34;&#62;&#38;");
});
test("a flag needs a country", () => {
  assert.equal(flag("NL"), "🇳🇱");
  for (const x of ["", undefined, "<b>", "nl"]) assert.equal(flag(x), "");
  assert.equal(land("??"), "somewhere");
});
test("sizes and answers", () => {
  assert.equal(size(999), "999 B");
  assert.equal(size(5.1e9), "5.1 GB");
  assert.equal(why(502), "The service failed");
  assert.equal(why(501), "Not supported");
  assert.ok(bad(0) && bad(404) && !bad(302));
});
