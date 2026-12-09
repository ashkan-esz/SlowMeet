// Per-participant Music mode: stereo Opus for this participant's outgoing
// audio, captured without echo cancellation, noise suppression or automatic
// gain control (app.js audioCaptureConstraints), and with Opus DTX forced off
// so quiet passages are not cut.
//
// Stereo is negotiated through the Opus `stereo` format parameter, which
// libwebrtc reads in two places:
// - the *remote* description's `stereo` decides how many channels this
//   browser's encoder sends, so applyStereoSend rewrites the server's SDP just
//   before it is applied, explicitly in both directions: the server copies a
//   participant's own first offer into its answers, so a `stereo=1` this
//   browser declared for receiving would otherwise come back and switch its
//   encoder to stereo whatever the participant chose;
// - the *local* description's `stereo` decides how many channels this
//   browser's decoder outputs (mono when absent), so addStereoReceive marks
//   every local description: any participant hears a Music mode sender in
//   stereo, and a mono sender still decodes to the same sound on both sides.
(function exposeMusicMode(root) {
  // One Opus fmtp line, without its line terminator. Only Opus carries
  // useinbandfec, which is how the line is recognised without tracking
  // payload types (the same rule as opus-dtx.js and the server's
  // enableOpusDTX in internal/signaling/sdp.go).
  const opusFmtpLine = /^(a=fmtp:\d+ )(.*useinbandfec=1.*)$/gm;

  function rewriteOpusParameters(sdp, rewrite) {
    return sdp.replace(opusFmtpLine, (_line, prefix, parameters) => {
      const kept = parameters.split(";").map((part) => part.trim()).filter((part) => part !== "");
      return prefix + rewrite(kept).join(";");
    });
  }

  // enabled === true: every Opus fmtp line asks for stereo=1;sprop-stereo=1.
  // enabled === false: no Opus fmtp line carries stereo or sprop-stereo.
  // anything else: the SDP is returned as it is.
  function applyStereoSend(sdp, enabled) {
    if (typeof sdp !== "string" || (enabled !== true && enabled !== false)) return sdp;
    return rewriteOpusParameters(sdp, (parameters) => {
      const kept = parameters.filter((part) => !part.startsWith("stereo=") && !part.startsWith("sprop-stereo="));
      if (enabled) kept.push("stereo=1", "sprop-stereo=1");
      return kept;
    });
  }

  // Every Opus fmtp line of a local description declares that this browser
  // decodes stereo. Any other stereo value is replaced. A line that already
  // has stereo=1 (Firefox offers it by default) is left exactly as it is, so
  // a browser whose description needs no change gets its own SDP back.
  function addStereoReceive(sdp) {
    if (typeof sdp !== "string") return sdp;
    return sdp.replace(opusFmtpLine, (line, prefix, parameters) => {
      const parts = parameters.split(";").map((part) => part.trim()).filter((part) => part !== "");
      if (parts.includes("stereo=1")) return line;
      return prefix + [...parts.filter((part) => !part.startsWith("stereo=")), "stereo=1"].join(";");
    });
  }

  // Only a stored "true" turns Music mode on: it changes how the microphone
  // is captured, so it is never a server default.
  function isOn(stored) {
    return stored === "true";
  }

  // Microphone constraints for Music mode: processing off and two channels
  // when the device has them. `ideal` rather than `exact`, so a mono
  // microphone still opens instead of failing with OverconstrainedError.
  function captureConstraints() {
    return {
      echoCancellation: false,
      noiseSuppression: false,
      autoGainControl: false,
      channelCount: { ideal: 2 }
    };
  }

  const utilities = Object.freeze({applyStereoSend, addStereoReceive, isOn, captureConstraints});
  root.SlowMeetMusicMode = utilities;
  if (typeof module !== "undefined" && module.exports) module.exports = utilities;
})(globalThis);
