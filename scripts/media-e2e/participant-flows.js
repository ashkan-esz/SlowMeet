const assert = require("node:assert/strict");

const profiles = ["auto", "very-slow", "slow", "normal", "high", "very-good", "ultra"];
const cameraQualities = ["1080p", "720p", "480p", "360p", "240p", "off"];

function pageFor(fixture, role) {
  const page = role === "A" ? fixture.pageA : fixture.pageB;
  assert.ok(page, `fixture is missing page ${role}`);
  return page;
}

// Tiles move between the grid, the pinned layout, and the parking lot as the
// pair-aware automatic pinning and layout modes change; roster checks must
// look in every container that can hold a participant tile.
const participantTileSelector = [
  "#participants li[data-participant-id]",
  "#pinned-main li[data-participant-id]",
  "#pinned-filmstrip li[data-participant-id]",
  "#self-float-layer li[data-participant-id]",
  "#layout-parking li[data-participant-id]"
].join(", ");

async function openPrejoin(fixture, role = "A") {
  const page = pageFor(fixture, role);
  await page.goto(fixture.baseURL);
  await page.locator("#join-form").waitFor({ state: "visible" });
  return page;
}

async function submitPrejoin(page, name, password = "") {
  await page.locator("#name").fill(name);
  if (password) await page.locator("#password").fill(password);
  await page.locator("#join").click();
}

async function waitForText(page, selector, text, timeout = 15000) {
  await page.waitForFunction(({ selector, text }) =>
    document.querySelector(selector)?.textContent.includes(text),
  { selector, text }, { timeout });
}

async function waitForReactionOverParticipant(page, senderName, emoji) {
  await page.waitForFunction(({ senderName, emoji }) => {
    const tile = [...document.querySelectorAll(".participant-tile")]
      .find((element) => element.querySelector(".participant-name")?.textContent.trim() === senderName);
    const reaction = tile?.querySelector(".participant-reaction");
    if (!reaction || reaction.textContent !== emoji || tile.querySelectorAll(".participant-reaction").length !== 1) return false;
    if (!reaction.isConnected || reaction.parentElement !== tile) return false;
    const reactionRect = reaction.getBoundingClientRect();
    const tileRect = tile.getBoundingClientRect();
    return reactionRect.left >= tileRect.left && reactionRect.left < tileRect.left + 40 &&
      reactionRect.top >= tileRect.top && reactionRect.top < tileRect.top + 40;
  }, { senderName, emoji }, { timeout: 10000 });
}

async function waitForReactionRising(page, senderName, emoji) {
  await page.waitForFunction(({ senderName, emoji }) => {
    const tile = [...document.querySelectorAll(".participant-tile")]
      .find((element) => element.querySelector(".participant-name")?.textContent.trim() === senderName);
    const bubble = tile?.querySelector(".participant-reaction-bubble");
    if (!bubble || bubble.textContent !== emoji) return false;
    const tileRect = tile.getBoundingClientRect();
    const bubbleRect = bubble.getBoundingClientRect();
    const animation = bubble.getAnimations().find((item) => item.playState === "running");
    const frames = animation?.effect?.getKeyframes();
    const startTransform = frames?.[0]?.transform || "";
    const endTransform = frames?.at(-1)?.transform || "";
    return bubbleRect.bottom <= tileRect.bottom && bubbleRect.bottom > tileRect.bottom - 100 &&
      /translate\(-50%, 0(?:px)?\)/.test(startTransform) &&
      /translate\(-50%, -[\d.]+px\)/.test(endTransform);
  }, { senderName, emoji }, { timeout: 10000 });
}

async function waitForStageReactionBubble(page, emoji) {
  await page.waitForFunction(({ emoji }) => {
    const bubble = [...document.querySelectorAll("#reaction-overlay .participant-reaction-bubble--stage")]
      .find((element) => element.textContent === emoji);
    const animation = bubble?.getAnimations().find((item) => item.playState === "running");
    const endTransform = animation?.effect?.getKeyframes().at(-1)?.transform || "";
    return Boolean(animation) && /translate\(0(?:px)?, -[\d.]+px\)/.test(endTransform);
  }, { emoji }, { timeout: 10000 });
}

async function waitForReactionBubblesSeparated(page, senderName) {
  await page.waitForFunction((senderName) => {
    const tile = [...document.querySelectorAll(".participant-tile")]
      .find((element) => element.querySelector(".participant-name")?.textContent.trim() === senderName);
    const bubbles = [...(tile?.querySelectorAll(".participant-reaction-bubble") || [])];
    if (bubbles.length < 2) return false;
    const first = bubbles.at(-2).getBoundingClientRect();
    const second = bubbles.at(-1).getBoundingClientRect();
    return Math.abs(first.left - second.left) >= 20;
  }, senderName, { timeout: 10000 });
}

async function waitForReactionAtStageBottomRight(page, emoji) {
  await page.waitForFunction(({ emoji }) => {
    const reaction = [...document.querySelectorAll("#reaction-overlay .participant-reaction--stage")]
      .find((element) => element.textContent === emoji);
    const overlay = document.querySelector("#reaction-overlay");
    if (!reaction || !overlay) return false;
    const reactionRect = reaction.getBoundingClientRect();
    const overlayRect = overlay.getBoundingClientRect();
    return reactionRect.right <= overlayRect.right && reactionRect.right > overlayRect.right - 48 &&
      reactionRect.bottom <= overlayRect.bottom && reactionRect.bottom > overlayRect.bottom - 48;
  }, { emoji }, { timeout: 10000 });
}

