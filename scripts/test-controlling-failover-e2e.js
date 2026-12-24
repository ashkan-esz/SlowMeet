#!/usr/bin/env node

// Browser end-to-end check for the SFU's ICE failover while it is the
// controlling agent (third_party/README.md, change 3).
//
// After the SFU offers an ICE restart, Chrome answers it as controlled and the
// SFU's pion agent becomes controlling for the rest of the call. This test
// makes that happen, waits FAILOVER_E2E_WAIT_SECONDS (default 5; use 60 or
// more to see whether Chrome still keeps its backup relay connection alive
// by then), and then drops the direct UDP path between Alice's Chromium and
// the SFU, in both directions, with a tc filter on the loopback of a private
// network namespace. The TURN-over-TCP relay legs use other ports and keep
// working. It measures how long Alice's downlink (Bob's audio through the
// SFU) and uplink stay silent, and whether the SFU moved to the relay by
// itself (its failover log line) before Alice's app asked for an ICE
// restart.
//
// With FAILOVER_E2E_MODE=return (make test-return-to-direct-e2e) it checks the
// way back instead: the direct path is down for RETURN_E2E_OUTAGE_SECONDS
// (default 4) while ICE restarts, so the call comes up on the relay, and must
// move to the direct path by itself once that works again.
//
// FAILOVER_E2E_RTT_MS adds a round trip to everything in the namespace (the
// relay path has two legs, so it gets twice that).
//
// Run through scripts/test-controlling-failover-e2e-netns.sh (make
// test-controlling-failover-e2e): it needs root in a user and network
// namespace for tc, and changes nothing outside it.

const assert = require("node:assert/strict");
const { execFileSync, spawn } = require("node:child_process");
const fs = require("node:fs");
const net = require("node:net");
const os = require("node:os");
const path = require("node:path");
const { setTimeout: delay } = require("node:timers/promises");
const { chromium } = require("playwright-core");

const root = path.join(__dirname, "..");
const meetingPassword = "controlling-failover-e2e-password";
const turnSecret = "controlling-failover-e2e-secret";
const waitSeconds = Number(process.env.FAILOVER_E2E_WAIT_SECONDS || 5);
const recoveryBudgetMs = Number(process.env.FAILOVER_E2E_BUDGET_MS || 10000);
const observeMs = 30000;
const withRestart = process.env.FAILOVER_E2E_RESTART !== "0";
const returnMode = process.env.FAILOVER_E2E_MODE === "return";
const outageSeconds = Number(process.env.RETURN_E2E_OUTAGE_SECONDS || 4);
const returnBudgetMs = 30000;
const roundTripMs = Number(process.env.FAILOVER_E2E_RTT_MS || 0);

if (process.env.FAILOVER_E2E_NETNS !== "1") {
  console.error("run through scripts/test-controlling-failover-e2e-netns.sh: tc must only touch a private namespace");
  process.exit(2);
}

function findChrome() {
  const candidates = [
    process.env.CHROMIUM_PATH,
    process.env.CHROME_PATH,
    "/usr/bin/chromium",
    "/usr/bin/chromium-browser",
    "/usr/bin/google-chrome",
    "/opt/google/chrome/chrome"
  ].filter(Boolean);
  return candidates.find((candidate) => fs.existsSync(candidate));
}

async function reserveLocalPort() {
  const server = net.createServer();
  await new Promise((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", resolve);
  });
  const { port } = server.address();
  await new Promise((resolve) => server.close(resolve));
  return port;
}

function startProcess(command, args, env) {
  const output = [];
  const handle = spawn(command, args, {
    cwd: root, env: { ...process.env, ...env }, detached: true, stdio: ["ignore", "pipe", "pipe"]
  });
  handle.stdout.on("data", (chunk) => output.push(chunk.toString()));
  handle.stderr.on("data", (chunk) => output.push(chunk.toString()));
  const stop = async () => {
    if (handle.exitCode !== null) return;
    try {
      process.kill(-handle.pid, "SIGTERM");
    } catch (_) {
      handle.kill("SIGTERM");
    }
    await Promise.race([new Promise((resolve) => handle.once("exit", resolve)), delay(5000)]);
    if (handle.exitCode === null) {
      try {
        process.kill(-handle.pid, "SIGKILL");
      } catch (_) {
        handle.kill("SIGKILL");
      }
    }
  };
  return { handle, output, stop };
}

