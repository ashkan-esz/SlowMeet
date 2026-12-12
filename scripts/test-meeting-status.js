const assert = require("node:assert/strict");
const { createMeetingStatusRouter, createConnectionNotice } = require("../web/js/meeting-status.js");

function createRouter(inMeeting) {
  const joinStatus = { textContent: "" };
  const meetingStatus = { textContent: "", hidden: true };
  const router = createMeetingStatusRouter({
    joinStatus,
    meetingStatus,
    isInMeeting: () => inMeeting()
  });
  return { router, joinStatus, meetingStatus };
}

// Before the meeting starts, messages go to the join form status line.
let inMeeting = false;
let { router, joinStatus, meetingStatus } = createRouter(() => inMeeting);
router.show("Joining meeting…");
assert.equal(joinStatus.textContent, "Joining meeting…", "pre-join messages should reach the join form");
assert.equal(meetingStatus.hidden, true, "the in-meeting banner should stay hidden before joining");

// Once the meeting starts, messages go to the visible banner instead. The
// router checks dynamically, so the same call sites work across the
// join transition.
inMeeting = true;
router.show("Screen share unavailable: denied");
assert.equal(meetingStatus.textContent, "Screen share unavailable: denied", "mid-meeting messages should reach the banner");
assert.equal(meetingStatus.hidden, false, "the banner should become visible");
assert.equal(router.message, "Screen share unavailable: denied");

// Clearing hides the banner and empties it.
router.clear();
assert.equal(meetingStatus.hidden, true, "clear should hide the banner");
assert.equal(meetingStatus.textContent, "", "clear should empty the banner");
assert.equal(router.message, "");

// Non-string input behaves like clearing.
router.show("something");
router.show(undefined);
assert.equal(meetingStatus.hidden, true, "non-string input should hide the banner");

// A message shown pre-join does not leak into the hidden form forever: after
// the meeting starts and the router is cleared, the join form keeps its own
// last message.
inMeeting = false;
router.show("pre-join note");
inMeeting = true;
router.clear();
assert.equal(joinStatus.textContent, "pre-join note", "clear should not rewrite the join form");
assert.equal(meetingStatus.hidden, true, "clear should hide the banner mid-meeting");

// A join-form failure carries level "error" for styling; the next neutral
// message (progress text) drops it.
{
  const levelJoinStatus = { textContent: "", dataset: {} };
  const levelRouter = createMeetingStatusRouter({ joinStatus: levelJoinStatus, isInMeeting: () => false });
  levelRouter.show("That connection method is unavailable.", { level: "error" });
  assert.equal(levelJoinStatus.dataset.level, "error", "a join failure should be marked as an error");
  levelRouter.show("Joining meeting…");
  assert.equal(levelJoinStatus.dataset.level, undefined, "progress text should not keep the error level");
}

// On phones the sticky Join button covers the status line below it, so a
// join failure scrolls into view; progress text does not move the page.
{
  const scrolls = [];
  const scrollJoinStatus = { textContent: "", dataset: {}, scrollIntoView: (options) => scrolls.push(options) };
  const scrollRouter = createMeetingStatusRouter({ joinStatus: scrollJoinStatus, isInMeeting: () => false });
  scrollRouter.show("Joining meeting…");
  assert.equal(scrolls.length, 0, "progress text should not scroll the join form");
  scrollRouter.show("This room is full.", { level: "error" });
  assert.deepEqual(scrolls, [{ block: "nearest" }], "a join failure should scroll into view");
}

// A confirmation shown with a duration dismisses itself; the banner has no
// close control, so without this it would stay up for the rest of the call.
function createTimedRouter(inMeeting = () => true) {
  const timers = new Map();
  let nextTimer = 1;
  const banner = { textContent: "", hidden: true };
  const joinStatus = { textContent: "" };
  const timed = createMeetingStatusRouter({
    joinStatus,
    meetingStatus: banner,
    isInMeeting: inMeeting,
    setTimeout: (callback, delay) => {
      const id = nextTimer++;
      timers.set(id, { callback, delay });
      return id;
    },
    clearTimeout: (id) => timers.delete(id)
  });
  const fire = () => {
    const pending = [...timers.entries()];
    timers.clear();
    pending.forEach(([, timer]) => timer.callback());
  };
  return { timed, banner, joinStatus, timers, fire };
}

