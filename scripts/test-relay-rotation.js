const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const {createRelayRotation, selectedRelayInfo, rotatableRelayProtocol, selectedRelayServerURL} = require("../web/js/relay-rotation.js");

// rotatableRelayProtocol: only a selected TURN relay over TCP or TLS rotates.
function report(localCandidate, pairState = "succeeded") {
  return new Map([
    ["T1", {id: "T1", type: "transport", selectedCandidatePairId: "P1"}],
    ["P1", {id: "P1", type: "candidate-pair", localCandidateId: "L1", state: pairState}],
    ["L1", {id: "L1", type: "local-candidate", ...localCandidate}]
  ]);
}
assert.equal(rotatableRelayProtocol(report({candidateType: "relay", relayProtocol: "tcp"})), "tcp");
assert.equal(rotatableRelayProtocol(report({candidateType: "relay", relayProtocol: "TLS"})), "tls");
assert.equal(rotatableRelayProtocol(report({candidateType: "relay", relayProtocol: "tls"}, "in-progress")), "tls",
  "Chrome marks the selected pair in-progress while a check is outstanding; it is still the media path");
assert.equal(rotatableRelayProtocol(report({candidateType: "relay", relayProtocol: "udp"})), null,
  "TURN/UDP is not a long-lived TCP flow and must not rotate");
assert.equal(rotatableRelayProtocol(report({candidateType: "host", protocol: "udp"})), null,
  "direct paths never rotate");
assert.equal(rotatableRelayProtocol(new Map()), null, "no selected pair means no rotation");

// selectedRelayServerURL: the TURN URL behind the selected relay candidate.
assert.equal(selectedRelayServerURL(report({candidateType: "relay", relayProtocol: "tls",
  url: "turns:turn.example.com:443?transport=tcp"})), "turns:turn.example.com:443?transport=tcp");
assert.equal(selectedRelayServerURL(report({candidateType: "relay", relayProtocol: "tcp", url: "turn:192.0.2.1:3478?transport=tcp"},
  "in-progress")), "turn:192.0.2.1:3478?transport=tcp", "the selected pair counts in any check state");
assert.equal(selectedRelayServerURL(report({candidateType: "relay", relayProtocol: "tcp"})), null,
  "a browser that does not report the URL gives nothing to narrow to");
assert.equal(selectedRelayServerURL(report({candidateType: "relay", relayProtocol: "tcp", url: ""})), null);
assert.equal(selectedRelayServerURL(report({candidateType: "srflx", url: "stun:stun.example.com:3478"})), null,
  "only a relay candidate names a TURN server");
assert.equal(selectedRelayServerURL(new Map()), null);
assert.equal(rotatableRelayProtocol(new Map([
  ["P1", {id: "P1", type: "candidate-pair", localCandidateId: "L1", state: "succeeded", nominated: true}],
  ["L1", {id: "L1", type: "local-candidate", candidateType: "relay", relayProtocol: "tcp"}]
])), "tcp", "a nominated pair stands in when no transport reports a selection");

