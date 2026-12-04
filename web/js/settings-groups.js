// The settings sidebar remembers which groups the user expanded. The list is
// stored in localStorage as a JSON array of group ids. Anything a user (or an
// older build) might have left behind degrades to "everything collapsed":
// garbage parses to an empty list and unknown or repeated ids are dropped.
(function exposeSettingsGroupUtilities(root) {
  function parseOpenGroups(raw, knownIds) {
    if (typeof raw !== "string" || raw.trim() === "") return [];
    let parsed;
    try {
      parsed = JSON.parse(raw);
    } catch (_) {
      return [];
    }
    if (!Array.isArray(parsed)) return [];
    const known = Array.isArray(knownIds) ? knownIds : [];
    return known.filter((id) => parsed.includes(id));
  }

  function serializeOpenGroups(ids) {
    if (!Array.isArray(ids)) return "[]";
    const unique = [];
    for (const id of ids) {
      if (typeof id === "string" && id !== "" && !unique.includes(id)) unique.push(id);
    }
    return JSON.stringify(unique);
  }

  const utilities = Object.freeze({parseOpenGroups, serializeOpenGroups});
  root.SlowMeetSettingsGroups = utilities;
  if (typeof module !== "undefined" && module.exports) module.exports = utilities;
})(globalThis);
