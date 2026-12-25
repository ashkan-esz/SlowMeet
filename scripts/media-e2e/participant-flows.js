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
    // and its choices, either as chips under the name (the camera and screen
    // share limits) or in a list that opens under the row. The two upload
    // qualities show as sliders instead. Each select stays as the source of
    // truth, so the two must move together in both directions, and the keys
    // a row uses must stay with it.
    name: "settings pickers mirror their selects",
    async run(fixture) {
      const page = pageFor(fixture, "A");
      const buttonFor = (id) => page.locator(`#${id} + .picker [role="combobox"]`);
      const optionsFor = (id) => page.locator(`#${id} + .picker .picker__option`);
      const expanded = (id) => buttonFor(id).getAttribute("aria-expanded");
      const waitForClosed = (id) => page.waitForFunction((selectID) =>
        document.querySelector(`#${selectID} + .picker [role="combobox"]`)?.getAttribute("aria-expanded") === "false",
      id, { timeout: 5000 });
      const stored = (key) => page.evaluate((name) => localStorage.getItem(name), key);

      // The join page's connection types explain themselves under their own
      // names. One the server does not offer gives the reason instead.
      await page.locator("#join-form").waitFor({ state: "visible" });
      await buttonFor("join-connection-method").click();
      const hints = await optionsFor("join-connection-method").evaluateAll((items) => items.map((item) => {
        const label = item.querySelector(".picker__option-label");
        const disabled = item.getAttribute("aria-disabled") === "true";
        const note = item.querySelector(disabled ? ".picker__option-detail" : ".picker__option-hint");
        return { label: label.textContent, disabled, note: note?.textContent || "", shown: Boolean(note) && note.checkVisibility(),
          below: Boolean(note) && note.getBoundingClientRect().top >= label.getBoundingClientRect().bottom - 1 };
      }));
      assert.ok(hints.some((item) => !item.disabled) &&
        hints.every((item) => item.note && item.shown && (item.disabled || item.below)),
        `each connection type should explain itself under its name: ${JSON.stringify(hints)}`);
      await page.keyboard.press("Escape");
      assert.equal(await expanded("join-connection-method"), "false", "Escape should close the join page's list");

      await joinPair(fixture);
      await fixture.openSidebar("A", "#more");
      const noteShown = (id) => page.evaluate((noteID) =>
        document.getElementById(noteID).getBoundingClientRect().height > 2, id);

      // The camera limits, the codec and the screen share limits sit behind
      // Advanced, which is closed each time the Bandwidth group opens.
      const chipRows = ["camera-quality", "video-fps-cap", "video-bitrate-cap", "screen-fps-cap", "screen-bitrate-cap"];
      const chipsFor = (id) => page.locator(`#${id} + .picker .picker__chip`);
      for (const id of chipRows) {
        assert.equal(await chipsFor(id).first().isVisible(), false, `#${id} should wait behind Advanced`);
      }
      await page.locator("#bandwidth-advanced").click();
      for (const id of chipRows) {
        assert.equal(await chipsFor(id).first().isVisible(), true, `#${id} should show its chips under Advanced`);
        assert.equal(await buttonFor(id).isVisible(), false, `#${id} should not show a list button beside its chips`);
      }

      // What a chip row shows: the value in force at the end of its name
      // line, the checked chip, and the one chip Tab reaches.
      const chipRow = (id) => page.evaluate((selectID) => {
        const picker = document.querySelector(`#${selectID} + .picker`);
        const names = (selector) => [...picker.querySelectorAll(selector)]
          .map((chip) => chip.getAttribute("aria-label") || chip.textContent);
        const value = picker.querySelector(".picker__chip-value");
        return {
          value: value.checkVisibility() ? value.textContent : null,
          checked: names('.picker__chip[aria-checked="true"]'),
          tabbable: names('.picker__chip[tabindex="0"]')
        };
      }, id);
      const waitForChipValue = (id, text) => page.waitForFunction(([selectID, want]) =>
        document.querySelector(`#${selectID} + .picker .picker__chip-value`)?.textContent === want,
      [id, text], { timeout: 5000 });
      const assertChip = async (id, name, message) => {
        await waitForChipValue(id, name);
        assert.deepEqual(await chipRow(id), { value: name, checked: [name], tabbable: [name] }, message);
      };
      const sliderText = (id) => page.evaluate((sliderID) => {
        const line = document.querySelector(`#${sliderID} .quality-slider__value`);
        return line.checkVisibility() ? line.textContent.trim() : null;
      }, id);
      const waitForSlider = (id, pattern) => page.waitForFunction(([sliderID, source]) =>
        new RegExp(source).test(document.querySelector(`#${sliderID} .quality-slider__value`)?.textContent.trim() || ""),
      [id, pattern.source], { timeout: 5000 });

      // Under Automatic the ladder decides what is sent, so the quality
      // slider and the three camera rows it drives name Automatic and the
      // value in force. A fixed quality hands each row back to its own choice.
      await page.locator("#profile").selectOption("auto", { force: true });
      await waitForSlider("profile-slider", /^Automatic · \S/);
      assert.match(await sliderText("profile-slider"), /^Automatic · .+ adapts, up to [\d.]+ (kB\/s|MB\/s)$/,
        "Automatic should show the step in force and the most it sends");
      // Automatic is the checked chip in each, the group's header shows the
      // applied step, and choosing the checked chip changes nothing. Screen
      // share keeps an Automatic of its own, shown in the same way.
      for (const [id, pattern, what] of [
        ["camera-quality", /^Automatic · \d+×\d+$/, "Resolution should show the applied size"],
        ["video-fps-cap", /^Automatic · \d+ FPS$/, "Frame rate should show the applied rate"],
        ["video-bitrate-cap", /^Automatic · [\d.]+ (kB\/s|MB\/s)$/, "Max bitrate should show the applied budget"],
        ["screen-fps-cap", /^Automatic · \d+ FPS$/, "Screen share frame rate should show its applied rate"],
        ["screen-bitrate-cap", /^Automatic · [\d.]+ (kB\/s|MB\/s)$/, "Screen share max bitrate should show its applied budget"]
      ]) {
        const row = await chipRow(id);
        assert.match(row.value || "", pattern, what);
        assert.deepEqual(row.checked, ["Automatic"], `#${id} should check Automatic under Automatic`);
        assert.deepEqual(row.tabbable, ["Automatic"], `Tab should reach #${id} at its checked chip`);
      }
      assert.match(await page.locator("#bandwidth-group-hint").textContent(), /^Automatic · [^·]+$/,
        "the Bandwidth header should show the applied step and nothing else");
      const fpsBefore = await page.locator("#video-fps-cap").inputValue();
      await page.locator('#video-fps-cap + .picker .picker__chip[aria-checked="true"]').click();
      assert.equal(await page.locator("#video-fps-cap").inputValue(), fpsBefore, "choosing the checked Automatic must change nothing");
      assert.equal(await page.locator("#profile").inputValue(), "auto", "choosing the checked Automatic must stay on Automatic");

      // Audio has an Automatic of its own as well.
      assert.match(await sliderText("audio-quality-slider") || "", /^Automatic · [\d.]+ kB\/s$/,
        "Audio upload quality should show its applied bitrate");
      await page.locator("#audio-upload-quality").selectOption("low", { force: true });
      await waitForSlider("audio-quality-slider", /^Low · 3 kB\/s$/);
      await page.locator("#audio-upload-quality").selectOption("auto", { force: true });

      await page.locator("#profile").selectOption("high", { force: true });
      await waitForSlider("profile-slider", /^High up to [\d.]+ (kB\/s|MB\/s)$/);
      await assertChip("video-fps-cap", "24 FPS", "a fixed quality should show and check its own frame rate");
      await assertChip("video-bitrate-cap", "81 kB/s", "a fixed quality should show and check its own bitrate");
      await assertChip("camera-quality", "480p", "a fixed quality should set the resolution to its own size");
      assert.equal(await page.locator("#camera-quality").inputValue(), "480p");
      await page.locator("#profile").selectOption("normal", { force: true });
      await waitForChipValue("camera-quality", "360p");
      await page.locator("#profile").selectOption("high", { force: true });
      await waitForChipValue("camera-quality", "480p");

      // Every camera quality has a chip, apart from Off, which the camera
      // button covers. A click on one sets the select and reaches the app.
      const chipNames = await chipsFor("camera-quality").evaluateAll((chips) => chips
        .filter((chip) => chip.checkVisibility()).map((chip) => chip.getAttribute("aria-label") || chip.textContent));
      assert.deepEqual(chipNames, ["Automatic", ...cameraQualities.filter((value) => value !== "off")],
        "every camera quality should have a chip");
      await chipsFor("camera-quality").filter({ hasText: /^720p$/ }).click();
      assert.equal(await page.locator("#camera-quality").inputValue(), "720p", "choosing a chip should set the select");
      assert.equal(await stored("meeting.cameraQuality"), "720p", "choosing a chip should reach the app's change handler");
      await assertChip("camera-quality", "720p", "the chosen chip should be the checked one");
      await page.locator("#camera-quality").selectOption("360p", { force: true });
      await assertChip("camera-quality", "360p", "a chip row should follow its select");

      // The row's name leads to the checked chip. Arrow keys only move along
      // the chips; Enter chooses.
      const focusedChip = () => page.evaluate(() => document.activeElement?.closest("#camera-quality + .picker .picker__chip")?.textContent);
      await page.locator('label[for="camera-quality"]').click();
      assert.equal(await focusedChip(), "360p", "clicking a chip row's name should focus its checked chip");
      await page.keyboard.press("ArrowRight");
      assert.equal(await focusedChip(), "240p", "ArrowRight should move to the next chip");
      await page.keyboard.press("ArrowUp");
      await page.keyboard.press("ArrowLeft");
      assert.equal(await focusedChip(), "480p", "ArrowUp and ArrowLeft should move to the chip before");
      assert.equal(await page.locator("#camera-quality").inputValue(), "360p", "moving along the chips must not choose one");
      assert.deepEqual((await chipRow("camera-quality")).checked, ["360p"], "moving along the chips must not check one");
      await page.keyboard.press("Enter");
      assert.equal(await page.locator("#camera-quality").inputValue(), "480p", "Enter should choose the focused chip");
      assert.equal(await stored("meeting.cameraQuality"), "480p", "a chip chosen by key should reach the app's change handler");
      await assertChip("camera-quality", "480p", "the chip chosen by key should be the checked one");

      // Codec opens a list under its row. Its name opens it too.
      const codecValues = await page.locator("#video-codec").evaluate((select) => [...select.options].map((option) => option.value));
      assert.ok(["vp8", "vp9"].every((codec) => codecValues.includes(codec)), `VP8 and VP9 should be offered: ${codecValues}`);
      const codecValue = page.locator("#video-codec + .picker .picker__value");
      await page.locator('label[for="video-codec"]').click();
      assert.equal(await expanded("video-codec"), "true", "clicking a row's name should open it");
      assert.equal(await optionsFor("video-codec").count(), codecValues.length, "every codec should be listed");
      await optionsFor("video-codec").filter({ hasText: /^VP9/ }).click();
      assert.equal(await page.locator("#video-codec").inputValue(), "vp9", "choosing in a row should set the select");
      assert.equal(await stored("meeting.videoCodec"), "vp9", "choosing in a row should reach the app's change handler");
      assert.equal(await codecValue.textContent(), "VP9");
      assert.equal(await expanded("video-codec"), "false", "choosing should close the row");

      // A row's help note shows only while the row is open, and opening one
      // row closes another.
      assert.equal(await noteShown("video-codec-note"), false, "a note should stay hidden until its row opens");
      // Camera sits right under Microphone's open list. That list must not
      // close while the button is held: the row would slide away from under
      // the pointer and the click would open nothing.
      await buttonFor("settings-mic").click();
      await buttonFor("settings-camera").click();
      assert.equal(await expanded("settings-camera"), "true", "one click should open a row under an open one");
      await waitForClosed("settings-mic");
      // A switch under an open list takes the first click too.
      await buttonFor("settings-language").click();
      const selfViewBefore = await page.locator("#self-view").isChecked();
      await page.locator('label[for="self-view"] .switch').click();
      assert.equal(await page.locator("#self-view").isChecked(), !selfViewBefore, "one click should flip a switch under an open row");
      await page.locator('label[for="self-view"] .switch').click();
      assert.equal(await page.locator("#self-view").isChecked(), selfViewBefore);
      await waitForClosed("settings-language");
      // With the open row scrolled off the top, its list closing must not
      // carry the clicked row out of the panel with it: the row stays where
      // it was pressed. Chromium's scroll anchoring does that by itself, so
      // the check runs again without it, as in a browser that has none.
      const codecTop = () => buttonFor("video-codec").evaluate((button) => button.getBoundingClientRect().top);
      for (const anchoring of ["auto", "none"]) {
        await page.locator("#meeting-sidebar").evaluate((panel, value) => { panel.style.overflowAnchor = value; }, anchoring);
        await buttonFor("settings-connection-method").click();
        await buttonFor("video-codec").evaluate((button) => {
          let scroller = button.parentElement;
          while (scroller && !(scroller.scrollHeight > scroller.clientHeight &&
              /auto|scroll/.test(getComputedStyle(scroller).overflowY))) scroller = scroller.parentElement;
          scroller.scrollTop += button.getBoundingClientRect().top - (scroller.getBoundingClientRect().top + 150);
        });
        const codecTopBefore = await codecTop();
        assert.equal(await expanded("settings-connection-method"), "true", "the row above should still be open for this check");
        assert.ok(await page.evaluate(() =>
          document.querySelector("#settings-connection-method + .picker .picker__list").getBoundingClientRect().bottom <
            document.querySelector("#meeting-sidebar").getBoundingClientRect().top),
        "the open row should be scrolled off the top for this check");
        await buttonFor("video-codec").click();
        await waitForClosed("settings-connection-method");
        assert.equal(await expanded("video-codec"), "true", "the clicked row should open");
        assert.ok(Math.abs(await codecTop() - codecTopBefore) <= 4,
          `the clicked row should stay where it was pressed (scroll anchoring ${anchoring}): ${codecTopBefore} -> ${await codecTop()}`);
        assert.equal(await noteShown("video-codec-note"), true, "an open row should show its note");
        await buttonFor("video-codec").click();
        assert.equal(await noteShown("video-codec-note"), false, "closing a row should hide its note again");
      }
      await page.locator("#meeting-sidebar").evaluate((panel) => { panel.style.overflowAnchor = ""; });

      const sidebarOpen = () => page.evaluate(() =>
        document.querySelector("#meeting-sidebar")?.getAttribute("aria-hidden") === "false");
      await page.locator("#video-codec").selectOption("auto", { force: true });
      await page.waitForFunction(() =>
        /^Automatic/.test(document.querySelector("#video-codec + .picker .picker__value")?.textContent || ""),
      null, { timeout: 5000 });
      await buttonFor("video-codec").focus();
      await page.keyboard.press("Enter");
      assert.equal(await expanded("video-codec"), "true", "Enter should open the list");
      await page.keyboard.press("Escape");
      assert.equal(await expanded("video-codec"), "false", "Escape should close the list");
      assert.equal(await sidebarOpen(), true, "Escape in an open list must not close the sidebar");

      await page.keyboard.press("ArrowDown");
      assert.equal(await expanded("video-codec"), "true", "ArrowDown should open the list");
      // "v" turns the camera off and "c" opens chat as page shortcuts; inside
      // an open list both are type-ahead.
      const cameraState = () => page.locator("#camera").getAttribute("aria-pressed");
      const cameraBefore = await cameraState();
      const firstV = await optionsFor("video-codec").evaluateAll((items) => items
        .map((item) => item.querySelector(".picker__option-label").textContent).find((label) => label.startsWith("V")));
      await page.keyboard.press("v");
      assert.equal(await page.evaluate(() =>
        document.querySelector("#video-codec + .picker .picker__option.is-active .picker__option-label")?.textContent), firstV,
      "a letter should move to the option that starts with it");
      assert.ok(cameraBefore, "the camera button should report its state");
      assert.equal(await cameraState(), cameraBefore, "type-ahead must not trigger the page's camera shortcut");
      await page.keyboard.press("c");
      assert.equal(await sidebarOpen(), true, "type-ahead must not trigger the page's chat shortcut");
      assert.equal(await page.locator("#chat-rail").isVisible(), false, "type-ahead must not open chat");
      await page.keyboard.press("Home");
      for (let step = codecValues.indexOf("vp8"); step > 0; step -= 1) await page.keyboard.press("ArrowDown");
      await page.keyboard.press("Enter");
      assert.equal(await page.locator("#video-codec").inputValue(), "vp8", "Enter should choose the active option");
      assert.equal(await codecValue.textContent(), "VP8");
      assert.equal(await expanded("video-codec"), "false", "choosing should close the list");
      assert.equal(await stored("meeting.videoCodec"), "vp8", "a list choice should reach the app's change handler");

      // Each codec says how it compares, under its own name.
      await buttonFor("video-codec").click();
      const codecDetails = await optionsFor("video-codec").evaluateAll((items) => items
        .filter((item) => item.querySelector(".picker__option-detail"))
        .map((item) => {
          const label = item.querySelector(".picker__option-label").getBoundingClientRect();
          const detail = item.querySelector(".picker__option-detail");
          return { text: detail.textContent, below: detail.checkVisibility() && detail.getBoundingClientRect().top >= label.bottom - 1 };
        }));
      assert.ok(codecDetails.some((item) => /H\.264/.test(item.text)), "codec options should say how they compare");
      assert.ok(codecDetails.every((item) => item.below),
        `each codec's comparison should sit under its name: ${JSON.stringify(codecDetails)}`);
      await optionsFor("video-codec").first().click();
      assert.equal(await page.locator("#video-codec").inputValue(), "auto", "an option click should set the select");

      // The upload quality list stays off screen behind its slider, but its
      // entries still carry each quality's figure and explanation. The slider
      // shows the figures, checked above.
      assert.equal(await buttonFor("profile").isVisible(), false, "the slider should stand in for the upload quality list");
      const qualities = Object.fromEntries(await optionsFor("profile").evaluateAll((items) => items.map((item) => [
        item.querySelector(".picker__option-label").textContent,
        { detail: item.querySelector(".picker__option-detail")?.textContent, hint: item.querySelector(".picker__option-hint")?.textContent }
      ])));
      assert.match(qualities.High.detail, /^up to [\d.]+ (kB\/s|MB\/s)$/, "a fixed quality should carry its upload");
      assert.match(qualities.Automatic.detail, /^adapts, up to [\d.]+ (kB\/s|MB\/s)$/, "Automatic should carry the most it sends");
      assert.match(qualities.Automatic.hint, /^Adapts to your connection/);
      assert.match(qualities["Custom (my limits)"].hint, /^Adapts, but never above/);
      assert.match(qualities["Custom fixed (my limits)"].hint, /Does not adapt\.$/);
      assert.equal(qualities.High.hint, undefined, "a plain fixed quality needs no explanation");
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