async function waitFor(check, description, processInfo, timeoutMs = 60000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (processInfo.handle.exitCode !== null) {
      throw new Error(`${description}: process exited (code ${processInfo.handle.exitCode})\n${processInfo.output.join("")}`);
    }
    const value = await check();
    if (value) return value;
    await delay(200);
  }
  throw new Error(`${description}: timed out\n${processInfo.output.join("")}`);
}

async function join(browser, baseURL, name) {
  const context = await browser.newContext({ permissions: ["camera", "microphone"] });
  const page = await context.newPage();
  if (!withRestart || roundTripMs) {
    // On localhost the direct pair connects before Chrome starts on its TURN
    // servers, and it then stops gathering. An answer that takes as long as a
    // real one leaves it the time (a TURN allocation takes several round trips).
    await page.addInitScript((answerDelay) => {
      const apply = RTCPeerConnection.prototype.setRemoteDescription;
      RTCPeerConnection.prototype.setRemoteDescription = async function (description) {
        if (description?.type === "answer") await new Promise((resolve) => setTimeout(resolve, answerDelay));
        return apply.call(this, description);
      };
    }, 300 + 10 * roundTripMs);
  }
  await page.addInitScript(() => {
    window.__e2e = { restarts: [], peers: [], sockets: [] };
    const NativeWebSocket = window.WebSocket;
    window.WebSocket = class extends NativeWebSocket {
      constructor(...args) {
        super(...args);
        window.__e2e.sockets.push(this);
      }
      send(data) {
        try {
          const message = JSON.parse(data);
          if (message.type === "ice_restart") {
            window.__e2e.restarts.push({ at: Date.now(), reason: message.reason || "recovery" });
          }
          if (message.type === "candidate") {
            const typ = / typ (\w+)/.exec(message.candidate || "")?.[1] || "end";
            const ufrag = / ufrag (\S+)/.exec(message.candidate || "")?.[1] || "";
            window.__e2e.sentCandidates = window.__e2e.sentCandidates || [];
            window.__e2e.sentCandidates.push(`${typ}:${ufrag}@${Date.now() % 100000}`);
          }
          if (message.type === "answer" || message.type === "offer") {
            window.__e2e.sentCandidates = window.__e2e.sentCandidates || [];
            const ufrag = /a=ice-ufrag:(\S+)/.exec(message.sdp || "")?.[1] || "";
            window.__e2e.sentCandidates.push(`${message.type}:${ufrag}@${Date.now() % 100000}`);
          }
        } catch (_) {
          // Non-JSON frames are not signaling messages.
        }
        return super.send(data);
      }
    };
    const NativePeerConnection = window.RTCPeerConnection;
    window.__e2e.gathered = [];
    window.RTCPeerConnection = class extends NativePeerConnection {
      constructor(...args) {
        super(...args);
        window.__e2e.peers.push(this);
        this.addEventListener("icecandidate", (event) => {
          if (event.candidate) window.__e2e.gathered.push(`${event.candidate.type}/${event.candidate.protocol}`);
        });
        this.addEventListener("icecandidateerror", (event) => {
          window.__e2e.gathered.push(`error ${event.errorCode} ${event.url} ${event.errorText}`);
        });
      }
    };
  });
  page.on("pageerror", (error) => console.error(`[${name}] page error: ${error.message}`));
  await page.goto(baseURL);
  await page.fill("#name", name);
  await page.fill("#password", meetingPassword);
  await page.waitForFunction(() => {
    const option = document.querySelector("#join-connection-method option[value=\"auto\"]");
    return option && !option.disabled;
  }, null, { timeout: 15000 });
  await delay(1000);
  await page.selectOption("#join-connection-method", "auto");
  await page.evaluate(() => document.querySelector("#join-form").requestSubmit());
  await page.waitForFunction(() => window.__e2e.peers[0]?.connectionState === "connected", null, { timeout: 30000 });
  return page;
}