async function waitForParticipantNames(page, expectedNames) {
  const expected = [...expectedNames].sort();
  try {
    await page.waitForFunction(({ selector, expected }) => {
      const actual = [...document.querySelectorAll(selector)]
        .map((tile) => tile.querySelector(".participant-name")?.textContent.trim())
        .filter(Boolean)
        .sort();
      return actual.length === expected.length && actual.every((name, index) => name === expected[index]);
    }, { selector: participantTileSelector, expected }, { timeout: 30000 });
  } catch (error) {
    const dump = await page.evaluate(() => ({
      tiles: [...document.querySelectorAll("li[data-participant-id]")].map((tile) => ({
        parent: tile.parentElement?.id || tile.parentElement?.className,
        name: tile.querySelector(".participant-name")?.textContent
      }))
    }));
    console.error(`[roster-dump] ${JSON.stringify(dump)}`);
    throw error;
  }
  const actual = (await page.locator(participantTileSelector).all())
    .map((locator) => locator.locator(".participant-name").first());
  const names = [];
  for (const name of actual) {
    names.push((await name.textContent() || "").trim());
  }
  assert.deepEqual(names.filter(Boolean).sort(), expected);
}

async function joinPair(fixture, nameA = "Alice", nameB = "Bob") {
  await Promise.all([fixture.join("A", nameA), fixture.join("B", nameB)]);
  await fixture.waitForConnected();
  await fixture.waitForStability(1000, 30000);
}

async function assertNoHorizontalOverflow(page, width) {
  const dimensions = await page.evaluate(() => ({
    viewport: window.innerWidth,
    document: document.documentElement.scrollWidth,
    body: document.body.scrollWidth
  }));
  assert.equal(dimensions.viewport, width);
  assert.ok(dimensions.document <= width, `document overflows at ${width}px: ${JSON.stringify(dimensions)}`);
  assert.ok(dimensions.body <= width, `body overflows at ${width}px: ${JSON.stringify(dimensions)}`);
}

