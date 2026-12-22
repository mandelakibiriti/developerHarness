"use strict";
// Shared button vocabulary: one name and one icon per action, icon after the
// text. Everything is built with DOM calls, never HTML strings.
(function () {
  const NS = "http://www.w3.org/2000/svg";
  // 24x24 line icons, drawn with currentColor
  const PATHS = {
    launch: ["M7 17 17 7", "M8 7h9v9"],
    stop: ["M7 7h10v10H7z"],
    rescan: ["M20 11a8 8 0 0 0-14.9-3", "M4 4v4h4", "M4 13a8 8 0 0 0 14.9 3", "M20 20v-4h-4"],
    hub: ["M4 5h6v6H4z", "M14 5h6v6h-6z", "M4 15h6v4H4z", "M14 15h6v4h-6z"],
    install: ["M12 4v11", "M7 11l5 5 5-5", "M5 20h14"],
    copy: ["M9 9h10v10H9z", "M5 15V5h10"],
  };
  // The only labels buttons may have. "Launch" starts a tool if it is not
  // running and opens it if it has a page.
  const ACTIONS = {
    launch: "Launch",
    stop: "Stop",
    rescan: "Rescan",
    hub: "Hub",
    install: "Install",
    copy: "Copy command",
  };

  function icon(name) {
    const svg = document.createElementNS(NS, "svg");
    svg.setAttribute("viewBox", "0 0 24 24");
    svg.setAttribute("width", "14");
    svg.setAttribute("height", "14");
    svg.setAttribute("fill", "none");
    svg.setAttribute("stroke", "currentColor");
    svg.setAttribute("stroke-width", "2");
    svg.setAttribute("stroke-linecap", "round");
    svg.setAttribute("stroke-linejoin", "round");
    svg.setAttribute("aria-hidden", "true");
    svg.setAttribute("focusable", "false");
    svg.classList.add("kit-icon");
    for (const d of PATHS[name] || []) {
      const p = document.createElementNS(NS, "path");
      p.setAttribute("d", d);
      svg.append(p);
    }
    return svg;
  }

  // decorate sets the text of an existing button or link to the action's
  // label with its icon after it. aria-label names the tool where there are
  // several buttons with the same text.
  function decorate(node, action, subject) {
    node.replaceChildren(ACTIONS[action], icon(action));
    if (subject) node.setAttribute("aria-label", ACTIONS[action] + " " + subject);
    return node;
  }

  function button(action, subject, onclick) {
    const b = document.createElement("button");
    b.type = "button";
    b.className = "btn secondary";
    decorate(b, action, subject);
    if (onclick) b.onclick = onclick;
    return b;
  }

  function link(action, subject, href) {
    const a = document.createElement("a");
    a.className = "btn secondary";
    a.href = href;
    a.target = "_blank";
    a.rel = "noopener noreferrer";
    return decorate(a, action, subject);
  }

  window.Kit = { icon, decorate, button, link, ACTIONS };
})();