let timedRouter = createTimedRouter();
timedRouter.timed.show("Switched to TURN over TLS (rotating).", { duration: 4000 });
assert.equal(timedRouter.banner.hidden, false, "a timed message should show first");
assert.equal(timedRouter.timers.size, 1, "a duration should schedule one dismissal");
assert.equal([...timedRouter.timers.values()][0].delay, 4000, "the dismissal should use the requested duration");
timedRouter.fire();
assert.equal(timedRouter.banner.hidden, true, "a timed message should hide when its duration elapses");
assert.equal(timedRouter.banner.textContent, "", "a timed message should empty the banner when it hides");
assert.equal(timedRouter.timed.message, "");

// A newer message cancels the pending dismissal, so it is not hidden early.
timedRouter = createTimedRouter();
timedRouter.timed.show("Remote audio enabled.", { duration: 4000 });
timedRouter.timed.show("Media connection failed. Retry to reconnect.");
assert.equal(timedRouter.timers.size, 0, "replacing a timed message should cancel its dismissal");
assert.equal(timedRouter.banner.textContent, "Media connection failed. Retry to reconnect.");
assert.equal(timedRouter.banner.hidden, false, "a message without a duration should stay visible");

// Clearing cancels the pending dismissal too.
timedRouter.timed.show("Remote audio enabled.", { duration: 4000 });
timedRouter.timed.clear();
assert.equal(timedRouter.timers.size, 0, "clear should cancel a pending dismissal");

// A duration is ignored before the meeting starts: the join form keeps its line.
// The timers are injected, so a dismissal scheduled before the meeting
// starts shows up in timers.size instead of firing unseen on a real clock.
const preJoin = createTimedRouter(() => false);
preJoin.timed.show("pre-join confirmation", { duration: 1 });
assert.equal(preJoin.joinStatus.textContent, "pre-join confirmation");
assert.equal(preJoin.timers.size, 0, "a duration before the meeting starts should schedule no dismissal");

// clear(kind) retires only a message shown with that kind.
timedRouter = createTimedRouter();
timedRouter.timed.show("Restarting media...", { kind: "recovery" });
timedRouter.timed.clear("recovery");
assert.equal(timedRouter.banner.hidden, true, "clear(kind) should hide a message of that kind");
timedRouter.timed.show("Screen share unavailable: denied");
timedRouter.timed.clear("recovery");
assert.equal(timedRouter.banner.hidden, false, "clear(kind) should leave messages of another kind");
assert.equal(timedRouter.banner.textContent, "Screen share unavailable: denied");
timedRouter.timed.show("Restarting media...", { kind: "recovery" });
timedRouter.timed.show("Camera unavailable");
timedRouter.timed.clear("recovery");
assert.equal(timedRouter.banner.textContent, "Camera unavailable", "a replacement message should drop the previous kind");

// Missing elements are tolerated.
const bare = createMeetingStatusRouter({ isInMeeting: () => true });
bare.show("ignored");
assert.equal(bare.message, "ignored", "show without sinks should still record the message");
bare.clear();
assert.equal(bare.message, "", "clear should reset the recorded message");

// The measured "connection unstable" alert is a passing notice: it settles
// after its few seconds so the stylesheet can fold it away on a phone, where
// it covered the top tile for as long as the link stayed fair or poor.
function createNotice(options = {}) {
  const timers = new Map();
  let nextTimer = 1;
  const clock = { now: 1000000 };
  const element = { hidden: false, dataset: {} };
  const notice = createConnectionNotice({
    element,
    setTimeout: (callback, delay) => {
      const id = nextTimer++;
      timers.set(id, { callback, delay });
      return id;
    },
    clearTimeout: (id) => timers.delete(id),
    now: () => clock.now,
    ...options
  });
  const fire = () => {
    const pending = [...timers.entries()];
    timers.clear();
    pending.forEach(([, timer]) => timer.callback());
  };
  return { notice, element, timers, clock, fire };
}

