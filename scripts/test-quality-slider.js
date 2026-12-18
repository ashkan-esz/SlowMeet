// Checks web/js/quality-slider.js: the phone Upload quality slider's step
// arithmetic, and that the switch and slider write the hidden <select> with
// the change event app.js listens for.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const slider = require("../web/js/quality-slider.js");

const {clampToEnabled, nearestIndex, modeFor, valueText, optionName} = slider;

// Steps the server rules out cannot be reached: the thumb stops at the
// highest allowed step below, or the lowest allowed one.
const allowedToHigh = [true, true, true, true, false, false];
assert.equal(clampToEnabled(5, allowedToHigh), 3, "a step past the limit falls back to the limit");
assert.equal(clampToEnabled(2, allowedToHigh), 2, "an allowed step stays");
assert.equal(clampToEnabled("4", allowedToHigh), 3, "the range input's string value is accepted");
assert.equal(clampToEnabled(0, [false, true, true]), 1, "with nothing allowed below, the lowest allowed step");
assert.equal(clampToEnabled(9, [true, true]), 1, "out-of-range indexes are kept inside the levels");
assert.equal(clampToEnabled(1, []), 0);

// The slider rests on the level nearest a bitrate; a tie keeps the lower one.
assert.equal(nearestIndex([90, 180, 400, 650], 380), 2);
assert.equal(nearestIndex([10, 20], 15), 0, "a tie keeps the cheaper level");
assert.equal(nearestIndex([10, 20], 0), -1, "no figure, no position");
assert.equal(nearestIndex([undefined, 20], 5), 1, "levels without a figure are skipped");

const levels = ["very-slow", "slow", "normal", "high", "very-good", "ultra"];
assert.equal(modeFor("auto", levels), "auto");
assert.equal(modeFor("normal", levels), "level");
assert.equal(modeFor("custom", levels), "other");
assert.equal(modeFor("custom-fixed", levels), "other");

assert.equal(valueText("Normal", "up to 56 kB/s"), "Normal · up to 56 kB/s");
assert.equal(valueText("Automatic · High", ""), "Automatic · High");
assert.equal(optionName({textContent: "Ultra (server limit)"}), "Ultra");

// The markup the page ships has every part attach() looks for, for both
// sliders, and the Custom note only on the camera one.
const html = fs.readFileSync(path.join(__dirname, "../web/index.html"), "utf8");
for (const id of ["profile-slider", "audio-quality-slider"]) {
  const start = html.indexOf(`id="${id}"`);
  assert.ok(start > 0, `${id} is in the page`);
  const block = html.slice(start, html.indexOf("</div><", html.indexOf("data-quality-detail", start)));
  for (const part of ["data-quality-auto", "data-quality-range", "data-quality-ticks", "data-quality-name", "data-quality-detail"]) {
    assert.ok(block.includes(part), `${id} has ${part}`);
  }
}
assert.ok(html.includes('id="profile-adapt"'), "the Adapt to network switch is in the page");
assert.ok(html.indexOf('src="/js/quality-slider.js"') < html.indexOf('src="/js/app.js"'), "the slider loads before app.js");

// attach(): a minimal DOM stand-in, enough for the switch and slider to
// drive a select the way the choice row does.
class FakeNode {
  constructor(attrs = {}) {
    this.attrs = {...attrs};
    this.children = [];
    this.listeners = {};
    this.dataset = {};
    this.style = {setProperty: (name, value) => { this.style[name] = value; }, removeProperty: (name) => { delete this.style[name]; }};
    this.classList = {toggle: () => {}};
    this.textContent = "";
    this.hidden = false;
  }
  append(child) { this.children.push(child); }
  addEventListener(type, listener) { (this.listeners[type] ||= []).push(listener); }
  dispatchEvent(event) { for (const listener of this.listeners[event.type] || []) listener(event); }
  setAttribute(name, value) { this.attrs[name] = String(value); }
  getAttribute(name) { return this.attrs[name] ?? null; }
  querySelector(selector) { return this.parts[selector.slice(1, -1)]; }
}
globalThis.document = {createElement: () => new FakeNode()};
globalThis.window = globalThis;
globalThis.Event = class { constructor(type) { this.type = type; } };