// selectedRelayInfo: one pass must agree with the two single-field helpers on
// every fixture above, and with the expected values asserted there.
{
  const fixtures = [
    [report({candidateType: "relay", relayProtocol: "tcp", url: "turn:192.0.2.1:3478?transport=tcp"}),
      "tcp", "turn:192.0.2.1:3478?transport=tcp"],
    [report({candidateType: "relay", relayProtocol: "TLS", url: "turns:turn.example.com:443?transport=tcp"}),
      "tls", "turns:turn.example.com:443?transport=tcp"],
    [report({candidateType: "relay", relayProtocol: "udp", url: "turn:192.0.2.1:3478"}), null, "turn:192.0.2.1:3478"],
    [report({candidateType: "host", protocol: "udp"}), null, null],
    [report({candidateType: "srflx", url: "stun:stun.example.com:3478"}), null, null],
    [new Map(), null, null],
    [undefined, null, null],
    [new Map([
      ["P1", {id: "P1", type: "candidate-pair", localCandidateId: "L1", state: "succeeded", nominated: true}],
      ["L1", {id: "L1", type: "local-candidate", candidateType: "relay", relayProtocol: "tcp", url: "turn:a:1"}]
    ]), "tcp", "turn:a:1"],
  ];
  for (const [fixture, protocol, url] of fixtures) {
    const info = selectedRelayInfo(fixture);
    assert.equal(info.protocol, protocol);
    assert.equal(info.url, url);
    assert.equal(rotatableRelayProtocol(fixture), protocol, "helper agrees with selectedRelayInfo");
    assert.equal(selectedRelayServerURL(fixture), url, "helper agrees with selectedRelayInfo");
  }
  // A resolvable transport pair wins over an earlier-listed fallback pair.
  const mixed = new Map([
    ["P0", {id: "P0", type: "candidate-pair", localCandidateId: "L0", state: "succeeded", selected: true}],
    ["L0", {id: "L0", type: "local-candidate", candidateType: "relay", relayProtocol: "udp", url: "turn:udp"}],
    ["T1", {id: "T1", type: "transport", selectedCandidatePairId: "P1"}],
    ["P1", {id: "P1", type: "candidate-pair", localCandidateId: "L1", state: "succeeded"}],
    ["L1", {id: "L1", type: "local-candidate", candidateType: "relay", relayProtocol: "tcp", url: "turn:tcp"}],
  ]);
  assert.deepEqual({...selectedRelayInfo(mixed)}, {protocol: "tcp", url: "turn:tcp", candidateId: "L1"});
  assert.equal(selectedRelayInfo(report({candidateType: "host", protocol: "udp"})).candidateId, null,
    "only a relay candidate is tracked across rotations");
  // The shared object is overwritten on the next call.
  const first = selectedRelayInfo(report({candidateType: "relay", relayProtocol: "tcp", url: "turn:x"}));
  selectedRelayInfo(new Map());
  assert.deepEqual({...first}, {protocol: null, url: null, candidateId: null},
    "scratch result is overwritten by the next call");
}

// Scheduling: one rotation per interval while on a TCP/TLS relay.
const live = {rotatable: true, connected: true, busy: false};
{
  const rotation = createRelayRotation();
  rotation.setIntervalSeconds(15);
  assert.equal(rotation.observe({...live, nowMs: 0}), false, "the first sample only starts the window");
  assert.equal(rotation.observe({...live, nowMs: 14000}), false);
  assert.equal(rotation.observe({...live, nowMs: 15000}), true, "rotate once the interval elapses");
  rotation.rotationSent(15000);
  assert.equal(rotation.isPending(), true);
  assert.equal(rotation.observe({...live, nowMs: 16000}), false, "no second restart while one is pending");
  assert.equal(rotation.rotationSettled(16500), true);
  assert.equal(rotation.observe({...live, nowMs: 31000}), false, "the new window starts when the restart settles");
  assert.equal(rotation.observe({...live, nowMs: 31500}), true);
}

{
  const rotation = createRelayRotation();
  rotation.setIntervalSeconds(0);
  assert.equal(rotation.observe({...live, nowMs: 0}), false);
  assert.equal(rotation.observe({...live, nowMs: 600000}), false, "interval 0 disables rotation");
  rotation.setIntervalSeconds(Number(undefined));
  assert.equal(rotation.observe({...live, nowMs: 900000}), false, "a server without the field disables rotation");
}

{
  const rotation = createRelayRotation();
  rotation.setIntervalSeconds(15);
  rotation.observe({...live, nowMs: 0});
  for (const nowMs of [10000, 11000, 12000, 13000]) {
    assert.equal(rotation.observe({...live, rotatable: false, nowMs}), false);
  }
  assert.equal(rotation.observe({...live, nowMs: 14000}), false,
    "after leaving the relay for longer than the grace, returning starts a fresh window");
  assert.equal(rotation.observe({...live, nowMs: 28000}), false);
  assert.equal(rotation.observe({...live, nowMs: 29000}), true);
}