const fairText = "Connection unstable. Audio is prioritized.";
const poorText = "Connection unstable. Video may be reduced to keep audio connected.";
{
  const { notice, element, timers, clock, fire } = createNotice();
  notice.sync(fairText);
  assert.equal(element.dataset.settled, undefined, "a new warning should show first");
  assert.equal(timers.size, 1, "a new warning should schedule one settle");
  assert.equal([...timers.values()][0].delay, 6000, "the notice should stay up for six seconds by default");

  // The stats loop calls sync once a second with the same text: that must
  // neither restart the timer nor raise the notice again.
  notice.sync(fairText);
  assert.equal(timers.size, 1, "an unchanged warning should not reschedule");
  fire();
  assert.equal(element.dataset.settled, "true", "the notice should settle after its time");
  clock.now += 300000;
  notice.sync(fairText);
  assert.equal(element.dataset.settled, "true", "a warning that never cleared should stay settled however long it lasts");
  assert.equal(timers.size, 0, "a continuing warning should schedule nothing");

  // The settle only marks the element; hidden stays the alert's own state,
  // which diagnostics and the end-to-end checks read.
  assert.equal(element.hidden, false, "the notice should not touch the hidden state");

  // A worse level carries new text, so it is shown.
  notice.sync(poorText);
  assert.equal(element.dataset.settled, undefined, "an escalation should show");
  fire();
  assert.equal(element.dataset.settled, "true");

  // Back to fair: that text was last raised five minutes ago, so it shows.
  clock.now += 10000;
  notice.sync(fairText);
  assert.equal(element.dataset.settled, undefined, "a warning last raised long ago should show again");
  fire();

  // Poor again ten seconds later: raised twenty seconds ago, so it stays
  // folded. Each text keeps its own quiet period.
  clock.now += 10000;
  notice.sync(poorText);
  assert.equal(element.dataset.settled, "true", "a warning repeated within the quiet period should stay settled");
  assert.equal(timers.size, 0, "a quiet repeat should schedule nothing");
}

// A marginal link flaps between good and fair every few seconds; only the
// first raise in a minute is shown.
{
  const { notice, element, timers, clock, fire } = createNotice();
  notice.sync(fairText);
  clock.now += 3000;
  notice.sync("");
  assert.equal(timers.size, 0, "a cleared warning should cancel its settle");
  assert.equal(element.dataset.settled, undefined, "a cleared warning should leave no mark for the next alert");
  clock.now += 5000;
  notice.sync(fairText);
  assert.equal(element.dataset.settled, "true", "a flap inside the quiet period should not raise the notice again");
  notice.sync("");
  clock.now += 60000;
  notice.sync(fairText);
  assert.equal(element.dataset.settled, undefined, "a warning after the quiet period should show again");
  assert.equal(timers.size, 1);
  fire();

  // A standing alert (reconnecting, offline) is passed as "" and must never
  // inherit the settled mark from the warning before it.
  notice.sync("");
  assert.equal(element.dataset.settled, undefined, "a standing alert should not be folded away");

  // A new meeting starts clean.
  notice.sync(fairText);
  assert.equal(element.dataset.settled, "true");
  notice.reset();
  assert.equal(element.dataset.settled, undefined, "reset should clear the mark");
  notice.sync(fairText);
  assert.equal(element.dataset.settled, undefined, "reset should forget the quiet period");
}

// A missing element is tolerated, and non-string input counts as no notice.
{
  const bareNotice = createConnectionNotice({ setTimeout: () => 1, clearTimeout: () => {} });
  bareNotice.sync(fairText);
  bareNotice.sync(undefined);
  bareNotice.reset();
}

// app.js keeps the standing alerts up and feeds only the measured warning
// to the notice; the stylesheet folds a settled notice on small screens only.
{
  const fs = require("node:fs");
  const path = require("node:path");
  const appSource = fs.readFileSync(path.join(__dirname, "../web/js/app.js"), "utf8");
  const styleSource = fs.readFileSync(path.join(__dirname, "../web/css/style.css"), "utf8");
  assert.match(appSource,
    /const standingAlert = label === "Reconnecting" \|\| label === "Offline" \|\| label === "Method unavailable";\n  connectionNotice\?\.sync\(standingAlert \? "" : alertText\);/,
    "reconnecting, offline and method-unavailable alerts should stay up");
  assert.match(appSource, /if \(meetingAlert\) meetingAlert\.hidden = true;\n  connectionNotice\?\.reset\(\);/,
    "leaving the meeting should reset the notice");
  assert.match(styleSource,
    /@media \(max-width: 700px\), \(max-height: 520px\) and \(orientation: landscape\) \{\n  \.stage-banners > \.meeting-alert\[data-settled\] \{ display: none; \}\n\}/,
    "a settled notice should fold away on phones only");
}

console.log("meeting status router tests passed");
