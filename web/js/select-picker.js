// The settings sidebar shows each <select> as chips or as a button that
// expands its options in place. The <select> stays in the page as the source
// of truth: the app keeps reading and writing it, and a control built here
// mirrors it both ways. Without this script the selects simply show.
(function exposeSelectPicker(root) {
  // A disabled option carries its reason at the end of its text, as in
  // "TURN over UDP (Not configured on this server)" or "3 Mbps (server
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

  function readOptions(select) {
    return [...select.options].map((option, index) => {
      const parts = optionParts(option.textContent, option.title, option.disabled);
      return {index, label: parts.label, detail: parts.detail, disabled: option.disabled};
    });
  }

  // Choosing in the new control does what choosing in the select did: the
  // value changes and input and change events bubble from the select.
  function choose(select, index) {
    const option = select.options[index];
    if (!option || option.disabled || select.disabled || select.selectedIndex === index) return;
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

  function buildChips(select, id, labelId) {
    const group = element("div", "picker picker--chips", {role: "radiogroup"});
    if (labelId) group.setAttribute("aria-labelledby", labelId);
    let options = [];
    let signature = null;

    function rebuild() {
      group.replaceChildren(...options.map((option) => {
        const chip = element("button", "picker__chip", {type: "button", role: "radio", "data-index": String(option.index)});
        chip.textContent = option.label;
        if (option.detail) chip.title = option.detail;
        return chip;
      }));
    }

    function render() {
      const hadFocus = group.contains(root.document.activeElement);
      options = readOptions(select);
      const nextSignature = JSON.stringify(options);
      if (nextSignature !== signature) {
        signature = nextSignature;
        rebuild();
      }
      const selected = select.selectedIndex;
      const tabStop = options[selected] && !options[selected].disabled
        ? selected
        : options.findIndex((option) => !option.disabled);
      [...group.children].forEach((chip, index) => {
        chip.setAttribute("aria-checked", String(index === selected));
        chip.tabIndex = index === tabStop ? 0 : -1;
        chip.disabled = select.disabled || options[index].disabled;
      });
      if (hadFocus && !group.contains(root.document.activeElement)) group.children[tabStop]?.focus();
    }

    group.addEventListener("click", (event) => {
      const chip = event.target.closest(".picker__chip");
      if (chip) choose(select, Number(chip.dataset.index));
    });
    group.addEventListener("keydown", (event) => {
      const chip = event.target.closest(".picker__chip");
      if (!chip || event.ctrlKey || event.metaKey || event.altKey) return;
      const from = Number(chip.dataset.index);
      let target = -1;
      if (event.key === "ArrowRight" || event.key === "ArrowDown") target = nextEnabledIndex(options, from, 1);
      else if (event.key === "ArrowLeft" || event.key === "ArrowUp") target = nextEnabledIndex(options, from, -1);
      else if (event.key === "Home") target = nextEnabledIndex(options, -1, 1);
      else if (event.key === "End") target = nextEnabledIndex(options, options.length, -1);
      else if (event.key === " " || event.key === "Enter") {
        // The button's own activation still runs; the page's shortcuts do not.
        event.stopPropagation();
        return;
      } else return;
      event.preventDefault();
      event.stopPropagation();
      choose(select, target);
      render();
      group.children[target]?.focus();
    });

    return {root: group, render, focus: () => (group.querySelector('[tabindex="0"]') || group.firstElementChild)?.focus()};
  }

  function buildList(select, id, labelId) {
    const wrapper = element("div", "picker picker--list");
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
    list.hidden = true;
    wrapper.append(button, list);

    let options = [];
    let signature = null;
    let open = false;
    let active = -1;
    let typed = "";
    let typedAt = 0;

    function rebuild() {
      list.replaceChildren(...options.map((option) => {
        const item = element("li", "picker__option", {role: "option", id: `${id}-option-${option.index}`, "data-index": String(option.index)});
        const label = element("span", "picker__option-label");
        label.textContent = option.label;
        item.append(label);
        if (option.detail) {
          const detail = element("span", "picker__option-detail");
          detail.textContent = option.detail;
          item.append(detail);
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
      options = readOptions(select);
      const nextSignature = JSON.stringify(options);
      if (nextSignature !== signature) {
        signature = nextSignature;
        rebuild();
        if (active >= options.length) active = select.selectedIndex;
      }
      const selected = select.selectedIndex;
      value.textContent = options[selected]?.label || "";
      button.disabled = select.disabled;
      [...list.children].forEach((item, index) => {
        item.setAttribute("aria-selected", String(index === selected));
        if (options[index].disabled) item.setAttribute("aria-disabled", "true");
        else item.removeAttribute("aria-disabled");
      });
      showActive();
    }

    function setOpen(next) {
      if (open === next) return;
      open = next;
      wrapper.dataset.open = String(open);
      button.setAttribute("aria-expanded", String(open));
      list.hidden = !open;
      if (open) {
        const selected = select.selectedIndex;
        active = options[selected] && !options[selected].disabled ? selected : nextEnabledIndex(options, -1, 1);
      }
      showActive();
    }

    function pick(index) {
      if (options[index]?.disabled) return;
      choose(select, index);
      setOpen(false);
      render();
    }

    button.addEventListener("click", () => setOpen(!open));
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
    wrapper.addEventListener("focusout", (event) => {
      if (!wrapper.contains(event.relatedTarget)) setOpen(false);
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

    return {root: wrapper, render, focus: () => button.focus()};
  }

  function enhance(select) {
    if (!select || select.dataset.pickerReady === "true") return null;
    const kind = select.dataset.picker;
    if (kind !== "chips" && kind !== "list") return null;
    pickerCount += 1;
    const id = `${select.id || "select"}-picker-${pickerCount}`;
    const label = select.id ? root.document.querySelector(`label[for="${select.id}"]`) : null;
    if (label && !label.id) label.id = `${id}-label`;
    const picker = (kind === "chips" ? buildChips : buildList)(select, id, label?.id || "");
    const described = select.getAttribute("aria-describedby");
    const named = picker.root.querySelector(".picker__button") || picker.root;
    if (described) named.setAttribute("aria-describedby", described);

    select.dataset.pickerReady = "true";
    select.classList.add("picker-native");
    select.tabIndex = -1;
    select.setAttribute("aria-hidden", "true");
    select.closest(".setting-line, .device-row")?.classList.add("setting-line--stacked");
    select.after(picker.root);
    // The label still names the select; a click on it should reach the
    // control the user can see.
    label?.addEventListener("click", (event) => {
      event.preventDefault();
      picker.focus();
    });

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
      attributeFilter: ["disabled", "title", "label", "selected"]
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
    const start = () => enhanceAll(root.document.querySelector("#meeting-sidebar"));
    if (root.document.readyState === "loading") root.document.addEventListener("DOMContentLoaded", start);
    else start();
  }
})(globalThis);