{
  // One-tick gaps (a pair momentarily without a selection) must not keep
  // restarting the clock, or rotation would never fire on a live call.
  const rotation = createRelayRotation();
  rotation.setIntervalSeconds(12);
  rotation.observe({...live, nowMs: 0});
  for (let nowMs = 1000; nowMs < 12000; nowMs += 1000) {
    assert.equal(rotation.observe({...live, rotatable: nowMs % 4000 !== 0, nowMs}), false);
  }
  assert.equal(rotation.observe({...live, nowMs: 12000}), true, "brief gaps keep the rotation on schedule");
}

{
  // While the browser moves media to the fresh pair, stats can briefly show
  // no selected TCP/TLS relay; the rotation clock must keep running.
  const rotation = createRelayRotation();
  rotation.setIntervalSeconds(15);
  rotation.observe({...live, nowMs: 0});
  assert.equal(rotation.observe({...live, nowMs: 15000}), true);
  rotation.rotationSent(15000);
  assert.equal(rotation.observe({...live, rotatable: false, nowMs: 15500}), false);
  rotation.rotationSettled(15600);
  assert.equal(rotation.observe({...live, rotatable: false, nowMs: 16600}), false);
  assert.equal(rotation.observe({...live, rotatable: false, nowMs: 17600}), false);
  assert.equal(rotation.observe({...live, nowMs: 18600}), false);
  assert.equal(rotation.observe({...live, nowMs: 30600}), true,
    "a transient gap during the switch must not push the next rotation back");
}

{
  const rotation = createRelayRotation();
  rotation.setIntervalSeconds(15);
  rotation.observe({...live, nowMs: 0});
  rotation.observe({...live, nowMs: 15000});
  rotation.rotationSent(15000);
  rotation.rotationSettled(15500);
  for (const nowMs of [31000, 32000, 33000, 34000]) {
    assert.equal(rotation.observe({...live, rotatable: false, nowMs}), false,
      "a path that stays off the relay past the interval and the grace");
  }
  assert.equal(rotation.observe({...live, nowMs: 35000}), false, "starts a fresh window when it returns");
  assert.equal(rotation.observe({...live, nowMs: 50000}), true);
}

{
  const rotation = createRelayRotation();
  rotation.setIntervalSeconds(15);
  rotation.observe({...live, nowMs: 0});
  assert.equal(rotation.observe({...live, connected: false, nowMs: 5000}), false);
  assert.equal(rotation.observe({...live, nowMs: 6000}), false, "a disconnect restarts the window");
  assert.equal(rotation.observe({...live, nowMs: 21000}), true);
}

{
  const rotation = createRelayRotation();
  rotation.setIntervalSeconds(15);
  rotation.observe({...live, nowMs: 0});
  assert.equal(rotation.observe({...live, busy: true, nowMs: 20000}), false, "recovery restarts take precedence");
  assert.equal(rotation.observe({...live, nowMs: 21000}), true, "rotation resumes once recovery finishes");
}

{
  const rotation = createRelayRotation();
  rotation.setIntervalSeconds(15);
  rotation.observe({...live, nowMs: 0});
  rotation.rotationSent(15000);
  assert.equal(rotation.rotationFailed(15200), true);
  assert.equal(rotation.observe({...live, nowMs: 19000}), false);
  assert.equal(rotation.observe({...live, nowMs: 20200}), true, "a refused rotation retries after a short delay");
}

