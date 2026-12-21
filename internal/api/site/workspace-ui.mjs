import { backups } from "./backup.mjs";
import {
  commit,
  listClients,
  metrics,
  totals,
  trend,
  profile,
} from "./workspace.mjs";
import { applyBrand, readBrand, clearAgency } from "./agency-ui.mjs";
const $ = (id) => document.getElementById(id);
function el(tag, label) {
  const node = document.createElement(tag);
  node.textContent = label;
  return node;
}
function svg(tag, attributes) {
  const node = document.createElementNS("http://www.w3.org/2000/svg", tag);
  for (const [name, value] of Object.entries(attributes))
    node.setAttribute(name, value);
  return node;
}
function lineChart(points, metric) {
  const chart = $("chart");
  chart.replaceChildren();
  if (!points.length) {
    chart.append(el("p", "Save your first audit to start tracking changes."));
    return;
  }
  const visible = points.slice(-12);
  const graph = svg("svg", {
    viewBox: "0 0 560 185",
    role: "img",
    "aria-label":
      metrics[metric][0] +
      " over recent audits. Values are listed in audit history.",
  });
  for (const p of [0, 50, 100]) {
    const y = 153 - p * 1.37;
    graph.append(
      svg("line", { x1: 48, x2: 542, y1: y, y2: y, stroke: "#c7c9c7" }),
    );
    const text = svg("text", { x: 0, y: y + 5 });
    text.textContent = p + "%";
    graph.append(text);
  }
  let last = null;
  visible.forEach(({ rate, date, limit }, i) => {
    const x =
      visible.length === 1 ? 295 : 53 + (i * 484) / (visible.length - 1);
    if (i === 0 || i === visible.length - 1) {
      const t = svg("text", {
        x,
        y: 180,
        "text-anchor": visible.length === 1 ? "middle" : i ? "end" : "start",
      });
      t.textContent = date;
      graph.append(t);
    }
    if (rate === null) {
      last = null;
      return;
    }
    const y = 153 - rate * 1.37;
    if (last && (metric !== "late" || last.limit === limit))
      graph.append(
        svg("line", {
          x1: last.x,
          x2: x,
          y1: last.y,
          y2: y,
          stroke: "currentColor",
          "stroke-width": 3,
        }),
      );
    const dot = svg("circle", { cx: x, cy: y, r: 5, fill: "currentColor" });
    const title = svg("title", {});
    title.textContent = date + " · " + rate.toFixed(1) + "%";
    dot.append(title);
    graph.append(dot);
    last = { x, y, limit };
  });
  const current = points.at(-1),
    previous = points.at(-2);
  const label = el(
    "p",
    current.rate === null
      ? "Latest audit unchecked"
      : current.rate.toFixed(1) + "% on " + current.date,
  );
  if (
    current.rate !== null &&
    previous?.rate != null &&
    (metric !== "late" || current.limit === previous.limit)
  ) {
    const delta = Math.round((current.rate - previous.rate) * 10) / 10;
    label.append(
      el(
        "span",
        delta
          ? Math.abs(delta) +
              " percentage points " +
              (delta < 0 ? "lower" : "higher") +
              " than the previous audit"
          : "Unchanged from the previous audit",
      ),
    );
  }
  chart.append(label, graph);
}
function failure(e) {
  if (e instanceof DOMException || e instanceof TypeError)
    return "Browser storage unavailable or full. Free space or enable site storage and try again.";
  return e?.message || "Could not save in this browser.";
}