const options = ["auto", ...levels, "custom"].map((value, index) => ({
  value,
  textContent: value,
  title: index > 0 && index <= levels.length ? `up to ${index} kB/s` : "",
  disabled: value === "ultra"
}));
const select = new FakeNode();
select.options = options;
select.value = "auto";
Object.defineProperty(select, "selectedOptions", {get: () => options.filter((option) => option.value === select.value)});
const changes = [];
select.addEventListener("change", () => changes.push(select.value));

const container = new FakeNode();
const autoSwitch = new FakeNode();
const range = new FakeNode();
container.parts = {
  "data-quality-auto": autoSwitch,
  "data-quality-range": range,
  "data-quality-ticks": new FakeNode(),
  "data-quality-name": new FakeNode(),
  "data-quality-detail": new FakeNode(),
  "data-quality-note": new FakeNode()
};
const sync = slider.attach(container, {select, levels});
sync({automaticIndex: 3});
assert.equal(autoSwitch.checked, true, "Automatic is on under auto");
assert.equal(range.value, "3", "the slider rests on Automatic's level");
assert.equal(container.dataset.mode, "auto");

range.value = "2";
range.dispatchEvent(new Event("input"));
assert.equal(range.getAttribute("aria-valuetext"), "normal · up to 3 kB/s", "dragging previews the level and its estimate");
range.dispatchEvent(new Event("change"));
assert.deepEqual(changes, ["normal"], "letting go chooses the level through the select's change event");
assert.equal(autoSwitch.checked, false, "choosing a level turns Automatic off");

range.value = "5";
range.dispatchEvent(new Event("input"));
assert.equal(range.value, "4", "the step the server rules out is not reachable");
range.dispatchEvent(new Event("change"));
assert.equal(select.value, "very-good");

autoSwitch.checked = true;
autoSwitch.dispatchEvent(new Event("change"));
assert.equal(select.value, "auto", "the switch turns Automatic back on");
autoSwitch.checked = false;
sync({automaticIndex: 1});
autoSwitch.checked = false;
autoSwitch.dispatchEvent(new Event("change"));
assert.equal(select.value, "slow", "turning Automatic off keeps the level it was sending");

select.value = "custom";
sync({otherIndex: 2});
assert.equal(container.dataset.mode, "other");
assert.equal(container.parts["data-quality-note"].hidden, false, "Custom shows the note pointing to Advanced");
assert.equal(range.value, "2");

// Screen sharing purposes: each sets the frame rate ceiling and leaves the
// bitrate to Automatic; limits set another way match no purpose.
const {SCREEN_PURPOSES, screenPurposeFor} = slider;
assert.deepEqual(Object.keys(SCREEN_PURPOSES), ["auto", "text", "balanced", "motion"]);
assert.equal(screenPurposeFor("auto", "auto"), "auto");
assert.equal(screenPurposeFor("5", "auto"), "text");
assert.equal(screenPurposeFor("15", "auto"), "balanced");
assert.equal(screenPurposeFor("30", "auto"), "motion");
assert.equal(screenPurposeFor("10", "auto"), "", "a frame rate no purpose uses matches none");
assert.equal(screenPurposeFor("30", "600"), "", "a set bitrate matches none");
const screenFpsOptions = [...html.match(/<select id="screen-fps-cap"[\s\S]*?<\/select>/)[0].matchAll(/value="([^"]+)"/g)].map((m) => m[1]);
for (const purpose of Object.values(SCREEN_PURPOSES)) {
  assert.ok(screenFpsOptions.includes(purpose.fps), `screen frame rate ${purpose.fps} is an option of #screen-fps-cap`);
}
for (const key of Object.keys(SCREEN_PURPOSES)) assert.match(html, new RegExp(`data-purpose="${key}"`), `#screen-purpose has a ${key} button`);

// Level colours run red (0) at the lowest step to green (140) at the top.
const {levelHue} = slider;
assert.equal(levelHue(0, 6), 0);
assert.equal(levelHue(5, 6), 140);
assert.equal(levelHue(2, 6), 56);
assert.equal(levelHue(9, 6), 140, "an index past the end is the top colour");
assert.equal(levelHue(0, 1), 140, "a single step is green");

console.log("quality slider ok");