{
  const rotation = createRelayRotation();
  rotation.setIntervalSeconds(15);
  rotation.observe({...live, nowMs: 0});
  rotation.rotationSent(15000);
  assert.equal(rotation.observe({...live, nowMs: 24000}), false);
  assert.equal(rotation.observe({...live, nowMs: 25000}), true, "an unanswered rotation times out instead of blocking forever");
  rotation.rotationSent(25000);
  rotation.reset();
  assert.equal(rotation.isPending(), false);
  assert.equal(rotation.rotationSettled(2), false, "an unrelated restart offer settles nothing");
}

{
  // expedite(): a suspended rotation that must resume rotates on the next tick.
  const rotation = createRelayRotation();
  rotation.setIntervalSeconds(12);
  rotation.observe({...live, nowMs: 0});
  assert.equal(rotation.observe({...live, nowMs: 3000}), false);
  rotation.expedite(3000);
  assert.equal(rotation.observe({...live, nowMs: 4000}), true);
  const disabled = createRelayRotation();
  disabled.expedite(1000);
  assert.equal(disabled.observe({...live, nowMs: 2000}), false, "expedite cannot enable a disabled rotation");
}

// Landing: a settled rotation must move the call onto a fresh relay
// candidate. One that leaves it where it was is retried sooner and wide.
{
  const onA = {...live, relayCandidateId: "A"};
  const onB = {...live, relayCandidateId: "B"};
  const rotated = () => {
    const rotation = createRelayRotation();
    rotation.setIntervalSeconds(15);
    rotation.observe({...onA, nowMs: 0});
    assert.equal(rotation.observe({...onA, nowMs: 15000}), true);
    rotation.rotationSent(15000);
    rotation.rotationSettled(15500);
    return rotation;
  };

  // The usual case: on the fresh candidate a second later.
  let rotation = rotated();
  assert.equal(rotation.observe({...onA, nowMs: 16000}), false);
  assert.equal(rotation.observe({...onB, nowMs: 17000}), false);
  assert.equal(rotation.gatherWide(), false, "a rotation that landed keeps the next one narrow");
  assert.equal(rotation.observe({...onB, nowMs: 30000}), false);
  assert.equal(rotation.observe({...onB, nowMs: 30500}), true, "and leaves the schedule alone");

  // Still on the old candidate 6 s after settling: retry 5 s later, wide.
  rotation = rotated();
  assert.equal(rotation.observe({...onA, nowMs: 21000}), false);
  assert.equal(rotation.gatherWide(), false, "not judged before the landing wait is over");
  assert.equal(rotation.observe({...onA, nowMs: 21500}), false);
  assert.equal(rotation.gatherWide(), true, "a rotation that did not land makes the next one gather wide");
  assert.equal(rotation.observe({...onA, nowMs: 26000}), false);
  assert.equal(rotation.observe({...onA, nowMs: 26500}), true, "and is retried after the short delay, not a whole interval");
  rotation.rotationSent(26500);
  rotation.rotationSettled(27000);
  assert.equal(rotation.gatherWide(), true, "still wide until a rotation lands");

  // Misses in a row: the wait after each doubles (5, 10, 20 s after the 6 s
  // landing wait) until the rotation is simply due again.
  {
    const slow = createRelayRotation();
    slow.setIntervalSeconds(30);
    slow.observe({...onA, nowMs: 0});
    let settledAt = 0;
    const rotateAt = (nowMs, message) => {
      assert.equal(slow.observe({...onA, nowMs: nowMs - 500}), false, message);
      assert.equal(slow.observe({...onA, nowMs}), true, message);
      slow.rotationSent(nowMs);
      slow.rotationSettled(nowMs);
      settledAt = nowMs;
      // Sampled every second, like the page does.
      for (let at = nowMs + 1000; at <= nowMs + 6000; at += 1000) {
        assert.equal(slow.observe({...onA, nowMs: at}), false);
      }
    };
    rotateAt(30000, "the first rotation is on schedule");
    rotateAt(settledAt + 11000, "after one miss: 6 s landing wait + 5 s");
    rotateAt(settledAt + 16000, "after two misses: 6 s + 10 s");
    rotateAt(settledAt + 26000, "after three misses: 6 s + 20 s");
    rotateAt(settledAt + 30000, "after four misses the rotation is due anyway, and is never later than that");
    rotateAt(settledAt + 30000, "and stays on the rotation interval");
    assert.equal(slow.gatherWide(), true);
    // This one lands: back to narrow rotations, and a later miss starts
    // again from the short delay.
    assert.equal(slow.observe({...onB, nowMs: settledAt + 7000}), false);
    assert.equal(slow.gatherWide(), false, "a landed rotation ends the wide retries");
    assert.equal(slow.observe({...onB, nowMs: settledAt + 29500}), false);
    assert.equal(slow.observe({...onB, nowMs: settledAt + 30000}), true, "and the schedule is the interval again");
    slow.rotationSent(settledAt + 30000);
    slow.rotationSettled(settledAt + 30000);
    settledAt += 30000;
    assert.equal(slow.observe({...onB, nowMs: settledAt + 6000}), false);
    assert.equal(slow.observe({...onB, nowMs: settledAt + 10500}), false);
    assert.equal(slow.observe({...onB, nowMs: settledAt + 11000}), true, "a later miss starts again from the short delay");
  }

  // At the smallest interval a miss cannot make the next rotation later.
  {
    const fast = createRelayRotation();
    fast.setIntervalSeconds(10);
    fast.observe({...onA, nowMs: 0});
    fast.observe({...onA, nowMs: 10000});
    fast.rotationSent(10000);
    fast.rotationSettled(10000);
    assert.equal(fast.observe({...onA, nowMs: 16000}), false);
    assert.equal(fast.gatherWide(), true);
    assert.equal(fast.observe({...onA, nowMs: 19500}), false);
    assert.equal(fast.observe({...onA, nowMs: 20000}), true, "the retry is due with the interval, not 6 s + 5 s after it");
  }

  // A slow link lands after the wait ran out: that is still a landing.
  rotation = rotated();
  assert.equal(rotation.observe({...onA, nowMs: 21500}), false);
  assert.equal(rotation.gatherWide(), true);
  assert.equal(rotation.observe({...onB, nowMs: 23000}), false);
  assert.equal(rotation.gatherWide(), false, "a late landing is a landing");
  assert.equal(rotation.observe({...onB, nowMs: 27000}), false, "and cancels the early retry");
  assert.equal(rotation.observe({...onB, nowMs: 30000}), false);
  assert.equal(rotation.observe({...onB, nowMs: 30500}), true, "its window counts from when the rotation settled");

  // A disconnect, or a path that left the relay, forgets a missed landing.
  rotation = rotated();
  rotation.observe({...onA, nowMs: 21500});
  assert.equal(rotation.gatherWide(), true);
  rotation.observe({...onA, connected: false, nowMs: 22000});
  assert.equal(rotation.gatherWide(), false, "recovery puts the full server list back by itself");
  rotation = rotated();
  rotation.observe({...onA, nowMs: 21500});
  for (let nowMs = 31000; nowMs <= 36000; nowMs += 1000) rotation.observe({...live, rotatable: false, nowMs});
  assert.equal(rotation.gatherWide(), false);

  // A refused rotation restarted nothing, so there is no landing to wait for.
  rotation = createRelayRotation();
  rotation.setIntervalSeconds(15);
  rotation.observe({...onA, nowMs: 0});
  rotation.observe({...onA, nowMs: 15000});
  rotation.rotationSent(15000);
  rotation.rotationFailed(15200);
  assert.equal(rotation.observe({...onA, nowMs: 22000}), true, "the refusal's own retry still applies");
  assert.equal(rotation.gatherWide(), false);

  // A browser whose stats name no candidate is never judged.
  rotation = createRelayRotation();
  rotation.setIntervalSeconds(15);
  rotation.observe({...live, nowMs: 0});
  rotation.observe({...live, nowMs: 15000});
  rotation.rotationSent(15000);
  rotation.rotationSettled(15500);
  assert.equal(rotation.observe({...live, nowMs: 29000}), false);
  assert.equal(rotation.gatherWide(), false, "without a candidate id nothing counts as a miss");
  assert.equal(rotation.observe({...live, nowMs: 30500}), true);
}