async function setPressed(page, selector) {
  const button = page.locator(selector);
  if (await button.getAttribute("aria-pressed") !== "true") await button.click();
  await page.waitForFunction((buttonSelector) =>
    document.querySelector(buttonSelector)?.getAttribute("aria-pressed") === "true", selector, { timeout: 15000 });
}

// The meeting peer's selected pair, ICE role, and candidate pairs by type.
function iceState(page) {
  return page.evaluate(async () => {
    const meetingPeer = window.__e2e.peers[0];
    const stats = await meetingPeer.getStats();
    let pair = null;
    const pairs = [];
    const localCandidates = [];
    // Pairs of an ICE session before the last restart stay in the statistics.
    const ufrag = /a=ice-ufrag:(\S+)/.exec(meetingPeer.currentLocalDescription?.sdp || "")?.[1];
    stats.forEach((stat) => {
      if (stat.type === "transport" && stat.selectedCandidatePairId) pair = stats.get(stat.selectedCandidatePairId);
      if (stat.type === "local-candidate") {
        localCandidates.push(`${stat.candidateType}/${stat.relayProtocol || stat.protocol}`);
      }
      if (stat.type === "candidate-pair") {
        const local = stats.get(stat.localCandidateId);
        pairs.push({ local: local?.candidateType, ufrag: local?.usernameFragment, state: stat.state, received: stat.lastPacketReceivedTimestamp });
      }
    });
    const local = pair && stats.get(pair.localCandidateId);
    const remote = pair && stats.get(pair.remoteCandidateId);
    const transport = meetingPeer.getSenders().find((sender) => sender.transport)?.transport?.iceTransport;
    return {
      connection: meetingPeer.connectionState,
      ice: meetingPeer.iceConnectionState,
      role: transport?.role || null,
      path: local ? `${local.candidateType}/${local.relayProtocol || local.protocol}` : null,
      localPort: local?.port || null,
      localAddress: local?.address || null,
      remotePort: remote?.port || null,
      remoteAddress: remote?.address || null,
      relayPairs: pairs.filter((candidate) => candidate.local === "relay" && candidate.ufrag === ufrag).map((candidate) => candidate.state),
      oldRelayPairs: pairs.filter((candidate) => candidate.local === "relay" && candidate.ufrag !== ufrag).length,
      allPairs: pairs.map((candidate) => `${candidate.local}:${candidate.state}`),
      localCandidates,
      iceServers: meetingPeer.getConfiguration().iceServers.map((server) =>
        `${[].concat(server.urls).join(" ")} user=${server.username ? "yes" : "no"} cred=${server.credential ? "yes" : "no"}`),
      policy: meetingPeer.getConfiguration().iceTransportPolicy,
      restarts: window.__e2e.restarts.slice()
    };
  });
}

// Samples inbound audio packets every 50 ms.
function startAudioMonitor(page) {
  return page.evaluate(() => {
    const monitor = { at: [], packets: -1 };
    window.__e2e.audio = monitor;
    setInterval(async () => {
      let packets = 0;
      (await window.__e2e.peers[0].getStats()).forEach((stat) => {
        if (stat.type === "inbound-rtp" && stat.kind === "audio") packets += stat.packetsReceived || 0;
      });
      if (monitor.packets >= 0 && packets > monitor.packets) monitor.at.push(Date.now());
      monitor.packets = packets;
    }, 50);
  });
}

// When inbound audio resumed after cutAt (the first sample after the first
// gap of at least 300 ms that starts within a second of the cut), or null.
async function audioRecoveredAt(page, cutAt) {
  const times = await page.evaluate(() => window.__e2e.audio.at.slice());
  let previous = cutAt;
  for (const at of times) {
    if (at <= cutAt) continue;
    if (at - previous >= 300 && previous - cutAt < 1000) return at;
    previous = at;
  }
  return null;
}

