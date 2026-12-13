(function exposeLoginURL(root) {
  function read(search, connectionTypes) {
    const params = new URLSearchParams(search || "");
    const requestedConnectionType = params.get("connectionType");
    const knownConnectionTypes = new Set(connectionTypes || []);
    return Object.freeze({
      hasUser: params.has("user"),
      user: params.get("user") || "",
      connectionType: knownConnectionTypes.has(requestedConnectionType) ? requestedConnectionType : null,
      autoLogin: params.get("autologin") === "true"
    });
  }

  function update(currentURL, user, connectionType) {
    const url = new URL(currentURL);
    // The address bar is what people copy to share the room: a blank name
    // must not clear the recipient's saved one, and autologin (read once at
    // load) must not join the recipient under the sender's name.
    if (String(user ?? "").trim()) url.searchParams.set("user", String(user));
    else url.searchParams.delete("user");
    url.searchParams.delete("autologin");
    if (connectionType) url.searchParams.set("connectionType", connectionType);
    else url.searchParams.delete("connectionType");
    return `${url.pathname}${url.search}${url.hash}`;
  }

  // The name the join form starts with when the visitor has none saved and
  // the link carries none. Two guests can draw the same number; the server
  // then numbers the second one.
  function guestName(random) {
    return `Guest-${1 + Math.floor((random || Math.random)() * 999)}`;
  }

  const utilities = Object.freeze({read, update, guestName});
  root.SlowMeetLoginURL = utilities;
  if (typeof module !== "undefined" && module.exports) module.exports = utilities;
})(globalThis);