// Wiring: the browser loads the module before app.js, and app.js keeps the
// rotation separate from bounded recovery restarts.
const index = fs.readFileSync(path.join(__dirname, "..", "web/index.html"), "utf8");
const moduleAt = index.indexOf('src="/js/relay-rotation.js"');
const policyAt = index.indexOf('src="/js/adaptation-policy.js"');
const appAt = index.indexOf('src="/js/app.js"');
assert.ok(moduleAt > 0 && policyAt > 0 && moduleAt < appAt, "relay-rotation.js must load before app.js");

const app = fs.readFileSync(path.join(__dirname, "..", "web/js/app.js"), "utf8");
const check = app.slice(app.indexOf("async function checkRelayRotation()"), app.indexOf("function requestIceRestart("));
assert.ok(check.includes('type: "ice_restart", reason: "rotate"'),
  "rotation asks the server for an ICE restart and labels it as planned");
assert.match(check, /shared && shared\.peer === targetPeer && Date\.now\(\) - shared\.atMs < sharedMaxAgeMs\s*\? shared\.report\s*: await targetPeer\.getStats\(\)/,
  "the rotation check reuses a fresh diagnostics report for the same peer and reads its own otherwise");
assert.match(check, /const sharedMaxAgeMs = document\.hidden \? hiddenSharedStatsMaxAgeMs : sharedStatsMaxAgeMs;/,
  "a hidden tab's slower diagnostics report is still reused instead of a getStats call every second");
