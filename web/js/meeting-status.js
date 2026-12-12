'use strict';

// SlowMeetMeetingStatus routes status messages to the surface the user can
// actually see: the join-form status line before the meeting starts, and a
// dedicated in-meeting banner once the join form is hidden. Mid-meeting
// errors written only to the hidden join form were previously invisible.
(function (global) {
  function createMeetingStatusRouter(options) {
    const settings = options || {};
    const joinStatus = settings.joinStatus;
    const meetingStatus = settings.meetingStatus;
    const isInMeeting = settings.isInMeeting || (() => false);
    const setTimer = settings.setTimeout || ((callback, delay) => setTimeout(callback, delay));
    const clearTimer = settings.clearTimeout || ((timer) => clearTimeout(timer));
    let current = '';
    let currentKind = '';
    let dismissTimer;

    // show replaces the current message. The in-meeting banner has no close
    // control, so a message stays until something replaces or clears it:
    // options.duration (ms) dismisses a confirmation on its own, and
    // options.kind labels a message so clear(kind) can retire it once the
    // condition it describes is over.
    function show(message, options) {
      const text = typeof message === 'string' ? message : '';
      const opts = options || {};
      const duration = Number(opts.duration) > 0 ? Number(opts.duration) : 0;
      if (dismissTimer !== undefined) {
        clearTimer(dismissTimer);
        dismissTimer = undefined;
      }
      current = text;
      currentKind = text && typeof opts.kind === 'string' ? opts.kind : '';
      if (!text) {
        if (meetingStatus) {
          meetingStatus.hidden = true;
          meetingStatus.textContent = '';
        }
        return;
      }
      if (isInMeeting()) {
        if (meetingStatus) {
          meetingStatus.textContent = text;
          meetingStatus.hidden = false;
        }
        if (duration) {
          dismissTimer = setTimer(() => {
            dismissTimer = undefined;
            show('');
          }, duration);
        }
      } else if (joinStatus) {
        joinStatus.textContent = text;
        // options.level ("error") styles a join-form failure; anything else
        // stays neutral.
        if (joinStatus.dataset) {
          if (opts.level) joinStatus.dataset.level = opts.level;
          else delete joinStatus.dataset.level;
        }
        // On phones the sticky Join button sits above the status line, which
        // is then below the fold; bring a failure into view.
        if (opts.level === 'error' && typeof joinStatus.scrollIntoView === 'function') {
          joinStatus.scrollIntoView({ block: 'nearest' });
        }
      }
    }

    return {
      show,
      // clear() hides whatever is showing; clear(kind) hides it only when the
      // current message was shown with that kind.
      clear(kind) {
        if (kind !== undefined && kind !== currentKind) return;
        show('');
      },
      get message() {
        return current;
      }
    };
  }

  // createConnectionNotice turns the measured "connection unstable" alert
  // from a standing banner into a short notice. The alert sits over the top
  // tile, and on a phone it covered that tile's name and menu for as long as
  // the link stayed fair or poor; a marginal link also raised it again every
  // few seconds. The element's hidden state is left alone (diagnostics and
  // the end-to-end checks read it as "a warning is active"): after noticeMs
  // the notice sets data-settled, which the stylesheet uses to fold the pill
  // away on small screens while the connection chip keeps showing the level.
  // The same text is not raised again within repeatMs of its last showing.
  function createConnectionNotice(options) {
    const settings = options || {};
    const element = settings.element;
    const noticeMs = Number(settings.noticeMs) > 0 ? Number(settings.noticeMs) : 6000;
    const repeatMs = Number(settings.repeatMs) >= 0 ? Number(settings.repeatMs) : 60000;
    const setTimer = settings.setTimeout || ((callback, delay) => setTimeout(callback, delay));
    const clearTimer = settings.clearTimeout || ((timer) => clearTimeout(timer));
    const now = settings.now || (() => Date.now());
    const raisedAt = new Map();
    let episodeText = '';
    let settleTimer;

    function setSettled(settled) {
      if (!element || !element.dataset) return;
      if (settled) element.dataset.settled = 'true';
      else delete element.dataset.settled;
    }

    // sync takes the notice text now showing, or '' when the alert is hidden
    // or carries a message that must stay up (reconnecting, offline). It is
    // called on every stats sample, so an unchanged text returns at once.
    function sync(text) {
      const next = typeof text === 'string' ? text : '';
      if (next === episodeText) return;
      episodeText = next;
      if (settleTimer !== undefined) {
        clearTimer(settleTimer);
        settleTimer = undefined;
      }
      if (!next) {
        setSettled(false);
        return;
      }
      const time = now();
      const last = raisedAt.get(next);
      if (last !== undefined && time - last < repeatMs) {
        setSettled(true);
        return;
      }
      raisedAt.set(next, time);
      setSettled(false);
      settleTimer = setTimer(() => {
        settleTimer = undefined;
        setSettled(true);
      }, noticeMs);
    }

    return {
      sync,
      // reset forgets what was shown, for a new meeting.
      reset() {
        sync('');
        raisedAt.clear();
      }
    };
  }

  const api = { createMeetingStatusRouter, createConnectionNotice };
  global.SlowMeetMeetingStatus = api;
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
})(typeof window !== 'undefined' ? window : globalThis);
