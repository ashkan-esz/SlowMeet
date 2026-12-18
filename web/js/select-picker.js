// The settings sidebar shows each <select> as a row: its name, its current
// value, and a list of choices that opens under the row. The <select> stays
// in the page as the source of truth: the app keeps reading and writing it,
// and the row built here mirrors it both ways. Without this script the
// selects simply show. The join page's connection type uses the same control
// as a form field.
(function exposeSelectPicker(root) {
  // A disabled option carries its reason at the end of its text, as in
  // "TURN over UDP (Not configured on this server)" or "375 kB/s (server
  // limit)". An enabled option's brackets are part of its name ("Custom (my
  // limits)"), so only a known reason or a disabled option is split.
  function optionParts(text, title, disabled) {
    const raw = typeof text === "string" ? text.trim() : "";
    const reason = typeof title === "string" ? title.trim() : "";
    if (reason) {
      const suffix = ` (${reason})`;
      return {label: raw.endsWith(suffix) ? raw.slice(0, -suffix.length).trim() : raw, detail: reason};
    }
    if (disabled) {
      const match = /^(.*\S) \(([^()]+)\)$/.exec(raw);
      if (match) return {label: match[1], detail: match[2]};
    }
    return {label: raw, detail: ""};
  }

  // Arrow keys move to the next option that can be chosen, wrapping at the
  // ends. With nothing to move to, the position stays where it was.
  function nextEnabledIndex(options, from, step) {
    const count = Array.isArray(options) ? options.length : 0;
    const direction = step < 0 ? -1 : 1;
    for (let moved = 1; moved <= count; moved += 1) {
      const index = (((from + direction * moved) % count) + count) % count;
      if (!options[index]?.disabled) return index;
    }
    return from;
  }

  // Typing letters jumps to the next enabled option whose label starts with
  // them. One letter looks past the current option so repeating it cycles;
  // several letters may keep the current option if it still matches.
  function typeaheadIndex(options, from, query) {
    const needle = typeof query === "string" ? query.trim().toLowerCase() : "";
    const count = Array.isArray(options) ? options.length : 0;
    if (!needle || !count) return -1;
    const start = needle.length === 1 ? from + 1 : from;
    for (let moved = 0; moved < count; moved += 1) {
      const index = (((start + moved) % count) + count) % count;
      const option = options[index];
      if (!option?.disabled && String(option?.label || "").toLowerCase().startsWith(needle)) return index;
    }
    return -1;
  }

  const utilities = {optionParts, nextEnabledIndex, typeaheadIndex};

  let pickerCount = 0;

  // A press outside an open row closes it. Closing the list as the press
  // begins would move everything under it before the button is released, so
  // the click would land on whatever slid under the pointer, or on nothing: a
  // row under an open one needed two clicks. While the primary button is
  // held, a row that is to close does so after the release instead. The click
  // follows mouseup in the same task, so a timer runs after it.
  let pressing = false;
  let pressTarget = null;
  let pressSerial = 0;
  let pressesWatched = false;
  const afterPress = new Set();

  function startPress(event) {
    if (event.button !== 0) return;
    pressing = true;
    pressTarget = event.target;
    pressSerial += 1;
  }

  function endPress() {
    if (!pressing) return;
    pressing = false;
    const pressed = pressTarget;
    pressTarget = null;
    const waiting = [...afterPress];
    afterPress.clear();
    if (waiting.length) root.setTimeout(() => waiting.forEach((run) => run(pressed)), 0);
  }

  // These listeners are added before any row opens, so a row's own
  // pointerdown listener always finds the press already under way.
  function watchPresses() {
    if (pressesWatched) return;
    pressesWatched = true;
    root.document.addEventListener("pointerdown", startPress, true);
    root.document.addEventListener("mousedown", startPress, true);
    // A mouse's pointerup comes before its click in the same task, like
    // mouseup, and is sent even over a disabled control, where mouseup is
    // not. A tap's mousedown, mouseup and click come after its pointerup, so
    // a touch press ends with those; one that sends none ends a moment later.
    root.document.addEventListener("pointerup", (event) => {
      if (event.pointerType === "mouse") {
        endPress();
        return;
      }
      const serial = pressSerial;
      root.setTimeout(() => {
        if (serial === pressSerial) endPress();
      }, 400);
    }, true);
    // A press can also end with none of those: a drag, a context menu, a
    // cancelled touch, or a release outside the window.
    for (const name of ["mouseup", "dragend", "pointercancel", "contextmenu"]) {
      root.document.addEventListener(name, endPress, true);
    }
    root.addEventListener("blur", endPress);
  }

  function scrollerOf(node) {
    for (let parent = node.parentElement; parent; parent = parent.parentElement) {
      if (parent.scrollHeight > parent.clientHeight && /auto|scroll/.test(root.getComputedStyle(parent).overflowY)) return parent;
    }
    return null;
  }

  // A list that closes above what was just pressed pulls it up by the list's
  // height, possibly out of the panel. The panel is scrolled back by as much
  // as the pressed element moved, so it stays under the pointer. Where the
  // browser has already kept it in place (scroll anchoring), nothing moved
  // and nothing is done.
  function closeHolding(pressed, wrapper, close) {
    const scroller = pressed?.isConnected && !wrapper.contains(pressed) ? scrollerOf(wrapper) : null;
    if (!scroller || !scroller.contains(pressed) || !pressed.getClientRects().length) {
      close();
      return;
    }
    const before = pressed.getBoundingClientRect().top;
    close();
    if (!pressed.getClientRects().length) return;
    const moved = pressed.getBoundingClientRect().top - before;
    if (moved) scroller.scrollTop += moved;
  }

  function readOptions(select) {
    return [...select.options].map((option, index) => {
      const parts = optionParts(option.textContent, option.title, option.disabled);
      return {index, label: parts.label, detail: parts.detail, hint: optionHint(option), disabled: option.disabled};
    });
  }

  // An option may explain itself in a sentence (data-picker-hint), shown
  // under its name in the list. That keeps what "Custom fixed" means on
  // Custom fixed, instead of in a paragraph about several options elsewhere.
  function optionHint(option) {
    const hint = option?.getAttribute?.("data-picker-hint");
    return typeof hint === "string" ? hint.trim() : "";
  }

  // The list as the row shows it. Normally that is the select's options with
  // the chosen one checked. The app may say another entry is in force just
  // now (data-picker-checked names its value; "auto" while upload quality is
  // Automatic): that entry is checked instead and choosing it changes
  // nothing. A select with no such option gets a stand-in entry on top. The
  // option really chosen can carry a note saying what it still does.
  function shownOptions(select) {
    const chosen = select.selectedIndex;
    const options = readOptions(select).map((option) => ({...option, checked: option.index === chosen, inert: false}));
    const standValue = select.dataset.pickerChecked;
    if (!select.dataset.pickerDisplay || standValue === undefined) return options;
    const note = select.dataset.pickerChosenNote || "";
    let found = false;
    for (const option of options) {
      const stands = select.options[option.index].value === standValue;
      if (option.checked && !stands && note && !option.detail) option.detail = note;
      option.inert = stands && !option.checked;
      option.checked = stands;
      found = found || stands;
    }
    if (!found) {
      options.unshift({
        index: -1,
        label: select.dataset.pickerCheckedLabel || "Automatic",
        detail: "",
        hint: "",
        disabled: false,
        checked: true,
        inert: true
      });
    }
    return options;
  }

  // Choosing in the new control does what choosing in the select did: the
  // value changes and input and change events bubble from the select.
  // With again, the option already chosen reports the events once more.
  function choose(select, index, again) {
    const option = select.options[index];
    if (!option || option.disabled || select.disabled || (!again && select.selectedIndex === index)) return;
    select.selectedIndex = index;
    select.dispatchEvent(new Event("input", {bubbles: true}));
    select.dispatchEvent(new Event("change", {bubbles: true}));
  }

  // Setting select.value or select.selectedIndex from code fires no event,
  // so the instance gets setters that run the native one and then report.
  function watchProperty(select, name, onSet) {
    const native = Object.getOwnPropertyDescriptor(root.HTMLSelectElement.prototype, name);
    if (!native?.set) return;
    Object.defineProperty(select, name, {
      configurable: true,
      enumerable: native.enumerable,
      get() { return native.get.call(this); },
      set(next) {
        native.set.call(this, next);
        onSet();
      }
    });
  }

  function element(tag, className, attributes) {
    const node = root.document.createElement(tag);
    if (className) node.className = className;
    for (const [name, value] of Object.entries(attributes || {})) node.setAttribute(name, value);
    return node;
  }

  // The wrapper is laid out with display: contents, so the button and the
  // option list are placed by the row itself: the button beside the label,
  // the list across the row's full width underneath.
  function buildRow(select, id, labelId, line, label) {
    const wrapper = element("div", `picker picker--${select.dataset.picker === "field" ? "field" : "row"}`);
    const valueId = `${id}-value`;
    const listId = `${id}-list`;
    const button = element("button", "picker__button", {
      type: "button",
      role: "combobox",
      "aria-haspopup": "listbox",
      "aria-expanded": "false",
      "aria-controls": listId,
      "aria-labelledby": labelId ? `${labelId} ${valueId}` : valueId
    });
    const value = element("span", "picker__value", {id: valueId});
    button.append(value);
    const list = element("ul", "picker__list", {role: "listbox", id: listId});
    if (labelId) list.setAttribute("aria-labelledby", labelId);
    // A select whose option details are short figures asks for them beside
    // the option's name (data-picker-detail="inline") instead of under it.
    if (select.dataset.pickerDetail === "inline") list.classList.add("picker__list--inline-detail");
    list.hidden = true;
    wrapper.append(button, list);
    // A row with only a few short choices (data-picker-chips) can show them
    // all as a line of chips under its name instead of a list to open. The
    // button and list are still built (keyboard paths and tests reach them)
    // but the stylesheet hides them. The chips are the list's entries, so the Automatic
    // entry, server limits and "your limit in Custom" behave the same: the
    // checked chip is the one in force, and a kept choice that is not in
    // force just now has a dashed edge (is-kept).
    const chips = select.dataset.pickerChips === "true"
      ? element("div", "picker__chips", labelId ? {role: "radiogroup", "aria-labelledby": labelId} : {role: "radiogroup"})
      : null;
    const chipValue = chips ? element("span", "picker__chip-value", {"aria-hidden": "true"}) : null;
    if (chips) {
      wrapper.append(chipValue, chips);
      chips.addEventListener("click", (event) => {
        const chip = event.target.closest(".picker__chip");
        if (chip && !chip.disabled) pick(Number(chip.dataset.position));
      });
      // One chip is in the tab order (the checked one); arrow keys move
      // focus along the line and Space or Enter chooses, so stepping over
      // the chips does not change the setting at each step.
      chips.addEventListener("keydown", (event) => {
        const step = {ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1}[event.key];
        if (!step) return;
        const all = [...chips.children].filter((chip) => !chip.disabled && !chip.hidden);
        const current = all.indexOf(root.document.activeElement);
        if (current < 0) return;
        event.preventDefault();
        const rtl = /Left|Right/.test(event.key) && root.getComputedStyle?.(chips).direction === "rtl";
        const next = all[(current + (rtl ? -step : step) + all.length) % all.length];
        all.forEach((chip) => { chip.tabIndex = chip === next ? 0 : -1; });
        next.focus();
      });
    }

    let options = [];
    let signature = null;
    let open = false;
    let active = -1;
    let typed = "";
    let typedAt = 0;

    function rebuild() {
      list.replaceChildren(...options.map((option, position) => {
        const item = element("li", "picker__option", {role: "option", id: `${id}-option-${position}`, "data-index": String(position)});
        const label = element("span", "picker__option-label");
        label.textContent = option.label;
        item.append(label);
        if (option.detail) {
          const detail = element("span", "picker__option-detail");
          detail.textContent = option.detail;
          item.append(detail);
        }
        if (option.hint) {
          const hint = element("span", "picker__option-hint");
          hint.textContent = option.hint;
          item.append(hint);
        }
        return item;
      }));
    }

    function showActive() {
      [...list.children].forEach((item, index) => item.classList.toggle("is-active", open && index === active));
      if (open && list.children[active]) {
        button.setAttribute("aria-activedescendant", list.children[active].id);
        list.children[active].scrollIntoView({block: "nearest"});
      } else {
        button.removeAttribute("aria-activedescendant");
      }
    }

    function render() {
      options = shownOptions(select);
      const nextSignature = JSON.stringify(options);
      if (nextSignature !== signature) {
        signature = nextSignature;
        rebuild();
        if (active >= options.length) active = options.findIndex((option) => option.checked);
      }
      // The app may say what the closed row shows in place of the chosen
      // option (data-picker-display), for a row whose choice is not what is
      // in force just now.
      const chosen = options.find((option) => option.index === select.selectedIndex);
      value.textContent = select.dataset.pickerDisplay || chosen?.label || "";
      button.disabled = select.disabled;
      [...list.children].forEach((item, index) => {
        item.setAttribute("aria-selected", String(options[index].checked));
        if (options[index].disabled) item.setAttribute("aria-disabled", "true");
        else item.removeAttribute("aria-disabled");
      });
      showActive();
      if (chips) renderChips();
    }

    // A chip names its option briefly where the option says how
    // (data-picker-chip, e.g. "60" for "60 FPS"); otherwise by its name.
    function renderChips() {
      if (chips.childElementCount !== options.length || chips.dataset.signature !== signature) {
        chips.dataset.signature = signature;
        chips.replaceChildren(...options.map((option, position) => {
          const chip = element("button", "picker__chip", {type: "button", role: "radio", "data-position": String(position)});
          const source = option.index >= 0 ? select.options[option.index] : null;
          // The stand-in Automatic entry of a select with no such option
          // takes its short name from the select (data-picker-chip-auto).
          chip.textContent = (source ? source.getAttribute("data-picker-chip") : select.dataset.pickerChipAuto) || option.label;
          if (chip.textContent !== option.label) chip.setAttribute("aria-label", option.label);
          // An option kept for stored values and links but not offered as a
          // choice (data-picker-chip-hidden) gets no chip on screen.
          if (source?.hasAttribute("data-picker-chip-hidden")) chip.hidden = true;
          return chip;
        }));
      }
      chipValue.textContent = value.textContent;
      const focusable = Math.max(0, options.findIndex((option) => option.checked));
      [...chips.children].forEach((chip, position) => {
        const option = options[position];
        chip.setAttribute("aria-checked", String(option.checked));
        chip.classList.toggle("is-kept", !option.checked && option.index === select.selectedIndex && Boolean(select.dataset.pickerDisplay));
        chip.disabled = option.disabled || select.disabled;
        // What the list showed beside or under the option ("your limit in Custom",
        // a server limit, a hint) is the chip's tooltip.
        const tip = [option.detail, option.hint].filter(Boolean).join(" — ");
        if (tip) chip.title = tip;
        else chip.removeAttribute("title");
        if (root.document.activeElement?.parentElement !== chips) chip.tabIndex = position === focusable ? 0 : -1;
      });
    }

    function setOpen(next) {
      if (open === next) return;
      open = next;
      wrapper.dataset.open = String(open);
      // The row carries the open state too: it is what the styles highlight
      // and what reveals the help note that follows the row.
      line?.classList.toggle("is-open", open);
      button.setAttribute("aria-expanded", String(open));
      list.hidden = !open;
      if (open) root.document.addEventListener("pointerdown", closeOnOutsidePointer, true);
      else root.document.removeEventListener("pointerdown", closeOnOutsidePointer, true);
      if (open) {
        const checked = options.findIndex((option) => option.checked);
        active = options[checked] && !options[checked].disabled ? checked : nextEnabledIndex(options, -1, 1);
        // A row near the bottom of a scrolling panel (the phone settings
        // sheet) opened its list below the fold, showing one choice at most.
        // The whole list scrolls into view, as far as it fits; a list taller
        // than the panel keeps the row's own button in view above it.
        list.scrollIntoView?.({block: "nearest"});
        button.scrollIntoView?.({block: "nearest"});
      }
      showActive();
    }

    function pick(position) {
      const option = options[position];
      if (!option || option.disabled) return;
      // The entry that stands for what is in force now changes nothing. The
      // choice kept under it, picked again, is put in force when the app
      // asks for that (data-picker-rechoose), as choosing "your limit in
      // Custom" under Automatic does.
      const rechoose = !option.checked && option.index === select.selectedIndex &&
        select.dataset.pickerRechoose === "true";
      if (!option.inert) choose(select, option.index, rechoose);
      setOpen(false);
      render();
    }

    // Safari does not focus a clicked button, so focusout alone would leave
    // the list open after a click elsewhere and arrow keys would not reach it.
    // The row's label toggles the list itself, so a press on it is not outside.
    // A primary-button press closes the row once it is released (see
    // watchPresses), so the click still lands where it was aimed.
    const closeAfterPress = (pressed) => closeHolding(pressed, wrapper, () => setOpen(false));
    function closeOnOutsidePointer(event) {
      if (wrapper.contains(event.target) || label?.contains(event.target)) return;
      if (pressing) afterPress.add(closeAfterPress);
      else setOpen(false);
    }

    button.addEventListener("click", () => {
      button.focus();
      setOpen(!open);
    });
    // Keep focus on the button while an option is pressed, so the list does
    // not close on blur before the click lands.
    list.addEventListener("mousedown", (event) => event.preventDefault());
    list.addEventListener("click", (event) => {
      const item = event.target.closest(".picker__option");
      if (item) pick(Number(item.dataset.index));
    });
    list.addEventListener("mousemove", (event) => {
      const item = event.target.closest(".picker__option");
      if (!item) return;
      const index = Number(item.dataset.index);
      if (index !== active && !options[index]?.disabled) {
        active = index;
        showActive();
      }
    });
    const closeIfFocusLeft = (pressed) => {
      if (wrapper.contains(root.document.activeElement)) return;
      closeHolding(pressed, wrapper, () => setOpen(false));
    };
    wrapper.addEventListener("focusout", (event) => {
      if (wrapper.contains(event.relatedTarget)) return;
      if (pressing) afterPress.add(closeIfFocusLeft);
      else setOpen(false);
    });
    button.addEventListener("keydown", (event) => {
      if (event.ctrlKey || event.metaKey || event.altKey) return;
      const key = event.key;
      if (!open) {
        if (key === "ArrowDown" || key === "ArrowUp") {
          event.preventDefault();
          event.stopPropagation();
          setOpen(true);
        } else if (key === " " || key === "Enter") {
          // The button's own click opens the list; the page's shortcuts stay out.
          event.stopPropagation();
        }
        return;
      }
      // Everything typed while the list is open belongs to the list, not to
      // the page's single-key shortcuts or the sidebar's Escape.
      if (key === "Tab") {
        setOpen(false);
        return;
      }
      event.stopPropagation();
      if (key === "Escape") {
        event.preventDefault();
        setOpen(false);
      } else if (key === "ArrowDown" || key === "ArrowUp") {
        event.preventDefault();
        active = nextEnabledIndex(options, active, key === "ArrowDown" ? 1 : -1);
        showActive();
      } else if (key === "Home" || key === "End") {
        event.preventDefault();
        active = key === "Home" ? nextEnabledIndex(options, -1, 1) : nextEnabledIndex(options, options.length, -1);
        showActive();
      } else if (key === "Enter" || key === " ") {
        event.preventDefault();
        pick(active);
      } else if (key.length === 1) {
        const now = Date.now();
        typed = now - typedAt > 700 ? key : typed + key;
        typedAt = now;
        const match = typeaheadIndex(options, active, typed);
        if (match !== -1) {
          active = match;
          showActive();
        }
      }
    });

    return {
      root: wrapper,
      render,
      toggle: () => {
        if (button.disabled) return;
        button.focus();
        setOpen(!open);
      }
    };
  }

  // data-picker="row" is a line of the settings sidebar. data-picker="field"
  // is a form field on the join page: the same control, laid out by the
  // field, with its list dropping over what follows instead of pushing it.
  function enhance(select) {
    if (!select || select.dataset.pickerReady === "true") return null;
    const kind = select.dataset.picker;
    if (kind !== "row" && kind !== "field") return null;
    watchPresses();
    pickerCount += 1;
    const id = `${select.id || "select"}-picker-${pickerCount}`;
    const label = select.id ? root.document.querySelector(`label[for="${select.id}"]`) : null;
    if (label && !label.id) label.id = `${id}-label`;
    const line = select.closest(kind === "field" ? ".form-field" : ".setting-line, .device-row");
    const picker = buildRow(select, id, label?.id || "", line, label);
    const described = select.getAttribute("aria-describedby");
    if (described) picker.root.querySelector(".picker__button").setAttribute("aria-describedby", described);

    select.dataset.pickerReady = "true";
    select.classList.add("picker-native");
    select.tabIndex = -1;
    select.setAttribute("aria-hidden", "true");
    line?.classList.add(kind === "field" ? "form-field--picker" : "setting-line--row");
    if (select.dataset.pickerChips === "true") line?.classList.add("setting-line--chips");
    select.after(picker.root);
    // The label still names the select, but the whole row is the control the
    // user sees: a click on the name opens or closes the row.
    // A chip row has no list on screen to open: its name moves focus to
    // the chip in force instead.
    label?.addEventListener("click", (event) => {
      event.preventDefault();
      const chip = picker.root.querySelector('.picker__chip[tabindex="0"]');
      if (chip) chip.focus();
      else picker.toggle();
    });
    // Pressing the name must not take focus from the row's button, or an
    // open row would close on blur and then reopen on the click.
    label?.addEventListener("mousedown", (event) => event.preventDefault());
    // app.js focuses the native select directly (for example cameraQuality.focus()).
    // The select is hidden and aria-hidden, so pass that focus to the visible row
    // button, where the focus ring and the screen reader are.
    select.addEventListener("focus", () => picker.root.querySelector(".picker__button")?.focus());

    let scheduled = false;
    const schedule = () => {
      if (scheduled) return;
      scheduled = true;
      Promise.resolve().then(() => {
        scheduled = false;
        picker.render();
      });
    };
    select.addEventListener("change", schedule);
    watchProperty(select, "value", schedule);
    watchProperty(select, "selectedIndex", schedule);
    new root.MutationObserver(schedule).observe(select, {
      childList: true,
      subtree: true,
      characterData: true,
      attributes: true,
      attributeFilter: ["disabled", "title", "label", "selected", "data-picker-display", "data-picker-checked",
        "data-picker-checked-label", "data-picker-chosen-note", "data-picker-hint"]
    });
    picker.render();
    return picker;
  }

  function enhanceAll(scope) {
    if (!scope) return;
    scope.querySelectorAll("select[data-picker]").forEach(enhance);
  }

  utilities.enhance = enhance;
  utilities.enhanceAll = enhanceAll;
  Object.freeze(utilities);
  root.SlowMeetSelectPicker = utilities;
  if (typeof module !== "undefined" && module.exports) module.exports = utilities;

  if (root.document && root.MutationObserver && root.HTMLSelectElement) {
    const start = () => {
      enhanceAll(root.document.querySelector("#meeting-sidebar"));
      enhanceAll(root.document.querySelector("#join-form"));
      enhanceAll(root.document.querySelector(".brand-bar"));
    };
    if (root.document.readyState === "loading") root.document.addEventListener("DOMContentLoaded", start);
    else start();
  }
})(globalThis);