function tc(args) {
  execFileSync("tc", args, { stdio: ["ignore", "pipe", "pipe"] });
}

// The browser's own address: the namespace's dummy interface (the netns
// wrapper). Its direct path to the SFU is all UDP between this address and
// the SFU's port; the TURN legs run between loopback addresses.
const browserAddress = "10.99.0.1";

// Drops all UDP between the browser's address and the SFU's port (every port
// without one), both directions (local traffic, even to the dummy address,
// goes through lo).
function cutDirectPath(sfuPort) {
  if (roundTripMs) restoreDirectPath(); // only the filters of an earlier cut
  else tc(["qdisc", "replace", "dev", "lo", "root", "handle", "1:", "prio"]);
  for (const [addressField, portField] of [["src", "dport"], ["dst", "sport"]]) {
    tc(["filter", "add", "dev", "lo", "parent", "1:", "protocol", "ip", "prio", "1", "u32",
      "match", "ip", "protocol", "17", "0xff",
      "match", "ip", addressField, `${browserAddress}/32`,
      ...(sfuPort ? ["match", "ip", portField, String(sfuPort), "0xffff"] : []),
      "action", "drop"]);
  }
}

function restoreDirectPath() {
  if (roundTripMs) tc(["filter", "del", "dev", "lo", "parent", "1:"]);
  else tc(["qdisc", "del", "dev", "lo", "root"]);
}

// Delays every packet on the loopback by half the round trip, under the same
// prio qdisc the cut hangs its filters on.
function addRoundTrip() {
  tc(["qdisc", "add", "dev", "lo", "root", "handle", "1:", "prio"]);
  for (const band of ["1", "2", "3"]) {
    tc(["qdisc", "add", "dev", "lo", "parent", `1:${band}`, "netem", "limit", "20000", "delay", `${roundTripMs / 2}ms`]);
  }
}

// Restarts ICE while the participant's direct path is down, brings the path
// back and waits for the call to move to it.
async function checkReturnToDirect({ name, page, other }, server) {
  const fmt = (ms) => `${(ms / 1000).toFixed(1)}s`;
  const hasRelay = async () =>
    (await iceState(page)).localCandidates.some((candidate) => candidate.startsWith("relay/"));
  for (const deadline = Date.now() + 15000; Date.now() < deadline && !(await hasRelay());) await delay(200);
  if (!(await hasRelay())) {
    console.log(`[skip] ${name}: the browser gathered no relay candidate`);
    return "skipped";
  }
  cutDirectPath(null);
  const cutAt = Date.now();
  await page.evaluate(() => window.__e2e.sockets.at(-1).send(JSON.stringify({ version: 1, type: "ice_restart" })));
  await waitFor(async () => (await iceState(page)).path?.startsWith("relay/"), `${name} on the relay`, server, 20000);
  const relayAt = Date.now();
  await delay(Math.max(0, cutAt + outageSeconds * 1000 - Date.now()));
  restoreDirectPath();
  const restoredAt = Date.now();
  const logAt = server.output.join("").length;
  const { role, restarts } = await iceState(page);
  let returnedAt = null;
  while (Date.now() - restoredAt < returnBudgetMs && returnedAt === null) {
    if ((await iceState(page)).path === "host/udp") returnedAt = Date.now();
    else await delay(200);
  }
  await delay(5000);
  const after = await iceState(page);
  // The longest silence, either way, around the move to the direct path.
  const gaps = [];
  for (const listener of [page, other]) {
    const times = (await listener.evaluate(() => window.__e2e.audio.at.slice())).filter((at) => at > restoredAt);
    gaps.push(times.slice(1).reduce((longest, at, i) => Math.max(longest, at - times[i]), 0));
  }
  // The outage cuts the other participant's path too, so only this one's line
  // counts.
  const log = server.output.join("");
  const id = new RegExp(`"participant_joined","participant_id":"([^"]+)","name":"${name}"`).exec(log)?.[1];
  const moved = log.slice(logAt).split("\n").some((line) => line.includes("switching back from") && line.includes(id));
  console.log(`[return] ${name}: browser ${role}; relay ${fmt(relayAt - cutAt)} after the cut, direct path back at ${
    fmt(restoredAt - cutAt)}; ${returnedAt === null ? `still on ${after.path}` : `on it ${fmt(returnedAt - restoredAt)} later`} (${
    moved ? "moved by the SFU" : "not moved by the SFU"}); path now ${after.path}; longest audio gap down ${
    gaps[0]} ms, up ${gaps[1]} ms; app restarts since ${after.restarts.length - restarts.length}`);
  return returnedAt !== null && after.path === "host/udp" ? "returned" : "stuck on the relay";
}