export function workspace({ audit, reset, dirty }) {
  let clients = [],
    selected = null,
    active = null,
    editing = null,
    busy = false;
  for (const [key, [title]] of Object.entries(metrics))
    $("metric").add(new Option(title, key));
  const button = $("workspaceOpen");
  function bind(client) {
    active = client;
    $("activeBar").hidden = !client;
    $("activeName").textContent = client?.name || "";
    $("historySave").hidden = !client;
    $("saveAudit").textContent = client
      ? "Save totals for " + client.name
      : "Save audit totals";
    $("storeBrand").hidden = !client;
    $("saveBrand").textContent = client
      ? "Save branding for " + client.name
      : "";
    $("historyMessage").textContent = $("brandMessage").textContent = "";
  }
  function back() {
    if (busy) return;
    $("passphrase").value = $("backupFile").value = "";
    $("workspace").hidden = true;
    $("auditViews").hidden = false;
    button.textContent = "Agency workspace";
    if (location.hash === "#workspace")
      history.replaceState(null, "", location.pathname);
    window.scrollTo(0, 0);
  }
  function edit(client) {
    editing = client;
    $("workspaceError").textContent = "";
    $("profile").hidden = false;
    $("client").hidden = true;
    $("profileTitle").textContent = client ? "Edit profile" : "New client";
    $("profileName").value = client?.name || "";
    $("profileAgency").value = client?.agency || "";
    $("profileAccent").value = client?.accent || "blue";
    $("cancelProfile").hidden = !clients.length;
    if (clients.length) $("profileName").focus();
  }
  function historyView() {
    const metric = $("metric").value;
    const points = trend(selected.history, metric);
    lineChart(points, metric);
    $("chartNote").textContent = points.length
      ? "Up to 12 recent audits, spaced by audit. Rates use " +
        metrics[metric][3] +
        ". Gaps mean no coverage" +
        (metric === "late" ? " or a changed time limit" : "") +
        "."
      : "Only dated counts are saved. Lead details stay out of history.";
    $("eraseHistory").hidden = !points.length;
    $("entries").replaceChildren(
      ...points.reverse().map((p) => {
        const row = el("div", "");
        const remove = el("button", "Remove");
        remove.className = "link";
        remove.setAttribute("aria-label", "Remove audit " + p.date);
        remove.onclick = () => {
          if (confirm("Remove " + p.date + " for " + selected.name + "?"))
            update({
              history: selected.history.filter((e) => e.date !== p.date),
            });
        };
        row.append(
          el("span", p.date),
          el(
            "span",
            (metric === "late" ? p.limit + " min · " : "") +
              p.count +
              " / " +
              p.checked,
          ),
          el("b", p.rate === null ? "Unchecked" : p.rate.toFixed(1) + "%"),
          remove,
        );
        return row;
      }),
    );
  }
  function draw(client) {
    selected = client;
    $("workspaceError").textContent = "";
    $("clients").replaceChildren(
      ...clients.map((c) => {
        const pick = el("button", c.name);
        pick.setAttribute("aria-pressed", String(c.id === client?.id));
        pick.onclick = () => {
          if (!busy) draw(c);
        };
        return pick;
      }),
    );
    if (!client) {
      edit(null);
      return;
    }
    $("profile").hidden = true;
    $("client").hidden = false;
    $("selectedName").textContent = client.name;
    $("brandInfo").textContent = [
      client.agency,
      client.accent === "blue"
        ? "Cobalt"
        : client.accent[0].toUpperCase() + client.accent.slice(1),
      client.logo ? "Logo saved" : "",
    ]
      .filter(Boolean)
      .join(" · ");
    $("clientAudit").textContent =
      active?.id === client.id
        ? "Resume audit"
        : !active && audit()
          ? "Use for this audit"
          : "Start audit →";
    historyView();
  }
  async function refresh(id) {
    clients = await listClients();
    draw(clients.find((c) => c.id === id) || clients[0]);
  }
  async function guard(target, work) {
    if (busy) return;
    busy = true;
    button.disabled = true;
    $(target).textContent = "";
    try {
      await work();
    } catch (e) {
      $(target).textContent = failure(e);
    } finally {
      busy = false;
      button.disabled = false;
    }
  }
  async function open() {
    if (!$("workspace").hidden) {
      back();
      return;
    }
    $("workspace").hidden = false;
    $("auditViews").hidden = true;
    $("client").hidden = $("profile").hidden = true;
    $("clients").replaceChildren();
    button.textContent = "Back to audit";
    window.scrollTo(0, 0);
    $("workTitle").focus();
    await guard("workspaceError", async () => {
      await refresh(active?.id || selected?.id);
      if (active) {
        const current = clients.find((c) => c.id === active.id);
        if (!current) {
          reset();
          bind(null);
          draw(selected);
        } else if (current.revision !== active.revision) {
          bind(current);
          applyBrand(current);
        }
      }
    });
  }
  function update(change, previous = selected) {
    return guard("workspaceError", async () => {
      const saved = await commit(previous, change);
      if (active && active.id === previous?.id) {
        if (!saved) {
          reset();
          bind(null);
        } else {
          bind(saved);
          if (!change.history) applyBrand(saved);
        }
      }
      await refresh(saved?.id);
    });
  }
  backups(() => refresh(selected?.id));
  button.onclick = open;
  $("addClient").onclick = () => {
    if (!busy) edit(null);
  };
  $("cancelProfile").onclick = () => draw(selected);
  $("profile").onsubmit = (e) => {
    e.preventDefault();
    try {
      update(
        profile(
          $("profileName").value,
          $("profileAgency").value,
          $("profileAccent").value,
        ),
        editing,
      );
    } catch (error) {
      $("workspaceError").textContent = failure(error);
    }
  };
  $("editClient").onclick = () => edit(selected);
  $("deleteClient").onclick = () => {
    if (
      confirm(
        "Delete " +
          selected.name +
          ", its branding and all saved audits?" +
          (active?.id === selected.id
            ? " The open audit will also close."
            : ""),
      )
    )
      update(null);
  };
  $("eraseHistory").onclick = () => {
    if (confirm("Clear all saved audits for " + selected.name + "?"))
      update({ history: [] });
  };
  $("metric").onchange = historyView;
  $("clientAudit").onclick = () => {
    if (busy) return;
    if (active?.id !== selected.id) {
      if (
        active &&
        dirty() &&
        !confirm("Starting another client clears the open audit. Continue?")
      )
        return;
      if (active) reset();
      else if (!audit() && dirty()) {
        if (!confirm("Start a new client audit and clear the current files?"))
          return;
        reset();
      } else {
        if (!$("agency").hidden) $("agencyBack").click();
        clearAgency();
      }
      bind(selected);
      applyBrand(selected);
      prepare();
    }
    back();
  };
  function prepare() {
    $("historyMessage").textContent = "";
    const now = new Date();
    $("auditDate").value = new Date(now - now.getTimezoneOffset() * 60000)
      .toISOString()
      .slice(0, 10);
  }
  $("auditDate").oninput = () => {
    $("historyMessage").textContent = "";
  };
  $("branding").addEventListener("input", () => {
    $("brandMessage").textContent = "";
  });
  $("removeLogo").addEventListener("click", () => {
    $("brandMessage").textContent = "";
  });
  $("saveAudit").onclick = () =>
    guard("historyMessage", async () => {
      const client = active;
      const entry = totals(audit(), $("auditDate").value);
      const entries = client.history.filter((e) => e.date !== entry.date);
      if (
        entries.length !== client.history.length &&
        !confirm(
          "Replace the saved totals for " +
            client.name +
            " on " +
            entry.date +
            "?",
        )
      )
        return;
      const saved = await commit(client, { history: [...entries, entry] });
      if (active === client) {
        active = saved;
        $("historyMessage").textContent =
          "Saved for " + client.name + " · " + entry.date;
      }
    });
  $("saveBrand").onclick = () =>
    guard("brandMessage", async () => {
      const client = active;
      const saved = await commit(client, readBrand());
      if (active === client) {
        active = saved;
        $("brandMessage").textContent = "Branding saved.";
      }
    });
  return {
    open,
    prepare,
    detach: () => bind(null),
    restore: () => {
      if (active) applyBrand(active);
    },
  };
}