assert.match(app, /const sharedStatsMaxAgeMs = 1500;[\s\S]{0,300}const hiddenSharedStatsMaxAgeMs = 3500;/,
  "the reuse windows must cover one visible tick and one hidden sampling interval");
assert.match(app, /lastDiagnosticsStats = \{ report, peer: currentPeer, atMs: Date\.now\(\) \};/,
  "the diagnostics loop publishes its stats report for reuse");
assert.match(check, /const wanted = relayProtocol !== null && relayRotationWanted\(relayProtocol\);/,
  "rotation is gated on the connection method, not only on the relay protocol");
assert.match(check, /relayRotation\.observe\(\{ rotatable, connected, busy, nowMs, relayCandidateId \}\)/,
  "the rotation check reports the selected relay candidate so a landing can be told from a miss");
assert.match(check, /if \(relayRotation\.gatherWide\(\)\) \{[\s\S]{0,250}restoreRotationServers\(targetPeer\);\s+\} else \{\s+narrowRotationServers\(targetPeer, relayServerURL\);/,
  "the rotation after one that did not land gathers on every TURN URL of the method");
assert.ok(!check.includes("iceRestartAttempts"), "rotation must not consume recovery restart attempts");
assert.ok(!check.includes("restartRequested ="), "rotation must not latch the recovery restart flag");
assert.ok(!/status\.textContent|setConnection\(/.test(check), "rotation must not change the visible connection status");
assert.match(app, /relayRotation\?\.setIntervalSeconds\(Number\(config\.turn_tcp_rotate_seconds\)\)/,
  "the interval comes from /ice-config");
assert.match(app, /if \(iceRestartOffer\) \{\n\s+methodSwitchSettled = true;\n\s+relayRotation\?\.rotationSettled\(Date\.now\(\)\);/,
  "an answered restart offer settles the pending rotation");
assert.match(app, /startRelayRotation\(\);\n\s+clearInterval\(statsTimer\);\n\s+previousStats = undefined;\n\s+statsTimer = setInterval\(updateDiagnostics, 1000\);/,
  "rotation starts with the media session");

console.log("relay rotation tests passed");