async function main() {
  const chromePath = findChrome();
  if (!chromePath) throw new Error("no Chromium/Chrome found; set CHROMIUM_PATH");
  const goCache = process.env.GOCACHE || path.join(os.tmpdir(), "slowmeet-media-e2e-gocache");
  const cleanup = [];
  try {
    if (roundTripMs) addRoundTrip();
    const turnPort = await reserveLocalPort();
    const turn = startProcess("go", ["run", "./scripts/e2e-turn-server", "-listen", `127.0.0.1:${turnPort}`,
      "-secret", turnSecret], { GOCACHE: goCache, GOPROXY: "off" });
    cleanup.push(turn.stop);
    if (process.env.FAILOVER_E2E_TURN_LOG) {
      cleanup.push(async () => fs.writeFileSync(process.env.FAILOVER_E2E_TURN_LOG, turn.output.join("")));
    }
    await waitFor(() => turn.output.join("").includes("turn-server listening"), "TURN test server", turn);

    const httpPort = await reserveLocalPort();
    const configFile = path.join(os.tmpdir(), `slowmeet-controlling-failover-e2e-${process.pid}.json`);
    cleanup.push(async () => fs.rmSync(configFile, { force: true }));
    const server = startProcess("go", ["run", "."], {
      GOCACHE: goCache,
      GOPROXY: "off",
      HTTP_ADDR: `127.0.0.1:${httpPort}`,
      CONFIG_FILE: configFile,
      ICE_PUBLIC_IP: "127.0.0.1",
      ICE_TRANSPORT_POLICY: "all",
      MEETING_PASSWORD: meetingPassword,
      MAX_PARTICIPANTS: "2",
      TURN_URL: "",
      TURN_URLS: `turn:127.0.0.1:${turnPort}?transport=tcp`,
      TURN_SHARED_SECRET: turnSecret,
      TURN_TCP_ROTATE_SECONDS: "0",
      OPUS_DTX_ENABLED: "false",
      // pion's info messages (the failover and nomination lines this test
      // looks for) reach the server log at debug level
      // (internal/webrtc/pion_logging.go).
      LOG_LEVEL: "debug",
      HTTP_PROXY: "", HTTPS_PROXY: "", http_proxy: "", https_proxy: ""
    });
    cleanup.push(server.stop);
    if (process.env.FAILOVER_E2E_SERVER_LOG) {
      cleanup.push(async () => fs.writeFileSync(process.env.FAILOVER_E2E_SERVER_LOG, server.output.join("")));
    }
    const baseURL = `http://127.0.0.1:${httpPort}`;
    await waitFor(async () => {
      try {
        return (await fetch(`${baseURL}/health`)).ok;
      } catch (_) {
        return false;
      }
    }, "SlowMeet", server);

    const browser = await chromium.launch({
      executablePath: chromePath,
      headless: process.env.MEDIA_E2E_HEADED !== "1",
      args: ["--no-sandbox", "--disable-dev-shm-usage", "--no-proxy-server",
        "--disable-features=WebRtcHideLocalIpsWithMdns",
        "--use-fake-device-for-media-stream", "--use-fake-ui-for-media-stream"]
    });
    cleanup.push(() => browser.close());
    const alice = await join(browser, baseURL, "Alice");
    const bob = await join(browser, baseURL, "Bob");
    for (const page of [alice, bob]) {
      await setPressed(page, "#mic");
      await setPressed(page, "#camera");
    }
    for (const page of [alice, bob]) {
      await page.waitForFunction(async () => {
        let packets = 0;
        (await window.__e2e.peers[0].getStats()).forEach((stat) => {
          if (stat.type === "inbound-rtp" && stat.kind === "audio") packets += stat.packetsReceived || 0;
        });
        return packets > 50;
      }, null, { timeout: 30000, polling: 250 });
      await startAudioMonitor(page);
    }

    // Each participant gets an ICE restart offered by the SFU. Whether the
    // SFU's agent is controlled or controlling afterwards is decided per
    // participant by the ICE tiebreakers (third_party/README.md), so a run
    // exercises the failover (change 3) in the controlled role, the
    // controlling one, or both.
    const participants = [{ name: "Alice", page: alice, other: bob }, { name: "Bob", page: bob, other: alice }];
    // FAILOVER_E2E_RESTART=0 skips it: the browser then controls, as in a call
    // that never restarted ICE, unless something else restarts it.
    for (const { name, page } of withRestart ? participants : []) {
      const before = await iceState(page);
      assert.equal(before.path, "host/udp", `${name} must start on the direct path, is on ${before.path}`);
      const logBefore = server.output.join("").length;
      await page.evaluate(() => window.__e2e.sockets.at(-1).send(JSON.stringify({ version: 1, type: "ice_restart" })));
      await waitFor(async () => {
        const current = await iceState(page);
        return current.connection === "connected" && current.path === "host/udp" &&
          /checking/i.test(server.output.join("").slice(logBefore));
      }, `${name} reconnected after the SFU-offered restart`, server, 20000);
    }

    if (returnMode) {
      const outcomes = [];
      for (const participant of participants) outcomes.push(await checkReturnToDirect(participant, server));
      assert.ok(outcomes.some((outcome) => outcome !== "skipped"), "no participant had a relay candidate");
      assert.ok(!outcomes.includes("stuck on the relay"), "a call stayed on the relay after its direct path came back");
      console.log(`return to direct e2e passed (${outcomes.join(", ")})`);
      return;
    }

    console.log(`[wait] ${waitSeconds}s before cutting the first direct path`);
    if (process.env.FAILOVER_E2E_VERBOSE === "1") {
      // The browser's view of its relay pairs while the direct path carries
      // the call: whether it keeps them and answers the SFU's checks on them.
      const relayPairStats = (page) => page.evaluate(async () => {
        const out = [];
        (await window.__e2e.peers[0].getStats()).forEach((stat, _, stats) => {
          if (stat.type !== "candidate-pair") return;
          if (stats.get(stat.localCandidateId)?.candidateType !== "relay") return;
          out.push(`${stat.state} req-in ${stat.requestsReceived} resp-out ${stat.responsesSent} req-out ${stat.requestsSent}`);
        });
        return out;
      });
      for (let elapsed = 0; elapsed < waitSeconds; elapsed += 10) {
        await delay(Math.min(10, waitSeconds - elapsed) * 1000);
        console.log(`[relay pairs +${Math.min(elapsed + 10, waitSeconds)}s] Alice ${
          JSON.stringify(await relayPairStats(alice))} Bob ${JSON.stringify(await relayPairStats(bob))}`);
      }
    } else {
      await delay(waitSeconds * 1000);
    }
    const fmt = (at, from) => (at === null ? "never" : `${((at - from) / 1000).toFixed(1)}s`);
    const results = [];
    for (const { name, page, other } of participants) {
      const beforeCut = await iceState(page);
      assert.equal(beforeCut.path, "host/udp", `${name} must still be on the direct path, is on ${beforeCut.path}`);
      assert.equal(beforeCut.localAddress, browserAddress, `${name}'s direct path must use the namespace's address`);
      if (!beforeCut.relayPairs.length) {
        // Chromium in the namespace sometimes skips its TCP and relay
        // gathering phases for a peer (no candidate, no error, same ICE
        // configuration as the other participant), and on a slow link it stops
        // gathering for a restart once the direct pair works. Without a relay
        // pair of this ICE session there is no backup path to test.
        console.log(`[skip] ${name}: the browser has no relay pair in this ICE session, so there is no backup path`);
        results.push({ name, skipped: true });
        continue;
      }
      const sfuPort = beforeCut.remotePort;
      const restartsBefore = beforeCut.restarts.length;
      const logAtCut = server.output.join("").length;
      cutDirectPath(sfuPort);
      const cutAt = Date.now();
      console.log(`[cut] ${name}: all UDP ${browserAddress} <-> SFU port ${sfuPort} dropped; browser relay pairs ${
        JSON.stringify(beforeCut.relayPairs)}, ${beforeCut.oldRelayPairs} from before a restart`);
      if (process.env.FAILOVER_E2E_VERBOSE === "1") {
        console.log(`[detail] ${name}: local candidates ${JSON.stringify(beforeCut.localCandidates)}; pairs ${
          JSON.stringify(beforeCut.allPairs)}; gathered ${JSON.stringify(await page.evaluate(() => window.__e2e.gathered))}`);
        console.log(`[sent] ${name}: ${JSON.stringify(await page.evaluate(() => window.__e2e.sentCandidates))}`);
        console.log(`[config] ${name}: policy ${beforeCut.policy}, servers ${JSON.stringify(beforeCut.iceServers)}`);
      }

      await delay(observeMs);
      const downAt = await audioRecoveredAt(page, cutAt);
      const upAt = await audioRecoveredAt(other, cutAt);
      const after = await iceState(page);
      const restarts = after.restarts.slice(restartsBefore);
      // The SFU's log line for this participant names its local candidate.
      const line = server.output.join("").slice(logAtCut).split("\n").find((entry) =>
        entry.includes(`127.0.0.1:${sfuPort}`) &&
        (entry.includes("stopped answering checks; switching") || entry.includes("Following nomination of lower-priority")));
      const mechanism = !line ? "none" : line.includes("Following nomination") ? "controlled follow"
        : line.includes("(controlled agent)") ? "controlled failover" : "controlling failover";
      console.log(`[result] ${name}: SFU ${mechanism}; downlink back ${fmt(downAt, cutAt)}, uplink back ${
        fmt(upAt, cutAt)}; app ice_restart ${
        restarts.length ? restarts.map((r) => `${r.reason}@${fmt(r.at, cutAt)}`).join(", ") : "none"}; path now ${after.path}`);
      results.push({ name, mechanism, cutAt, downAt, firstRestartAt: restarts[0]?.at ?? Infinity });
    }

    assert.ok(results.some((result) => !result.skipped), "no participant had a relay candidate to fail over to");
    for (const result of results.filter((candidate) => !candidate.skipped)) {
      assert.ok(result.downAt !== null, `${result.name}'s downlink never came back`);
      assert.ok(result.downAt - result.cutAt <= recoveryBudgetMs,
        `${result.name}'s downlink came back after ${fmt(result.downAt, result.cutAt)}, budget ${recoveryBudgetMs / 1000}s`);
      assert.notEqual(result.mechanism, "none", `the SFU did not move ${result.name}'s downlink by itself`);
      assert.ok(result.downAt <= result.firstRestartAt,
        `${result.name}'s downlink came back only after the app restarted ICE, not through the SFU`);
    }
    console.log(`controlling failover e2e passed (${
      results.map((r) => `${r.name}: ${r.skipped ? "skipped, no relay candidate" : r.mechanism}`).join(", ")})`);
  } finally {
    for (const stop of cleanup.reverse()) {
      try {
        await stop();
      } catch (_) {}
    }
  }
}

main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