const scenarios = [
  {
    name: "prejoin name validation and device preview",
    async run(fixture) {
      const page = await openPrejoin(fixture);
      const name = page.locator("#name");
      assert.equal(await name.getAttribute("required"), "");
      assert.equal(await name.getAttribute("maxlength"), "32");
      // With no saved name and none in the link, the field starts with a
      // guest name, so Join works at once.
      assert.match(await name.inputValue(), /^Guest-\d+$/);
      assert.equal(await name.evaluate((input) => input.checkValidity()), true);

      await name.fill("");
      assert.equal(await name.evaluate((input) => input.checkValidity()), false);
      await page.locator("#join").click();
      assert.equal(await page.locator("#meeting").isVisible(), false, "an empty name must not join");

      await name.fill("   ");
      if (fixture.password) await page.locator("#password").fill(fixture.password);
      const socketsBefore = await page.evaluate(() => window.__slowMeetTest?.sockets?.length ?? 0);
      await page.locator("#join").click();
      // The page refuses a name of only spaces itself, before any network
      // work: the field is marked invalid and carries the message, and no
      // status line is written.
      await page.waitForFunction(() => document.querySelector("#name")?.getAttribute("aria-invalid") === "true",
        null, { timeout: 15000 });
      assert.equal(await page.locator("#meeting").isVisible(), false, "whitespace-only names must be rejected");
      assert.match(await name.evaluate((input) => input.validationMessage), /name|required|valid|empty/i);
      assert.equal(await name.evaluate((input) => input.checkValidity()), false);
      assert.equal(await page.evaluate(() => window.__slowMeetTest?.sockets?.length ?? 0), socketsBefore,
        "a whitespace-only name must not open a signaling socket");
      assert.equal(await page.locator("#join").isDisabled(), false, "the join button must stay usable after a refused name");

      await name.fill("Alice");
      assert.equal(await name.getAttribute("aria-invalid"), null, "typing a name must clear the invalid mark");
      assert.equal(await name.evaluate((input) => input.checkValidity()), true);
      await name.fill("");

      await page.locator("#test-media").click();
      await page.locator("#stop-media-test").waitFor({ state: "visible", timeout: 15000 });
      await page.waitForFunction(() => {
        const camera = document.querySelector("#test-camera")?.textContent || "";
        const microphone = document.querySelector("#test-microphone")?.textContent || "";
        return !camera.includes("Checking") && !microphone.includes("Checking");
      }, null, { timeout: 30000 });

      const cameraReady = (await page.locator("#test-camera").textContent()).includes("ready");
      assert.equal(await page.locator("#device-preview").isVisible(), cameraReady);
      await page.locator("#stop-media-test").click();
      assert.equal(await page.locator("#device-preview").isVisible(), false);
      assert.equal(await page.locator("#stop-media-test").isVisible(), false);
    }
  },
  {
    name: "wrong meeting password is rejected before a correct retry",
    when: "passwordValidation",
    async run(fixture) {
      const page = pageFor(fixture, "A");
      const wrongPassword = `${fixture.password}-wrong`;
      await page.locator("#name").fill("Alice");
      await page.locator("#password").fill(wrongPassword);
      await page.locator("#join").click();
      await page.waitForFunction(() => /invalid meeting password/i.test(
        document.querySelector("#status")?.textContent || ""
      ), null, { timeout: 15000 });
      assert.equal(await page.locator("#meeting").isVisible(), false);
      assert.equal(await page.locator("#join-form").isVisible(), true);

      await fixture.join("A", "Alice", fixture.password);
      assert.equal(await page.locator("#meeting").isVisible(), true,
        "the configured password should allow a retry after the rejected password");
      await fixture.waitForConnected("A");
      await fixture.assertPeersConnected("correct password retry");
    }
  },
  {
    name: "join A then B and keep the roster unique",
    async run(fixture) {
      await fixture.join("A", "Alice");
      await fixture.waitForConnected("A");
      await fixture.join("B", "Bob");
      await fixture.waitForConnected();
      await fixture.waitForStability(1000, 30000);
      await waitForParticipantNames(pageFor(fixture, "A"), ["Alice", "Bob"]);
      await waitForParticipantNames(pageFor(fixture, "B"), ["Alice", "Bob"]);
      await fixture.assertPeersConnected("A joined before B");
      await fixture.assertNoDuplicateParticipants();

      await fixture.openSidebar("A", "#participants-button");
      const people = pageFor(fixture, "A").locator("#people-list");
      await people.waitFor({ state: "visible" });
      await waitForText(pageFor(fixture, "A"), "#people-list", "Alice");
      await waitForText(pageFor(fixture, "A"), "#people-list", "Bob");
      assert.equal(await people.locator("li").count(), 2);
    }
  },
  {
    name: "B joins first and appears in A prejoin roster",
    async run(fixture) {
      await fixture.join("B", "Bob");
      await fixture.waitForConnected("B");
      const pageA = await openPrejoin(fixture, "A");
      if (fixture.password) await pageA.locator("#password").fill(fixture.password);
      await waitForText(pageA, "#room-roster-list", "Bob", 20000);
      await fixture.join("A", "Alice");
      await fixture.waitForConnected();
      await fixture.waitForStability(1000, 30000);
      await waitForParticipantNames(pageFor(fixture, "A"), ["Alice", "Bob"]);
      await waitForParticipantNames(pageFor(fixture, "B"), ["Alice", "Bob"]);
      await fixture.assertPeersConnected("B joined before A");
      await fixture.assertNoDuplicateParticipants();
    }
  },
  {
    name: "simultaneous joins settle with one roster entry per participant",
    async run(fixture) {
      await joinPair(fixture, "Alice", "Bob");
      await waitForParticipantNames(pageFor(fixture, "A"), ["Alice", "Bob"]);
      await waitForParticipantNames(pageFor(fixture, "B"), ["Alice", "Bob"]);
      await fixture.assertPeersConnected("simultaneous joins");
      await fixture.assertNoDuplicateParticipants();
    }
  },
  {
    name: "two-person capacity shows exactly A and B at the configured limit",
    when: "localCapacity",
    async run(fixture) {
      // The local media E2E server sets MAX_PARTICIPANTS=2; this verifies the full room
      // using only the existing A and B pages, without attempting a third join.
      await joinPair(fixture, "Alice", "Bob");
      for (const role of ["A", "B"]) {
        const page = pageFor(fixture, role);
        await waitForParticipantNames(page, ["Alice", "Bob"]);
        assert.equal(await page.locator(participantTileSelector).count(), 2);
        assert.match((await page.locator("#participant-count").textContent()).trim(), /^2 participants$/);
        assert.equal((await page.locator("#participant-count-badge").textContent()).trim(), "2");
      }
      await fixture.openSidebar("A", "#participants-button");
      const people = pageFor(fixture, "A").locator("#people-list");
      await people.waitFor({ state: "visible" });
      assert.equal(await people.locator("li").count(), 2);
      await waitForText(pageFor(fixture, "A"), "#people-list", "Alice");
      await waitForText(pageFor(fixture, "A"), "#people-list", "Bob");
      await fixture.assertPeersConnected("two-person room at capacity");
      await fixture.assertNoDuplicateParticipants();
    }
  },
  {
    name: "capacity rejects B at a one-participant local room limit",
    when: "localCapacity",
    localCapacityLimit: 1,
    async run(fixture) {
      await fixture.join("A", "Alice");
      const pageA = pageFor(fixture, "A");
      const pageB = pageFor(fixture, "B");
      await waitForParticipantNames(pageA, ["Alice"]);
      await pageB.locator("#name").fill("Bob");
      if (fixture.password) await pageB.locator("#password").fill(fixture.password);
      await pageB.locator("#join").click();
      await pageB.waitForFunction(() => document.querySelector("#meeting")?.hidden === true &&
        /room is full/i.test(document.querySelector("#status")?.textContent || ""),
      null, { timeout: 15000 });

      assert.match(await pageB.locator("#status").textContent(), /This room is full/);
      assert.equal(await pageA.locator(participantTileSelector).count(), 1,
        "the room owner should remain the only participant after B is rejected");
      await fixture.assertPeersConnected("capacity rejection preserves A's connection");
      await fixture.assertNoDuplicateParticipants();
    }
  },
  {
    name: "bidirectional chat delivery",
    async run(fixture) {
      await joinPair(fixture);
      const pageA = pageFor(fixture, "A");
      const pageB = pageFor(fixture, "B");
      const fromA = "participant-flow-A-to-B";
      const fromB = "participant-flow-B-to-A";

      await pageA.locator("#chat").click();
      await pageA.locator("#chat-input").fill(fromA);
      await pageA.locator("#chat-input").press("Enter");
      await waitForText(pageA, "#chat-messages", fromA);
      await pageB.locator("#chat").click();
      await waitForText(pageB, "#chat-messages", fromA);

      await pageB.locator("#chat-input").fill(fromB);
      await pageB.locator("#chat-input").press("Enter");
      await waitForText(pageB, "#chat-messages", fromB);
      await waitForText(pageA, "#chat-messages", fromB);
      await fixture.assertPeersConnected("bidirectional chat");
    }
  },
  {
    name: "reactions and raised hand order synchronize between peers",
    async run(fixture) {
      await joinPair(fixture);
      const pageA = pageFor(fixture, "A");
      const pageB = pageFor(fixture, "B");

      await pageA.locator("#reactions").click();
      await pageA.waitForFunction(() => !document.querySelector("#reaction-picker")?.hidden);
      await pageA.locator('[data-reaction="👏"]').click();
      await pageA.waitForFunction(() => !document.querySelector("#reaction-picker")?.hidden);
      await waitForText(pageA, "#reaction-announcements", "Alice sent 👏");
      await waitForText(pageB, "#reaction-announcements", "Alice sent 👏");
      await Promise.all([pageA, pageB].map((page) => waitForReactionRising(page, "Alice", "👏")));
      await waitForReactionOverParticipant(pageA, "Alice", "👏");
      await waitForReactionOverParticipant(pageB, "Alice", "👏");
      await pageA.locator('[data-reaction="❤️"]').click();
      await pageA.waitForFunction(() => !document.querySelector("#reaction-picker")?.hidden);
      await waitForText(pageA, "#reaction-announcements", "Alice sent ❤️");
      await waitForText(pageB, "#reaction-announcements", "Alice sent ❤️");
      await waitForReactionOverParticipant(pageA, "Alice", "❤️");
      await waitForReactionOverParticipant(pageB, "Alice", "❤️");
      await waitForReactionOverParticipant(pageA, "Alice", "❤️");
      await waitForReactionOverParticipant(pageB, "Alice", "❤️");
      await Promise.all([pageA, pageB].map((page) => waitForReactionBubblesSeparated(page, "Alice")));
      await pageA.waitForTimeout(2000);
      await waitForReactionOverParticipant(pageA, "Alice", "❤️");
      await waitForReactionOverParticipant(pageB, "Alice", "❤️");
      await Promise.all([pageA, pageB].map((page) => page.waitForFunction(() =>
        document.querySelectorAll(".participant-reaction").length === 0,
      null, { timeout: 5000 })));

      await pageB.locator(".participant-tile").evaluateAll((tiles) => {
        const senderTile = tiles.find((tile) =>
          tile.querySelector(".participant-name")?.textContent.trim() === "Bob");
        if (senderTile) senderTile.style.transform = "translateX(200vw)";
      });
      await pageB.locator("#reactions").click();
      await pageB.waitForFunction(() => !document.querySelector("#reaction-picker")?.hidden);
      await pageB.locator('[data-reaction="👍"]').click();
      await pageB.waitForFunction(() => !document.querySelector("#reaction-picker")?.hidden);
      await waitForText(pageB, "#reaction-announcements", "Bob sent 👍");
      await waitForReactionAtStageBottomRight(pageB, "👍");
      await waitForStageReactionBubble(pageB, "👍");
      await pageB.locator(".participant-tile").evaluateAll((tiles) => {
        const senderTile = tiles.find((tile) =>
          tile.querySelector(".participant-name")?.textContent.trim() === "Bob");
        if (senderTile) senderTile.style.removeProperty("transform");
      });
      await pageB.waitForFunction(() =>
        document.querySelectorAll(".participant-reaction").length === 0,
      null, { timeout: 5000 });

      await pageB.locator('[data-reaction="👏"]').click();
      await pageB.waitForFunction(() => !document.querySelector("#reaction-picker")?.hidden);
      await waitForText(pageB, "#reaction-announcements", "Bob sent 👏");
      await waitForText(pageA, "#reaction-announcements", "Bob sent 👏");
      await waitForReactionOverParticipant(pageB, "Bob", "👏");
      await waitForReactionOverParticipant(pageA, "Bob", "👏");

      await fixture.setPressed("A", "#raise-hand", true);
      await fixture.waitForRemoteState("B", "Alice", "handRaised", "true");
      await fixture.setPressed("B", "#raise-hand", true);
      await fixture.waitForRemoteState("A", "Bob", "handRaised", "true");
      await fixture.waitForRemoteState("B", "Alice", "handOrder", "1");
      await fixture.waitForRemoteState("A", "Bob", "handOrder", "2");

      await fixture.setPressed("A", "#raise-hand", false);
      await fixture.waitForRemoteState("B", "Alice", "handRaised", "false");
      await fixture.waitForRemoteState("A", "Bob", "handOrder", "1");
      await fixture.assertPeersConnected("reaction and raised-hand state");
    }
  },
  {
    name: "profile and camera quality choices stay local to each participant",
    async run(fixture) {
      await joinPair(fixture);
      const pageA = pageFor(fixture, "A");
      const pageB = pageFor(fixture, "B");
      await fixture.openSidebar("A", "#more");

      const remoteProfileBefore = await pageB.locator("#profile").inputValue();
      const remoteQualityBefore = await pageB.locator("#camera-quality").inputValue();
      await pageA.locator("#audio-only").check();
      await pageA.locator("#self-view").uncheck();
      assert.equal(await pageB.locator("#audio-only").isChecked(), false);
      assert.equal(await pageB.locator("#self-view").isChecked(), true);
      await fixture.setPressed("A", "#receive-video", false);
      assert.equal(await pageB.locator("#receive-video").getAttribute("aria-pressed"), "true");

      for (const value of profiles) {
        await pageA.locator("#profile").selectOption(value, { force: true });
        assert.equal(await pageA.locator("#profile").inputValue(), value);
        assert.equal(await pageB.locator("#profile").inputValue(), remoteProfileBefore);
      }
      for (const value of cameraQualities) {
        await pageA.locator("#camera-quality").selectOption(value, { force: true });
        assert.equal(await pageA.locator("#camera-quality").inputValue(), value);
        assert.equal(await pageB.locator("#camera-quality").inputValue(), remoteQualityBefore);
      }
      await fixture.assertPeersConnected("local profile and camera quality settings");
    }
  },
  {
    // The sidebar shows each select as a row: its name, its current value,
    // and choices that open under it. Each select stays as the source of
    // truth, so the two must move together in both directions, and the keys
    // a row uses must stay with it.
    name: "settings pickers mirror their selects",
    async run(fixture) {
      await joinPair(fixture);
      const page = pageFor(fixture, "A");
      await fixture.openSidebar("A", "#more");
      const noteShown = (id) => page.evaluate((noteID) =>
        document.getElementById(noteID).getBoundingClientRect().height > 2, id);

      const rowValue = (id) => page.evaluate((selectID) =>
        document.querySelector(`#${selectID} + .picker .picker__value`)?.textContent, id);

      // Under Automatic the ladder decides what is sent, so the quality row
      // and the three camera rows it drives name Automatic and the value in
      // force. A fixed quality hands each row back to its own choice.
      await page.locator("#profile").selectOption("auto", { force: true });
      await page.waitForFunction(() =>
        /^Automatic · \S/.test(document.querySelector("#profile + .picker .picker__value")?.textContent || ""),
      null, { timeout: 5000 });
      assert.match(await rowValue("camera-quality"), /^Automatic · \d+×\d+$/, "Resolution should show the applied size");
      assert.match(await rowValue("video-fps-cap"), /^Automatic · \d+ FPS$/, "Frame rate should show the applied rate");
      assert.match(await rowValue("video-bitrate-cap"), /^Automatic · [\d.]+ (kB\/s|MB\/s)$/,
        "Max bitrate should show the applied budget");
      // The open list agrees with the closed row: Automatic is the checked
      // entry in each, the group's header shows the applied step and size,
      // and choosing the checked entry changes nothing.
      const checkedEntry = (id) => page.evaluate((selectID) =>
        document.querySelector(`#${selectID} + .picker .picker__option[aria-selected="true"] .picker__option-label`)?.textContent, id);
      for (const id of ["camera-quality", "video-fps-cap", "video-bitrate-cap"]) {
        assert.equal(await checkedEntry(id), "Automatic", `#${id} should check Automatic under Automatic`);
      }
      assert.match(await page.locator("#bandwidth-group-hint").textContent(), /^Automatic · [^·]+$/,
        "the Bandwidth header should show the applied step and nothing else");
      // Screen share and audio keep an Automatic of their own, and show what
      // it comes to in the same way.
      assert.match(await rowValue("screen-fps-cap"), /^Automatic · \d+ FPS$/, "Screen share frame rate should show its applied rate");
      assert.match(await rowValue("screen-bitrate-cap"), /^Automatic · [\d.]+ (kB\/s|MB\/s)$/,
        "Screen share max bitrate should show its applied budget");
      assert.match(await rowValue("audio-upload-quality"), /^Automatic · [\d.]+ kB\/s$/, "Audio upload quality should show its applied bitrate");
      await page.locator("#audio-upload-quality").selectOption("low", { force: true });
      await page.waitForFunction(() =>
        document.querySelector("#audio-upload-quality + .picker .picker__value")?.textContent === "Low · 3 kB/s",
      null, { timeout: 5000 });
      await page.locator("#audio-upload-quality").selectOption("auto", { force: true });
      const fpsBefore = await page.locator("#video-fps-cap").inputValue();
      await page.locator('#video-fps-cap + .picker [role="combobox"]').click();
      await page.locator('#video-fps-cap + .picker .picker__option[aria-selected="true"]').click();
      assert.equal(await page.locator("#video-fps-cap").inputValue(), fpsBefore, "choosing the checked Automatic must change nothing");
      assert.equal(await page.locator("#profile").inputValue(), "auto", "choosing the checked Automatic must stay on Automatic");

      await page.locator("#profile").selectOption("high", { force: true });
      await page.waitForFunction(() =>
        document.querySelector("#profile + .picker .picker__value")?.textContent === "High", null, { timeout: 5000 });
      assert.equal(await checkedEntry("video-fps-cap"), "24 FPS", "a fixed quality should check its own frame rate");
      assert.equal(await rowValue("video-fps-cap"), "24 FPS", "a fixed quality should show its own frame rate");
      assert.equal(await rowValue("video-bitrate-cap"), "81 kB/s", "a fixed quality should show its own bitrate");
      assert.equal(await rowValue("camera-quality"), "480p", "a fixed quality should set the resolution to its own size");
      assert.equal(await page.locator("#camera-quality").inputValue(), "480p");
      await page.locator("#profile").selectOption("normal", { force: true });
      await page.waitForFunction(() =>
        document.querySelector("#camera-quality + .picker .picker__value")?.textContent === "360p", null, { timeout: 5000 });
      await page.locator("#profile").selectOption("high", { force: true });
      await page.waitForFunction(() =>
        document.querySelector("#camera-quality + .picker .picker__value")?.textContent === "480p", null, { timeout: 5000 });

      const qualityButton = page.locator('#camera-quality + .picker [role="combobox"]');
      const qualityOptions = page.locator("#camera-quality + .picker .picker__option");
      await page.locator('label[for="camera-quality"]').click();
      assert.equal(await qualityButton.getAttribute("aria-expanded"), "true", "clicking a row's name should open it");
      assert.equal(await qualityOptions.count(), cameraQualities.length, "every camera quality should be listed");
      await qualityOptions.filter({ hasText: /^720p$/ }).click();
      assert.equal(await page.locator("#camera-quality").inputValue(), "720p", "choosing in a row should set the select");
      assert.equal(await page.evaluate(() => localStorage.getItem("meeting.cameraQuality")), "720p",
        "choosing in a row should reach the app's change handler");
      assert.equal(await page.locator("#camera-quality + .picker .picker__value").textContent(), "720p");
      assert.equal(await qualityButton.getAttribute("aria-expanded"), "false", "choosing should close the row");
      await page.locator("#camera-quality").selectOption("360p", { force: true });
      await page.waitForFunction(() =>
        document.querySelector("#camera-quality + .picker .picker__value")?.textContent === "360p",
      null, { timeout: 5000 });

      const profileButton = page.locator('#profile + .picker [role="combobox"]');
      // A row's help note shows only while the row is open, and opening one
      // row closes another.
      const fpsButton = page.locator('#video-fps-cap + .picker [role="combobox"]');
      assert.equal(await noteShown("video-fps-help"), false, "a note should stay hidden until its row opens");
      // Frame rate sits right under Resolution's open list. That list must
      // not close while the button is held: the row would slide away from
      // under the pointer and the click would open nothing.
      await qualityButton.click();
      await fpsButton.click();
      assert.equal(await fpsButton.getAttribute("aria-expanded"), "true", "one click should open a row under an open one");
      await page.waitForFunction(() =>
        document.querySelector('#camera-quality + .picker [role="combobox"]')?.getAttribute("aria-expanded") === "false",
      null, { timeout: 5000 });
      assert.equal(await noteShown("video-fps-help"), true, "an open row should show its note");
      // A switch under an open list takes the first click too.
      await qualityButton.click();
      const selfViewBefore = await page.locator("#self-view").isChecked();
      await page.locator('label[for="self-view"] .switch').click();
      assert.equal(await page.locator("#self-view").isChecked(), !selfViewBefore, "one click should flip a switch under an open row");
      await page.locator('label[for="self-view"] .switch').click();
      assert.equal(await page.locator("#self-view").isChecked(), selfViewBefore);
      await page.waitForFunction(() =>
        document.querySelector('#camera-quality + .picker [role="combobox"]')?.getAttribute("aria-expanded") === "false",
      null, { timeout: 5000 });
      // With the open row scrolled off the top, its list closing must not
      // carry the clicked row out of the panel with it: the row stays where
      // it was pressed.
      await profileButton.click();
      const fpsTop = () => page.evaluate(() =>
        document.querySelector('#video-fps-cap + .picker [role="combobox"]').getBoundingClientRect().top);
      await page.evaluate(() => {
        const button = document.querySelector('#video-fps-cap + .picker [role="combobox"]');
        let scroller = button.parentElement;
        while (scroller && !(scroller.scrollHeight > scroller.clientHeight &&
            /auto|scroll/.test(getComputedStyle(scroller).overflowY))) scroller = scroller.parentElement;
        scroller.scrollTop += button.getBoundingClientRect().top - (scroller.getBoundingClientRect().top + 150);
      });
      const fpsTopBefore = await fpsTop();
      assert.ok(await page.evaluate(() =>
        document.querySelector('#profile + .picker [role="combobox"]').getBoundingClientRect().bottom <
          document.querySelector("#meeting-sidebar").getBoundingClientRect().top),
      "the open row should be scrolled off the top for this check");
      await fpsButton.click();
      await page.waitForFunction(() =>
        document.querySelector('#profile + .picker [role="combobox"]')?.getAttribute("aria-expanded") === "false",
      null, { timeout: 5000 });
      assert.equal(await fpsButton.getAttribute("aria-expanded"), "true", "the clicked row should open");
      assert.ok(Math.abs(await fpsTop() - fpsTopBefore) <= 4,
        `the clicked row should stay where it was pressed: ${fpsTopBefore} -> ${await fpsTop()}`);
      assert.equal(await noteShown("video-fps-help"), true, "an open row should show its note");
      await fpsButton.click();
      assert.equal(await noteShown("video-fps-help"), false, "closing a row should hide its note again");
      const profileValue = page.locator("#profile + .picker .picker__value");
      const sidebarOpen = () => page.evaluate(() =>
        document.querySelector("#meeting-sidebar")?.getAttribute("aria-hidden") === "false");
      await page.locator("#profile").selectOption("slow", { force: true });
      await page.waitForFunction(() =>
        document.querySelector("#profile + .picker .picker__value")?.textContent === "Slow", null, { timeout: 5000 });

      await profileButton.focus();
      await page.keyboard.press("Enter");
      assert.equal(await profileButton.getAttribute("aria-expanded"), "true", "Enter should open the list");
      await page.keyboard.press("Escape");
      assert.equal(await profileButton.getAttribute("aria-expanded"), "false", "Escape should close the list");
      assert.equal(await sidebarOpen(), true, "Escape in an open list must not close the sidebar");

      await page.keyboard.press("ArrowDown");
      assert.equal(await profileButton.getAttribute("aria-expanded"), "true", "ArrowDown should open the list");
      // "c" opens chat as a page shortcut; inside an open list it is type-ahead.
      await page.keyboard.press("c");
      assert.equal(await page.evaluate(() =>
        document.querySelector("#profile + .picker .picker__option.is-active .picker__option-label")?.textContent), "Custom (my limits)",
      "a letter should move to the option that starts with it");
      assert.equal(await sidebarOpen(), true, "type-ahead must not trigger the page's chat shortcut");
      await page.keyboard.press("Home");
      await page.keyboard.press("ArrowDown");
      await page.keyboard.press("ArrowDown");
      await page.keyboard.press("ArrowDown");
      await page.keyboard.press("Enter");
      assert.equal(await page.locator("#profile").inputValue(), "normal", "Enter should choose the active option");
      assert.equal(await profileValue.textContent(), "Normal");
      assert.equal(await profileButton.getAttribute("aria-expanded"), "false", "choosing should close the list");
      assert.equal(await page.evaluate(() => localStorage.getItem("meeting.bandwidthProfile")), "normal",
        "a list choice should reach the app's change handler");

      await profileButton.click();
      // Each quality says what it sends at most, on the option's own line;
      // each codec says how it compares, under the option's name.
      const optionDetail = (id, label) => page.evaluate(([selectID, name]) =>
        [...document.querySelectorAll(`#${selectID} + .picker .picker__option`)]
          .find((item) => item.querySelector(".picker__option-label")?.textContent === name)
          ?.querySelector(".picker__option-detail")?.textContent, [id, label]);
      assert.match(await optionDetail("profile", "High"), /^up to [\d.]+ (kB\/s|MB\/s)$/, "a fixed quality should show its upload");
      assert.match(await optionDetail("profile", "Automatic"), /^adapts, up to [\d.]+ (kB\/s|MB\/s)$/,
        "Automatic should show the most it sends");
      const detailOffsets = (id) => page.evaluate((selectID) =>
        [...document.querySelectorAll(`#${selectID} + .picker .picker__option`)]
          .filter((item) => item.querySelector(".picker__option-detail"))
          .map((item) => {
            const label = item.querySelector(".picker__option-label").getBoundingClientRect();
            const detail = item.querySelector(".picker__option-detail").getBoundingClientRect();
            return { below: detail.top >= label.bottom - 1, beside: detail.left >= label.right - 1 && detail.top < label.bottom - 1 };
          }), id);
      // Upload quality has no paragraph under its list: the three choices
      // that behave differently each say so under their own name.
      const optionHint = (label) => page.evaluate((name) => {
        const item = [...document.querySelectorAll("#profile + .picker .picker__option")]
          .find((entry) => entry.querySelector(".picker__option-label")?.textContent === name);
        const hint = item?.querySelector(".picker__option-hint");
        if (!hint) return null;
        const labelBox = item.querySelector(".picker__option-label").getBoundingClientRect();
        return { text: hint.textContent, below: hint.getBoundingClientRect().top >= labelBox.bottom - 1 };
      }, label);
      for (const [label, pattern] of [
        ["Automatic", /^Adapts to your connection/],
        ["Custom (my limits)", /^Adapts, but never above/],
        ["Custom fixed (my limits)", /Does not adapt\.$/]
      ]) {
        const hint = await optionHint(label);
        assert.ok(hint && pattern.test(hint.text) && hint.below,
          `${label} should explain itself under its name: ${JSON.stringify(hint)}`);
      }
      assert.equal(await optionHint("High"), null, "a plain fixed quality needs no explanation");
      const profileOffsets = await detailOffsets("profile");
      assert.ok(profileOffsets.length > 0 && profileOffsets.every((item) => item.beside),
        `each upload figure should sit beside its quality's name: ${JSON.stringify(profileOffsets)}`);
      const codecDetails = await page.evaluate(() =>
        [...document.querySelectorAll("#video-codec + .picker .picker__option-detail")].map((item) => item.textContent));
      assert.ok(codecDetails.some((text) => /H\.264/.test(text)), "codec options should say how they compare");
      await page.locator("#profile + .picker .picker__option-label", { hasText: /^Automatic$/ }).click();
      assert.equal(await page.locator("#profile").inputValue(), "auto", "an option click should set the select");
      await fixture.assertPeersConnected("settings pickers");
    }
  },
  {
    name: "audio upload quality caps the audio sender alone and stays local",
    async run(fixture) {
      await joinPair(fixture);
      const pageA = pageFor(fixture, "A");
      const pageB = pageFor(fixture, "B");
      await fixture.openSidebar("A", "#more");
      const remoteAudioQualityBefore = await pageB.locator("#audio-upload-quality").inputValue();

      // What the profile pass writes on the camera sender; an automatic
      // congestion pause may flip `active`, so that is left out. Queued
      // sender-parameter writes finish first: app.js serializes them on the
      // global senderParameterChain.
      const cameraEncodings = () => pageA.evaluate(async () => {
        await senderParameterChain;
        const peer = window.__slowMeetTest.peerConnections.at(-1);
        return peer.getSenders().filter((sender) => sender.track?.kind === "video")
          .map((sender) => (sender.getParameters().encodings || []).map((encoding) => ({
            maxBitrate: encoding.maxBitrate,
            maxFramerate: encoding.maxFramerate,
            scaleResolutionDownBy: encoding.scaleResolutionDownBy
          })));
      });
      const audioCapIs = (bitrate) => pageA.waitForFunction((want) => {
        const peer = window.__slowMeetTest.peerConnections.at(-1);
        const audioSenders = peer.getSenders().filter((sender) => sender.track?.kind === "audio");
        return audioSenders.length > 0 &&
          audioSenders.every((sender) => sender.getParameters().encodings?.[0]?.maxBitrate === want);
      }, bitrate, { timeout: 10000 });
      const hostMax = await pageA.evaluate(() => hostLimits.maxAudioBitrate);

      const before = await cameraEncodings();
      for (const [value, bitrate] of [["low", 24000], ["best", 96000], ["standard", 32000]]) {
        await pageA.locator("#audio-upload-quality").selectOption(value, { force: true });
        await pageA.waitForFunction((want) => localStorage.getItem("meeting.audioUploadQuality") === want, value);
        await audioCapIs(Math.min(bitrate, hostMax));
        assert.equal(await pageB.locator("#audio-upload-quality").inputValue(), remoteAudioQualityBefore);
      }
      assert.deepEqual(await cameraEncodings(), before,
        "an audio upload quality change must leave the camera sender's encodings alone");

      // Automatic hands the audio cap back to the video profile.
      await pageA.locator("#profile").selectOption("very-slow", { force: true });
      await pageA.locator("#audio-upload-quality").selectOption("auto", { force: true });
      await pageA.waitForFunction(() => localStorage.getItem("meeting.audioUploadQuality") === "auto");
      await audioCapIs(Math.min(24000, hostMax));
      await fixture.assertPeersConnected("audio upload quality settings");
    }
  },
  {
    name: "keyboard shortcuts, focus restoration, and sidebar focus trap",
    async run(fixture) {
      await fixture.join("A", "Alice");
      await fixture.waitForConnected("A");
      const page = pageFor(fixture, "A");

      const toolbarControls = await page.locator(".meeting-toolbar .control-button:visible").evaluateAll((buttons) =>
        buttons.map((button) => ({ id: button.id, label: button.getAttribute("aria-label")?.trim() || "" })));
      assert.ok(toolbarControls.length > 0, "meeting toolbar should expose visible controls");
      for (const { id, label } of toolbarControls) {
        assert.ok(label, `${id || "toolbar control"} should have an accessible name`);
        const namedButton = page.getByRole("button", { name: label, exact: true });
        assert.equal(await namedButton.count(), 1, `${id} should be discoverable by its accessible name: ${label}`);
        assert.equal(await namedButton.getAttribute("id"), id,
          `${id} accessible name should identify the same toolbar control`);
      }

      const moreButton = page.getByRole("button", { name: "Open more meeting controls", exact: true });
      await moreButton.focus();
      await page.keyboard.press("Enter");
      // Beside the toolbar the sidebar is a region, and Tab walks on out of it
      // to Mic and Leave.
      const sidebarRegion = page.getByRole("complementary", { name: "Settings", exact: true });
      await sidebarRegion.waitFor({ state: "visible" });
      await sidebarRegion.evaluate((element) => {
        const focusable = [...element.querySelectorAll("button, select, input, summary, textarea, [tabindex]")]
          .filter((item) => !item.disabled && item.tabIndex >= 0 && item.offsetParent !== null && item.checkVisibility());
        focusable.at(-1).focus();
      });
      await page.keyboard.press("Tab");
      assert.equal(await page.evaluate(() => document.querySelector("#meeting-sidebar").contains(document.activeElement)), false,
        "the desktop sidebar must not trap Tab");
      // Where it covers the stage (900 px and narrower) it is a modal dialog.
      const desktopViewport = page.viewportSize();
      await page.setViewportSize({ width: 800, height: desktopViewport.height });
      const sidebar = page.getByRole("dialog", { name: "Settings", exact: true });
      await sidebar.waitFor({ state: "visible" });
      const focusOrder = await sidebar.evaluate((element) => [...element.querySelectorAll(
        "button, select, input, summary, textarea, [tabindex]"
      )].filter((item) => !item.disabled && item.tabIndex >= 0 && item.offsetParent !== null && item.checkVisibility()).length);
      assert.ok(focusOrder > 1, "settings sidebar should expose multiple focus targets");
      await sidebar.evaluate((element) => {
        const focusable = [...element.querySelectorAll("button, select, input, summary, textarea, [tabindex]")]
          .filter((item) => !item.disabled && item.tabIndex >= 0 && item.offsetParent !== null && item.checkVisibility());
        focusable.at(-1).focus();
      });
      await page.keyboard.press("Tab");
      assert.equal(await page.evaluate(() => document.activeElement?.id), "close-sidebar");
      await page.keyboard.press("Shift+Tab");
      assert.equal(await sidebar.evaluate((element) => {
        const focusable = [...element.querySelectorAll("button, select, input, summary, textarea, [tabindex]")]
          .filter((item) => !item.disabled && item.tabIndex >= 0 && item.offsetParent !== null && item.checkVisibility());
        return document.activeElement === focusable.at(-1);
      }), true);
      await page.keyboard.press("Escape");
      await page.waitForFunction(() => document.querySelector("#meeting-sidebar")?.getAttribute("aria-hidden") === "true");
      assert.equal(await page.evaluate(() => document.activeElement?.id), "more");
      await page.setViewportSize(desktopViewport);

      await page.keyboard.press("c");
      const chat = page.getByRole("complementary", { name: "Meeting chat", exact: true });
      await chat.waitFor({ state: "visible" });
      await page.waitForFunction(() => document.activeElement?.id === "chat-input", null, { timeout: 3000 });
      assert.equal(await page.evaluate(() => document.activeElement?.id), "chat-input");
      await page.keyboard.press("Escape");
      await page.waitForFunction(() => document.querySelector("#chat-rail")?.hidden === true);
      await page.waitForFunction(() => document.activeElement?.id === "chat", null, { timeout: 3000 });
      assert.equal(await page.evaluate(() => document.activeElement?.id), "chat");
    }
  },
  {
    name: "axe checks on prejoin and meeting surfaces",
    async run(fixture) {
      await openPrejoin(fixture, "A");
      await fixture.checkAxe("A", "prejoin");
      await fixture.join("A", "Alice");
      await fixture.waitForConnected("A");
      await fixture.checkAxe("A", "meeting");
    }
  },
  {
    name: "meeting layout remains within 375, 768, and 1440 pixel viewports",
    async run(fixture) {
      await joinPair(fixture);
      for (const width of [375, 768, 1440]) {
        const height = width === 375 ? 812 : width === 768 ? 900 : 1000;
        await Promise.all([
          fixture.setViewport("A", width, height),
          fixture.setViewport("B", width, height)
        ]);
        await assertNoHorizontalOverflow(pageFor(fixture, "A"), width);
        await assertNoHorizontalOverflow(pageFor(fixture, "B"), width);
        await pageFor(fixture, "A").waitForFunction(() =>
          [document.querySelector("#participants"), document.querySelector("#pinned-layout")]
            .some((surface) => surface && !surface.hidden && surface.offsetParent !== null));
      }
      await fixture.assertPeersConnected("responsive layout widths");
    }
  },
  {
    name: "reload, signaling reconnect, leave, and rejoin lifecycle",
    async run(fixture) {
      await joinPair(fixture);
      const pageA = pageFor(fixture, "A");
      const pageB = pageFor(fixture, "B");

      await pageA.reload();
      await pageA.locator("#join-form").waitFor({ state: "visible" });
      // Let the local server's one-second reconnect reservation expire before rejoining.
      await pageA.waitForTimeout(1100);
      await submitPrejoin(pageA, "Alice", fixture.password);
      await fixture.waitForConnected("A");
      await fixture.waitForStability(1000, 30000);
      await waitForParticipantNames(pageFor(fixture, "A"), ["Alice", "Bob"]);
      await waitForParticipantNames(pageFor(fixture, "B"), ["Alice", "Bob"]);
      await fixture.refreshPeerBaseline();
      await fixture.assertPeersConnected("after page reload and rejoin");
      await fixture.assertNoDuplicateParticipants();

      await pageA.evaluate(() => {
        const socket = window.__slowMeetTest?.sockets?.at(-1);
        if (!socket || socket.readyState !== WebSocket.OPEN) {
          throw new Error("expected an open signaling socket before reconnect check");
        }
        socket.close(4001, "participant flow reconnect check");
      });
      await pageA.waitForFunction(() =>
        ["#status", "#meeting-status"].some((selector) =>
          /Reconnecting/i.test(document.querySelector(selector)?.textContent || "")),
      null, { timeout: 10000 });
      await pageA.waitForFunction(() => window.__slowMeetTest?.sockets?.at(-1)?.readyState === WebSocket.OPEN,
        null, { timeout: 30000 });
      await fixture.waitForConnected("A");
      await fixture.waitForStability(1000, 30000);
      await fixture.refreshPeerBaseline();
      await fixture.assertPeersConnected("after signaling reconnect");

      await pageA.locator("#leave").click();
      await pageA.locator("#meeting-ended").waitFor({ state: "visible" });
      await pageB.waitForFunction((selector) =>
        document.querySelectorAll(selector).length === 1,
      participantTileSelector, { timeout: 10000 });
      // The join form still holds the name and password of the meeting just
      // left, so Rejoin joins directly instead of stopping at the form.
      assert.equal((await pageA.locator("#rejoin").textContent()).trim(), "Rejoin meeting");
      const peersBeforeRejoin = (await fixture.diagnostics("A")).peerConnectionCount;
      await pageA.locator("#rejoin").click();
      await pageA.locator("#meeting").waitFor({ state: "visible", timeout: 20000 });
      await pageA.waitForFunction((count) => (window.__slowMeetTest?.peerConnections?.length ?? 0) > count,
        peersBeforeRejoin, { timeout: 20000 });
      await fixture.waitForConnected("A");
      await fixture.waitForStability(1000, 30000);
      await fixture.refreshPeerBaseline();
      await fixture.assertPeersConnected("after leave and rejoin");
      await fixture.assertNoDuplicateParticipants();
      await waitForParticipantNames(pageFor(fixture, "A"), ["Alice", "Bob"]);
      await waitForParticipantNames(pageFor(fixture, "B"), ["Alice", "Bob"]);
    }
  }
];

module.exports = { scenarios };
