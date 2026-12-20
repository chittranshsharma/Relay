"use strict";
const el = (id) => document.getElementById(id);
const labels = {
  all: "All deliveries",
  review: "Needs review",
  uncertain: "Unconfirmed",
  ready: "Queued",
  done: "Delivered",
};
const date = new Intl.DateTimeFormat(undefined, {
  dateStyle: "medium",
  timeStyle: "medium",
});
let tenant = "demo",
  token = "",
  state = "all",
  page = 1,
  current,
  detailRequest,
  timer;

function node(tag, text, cls = "") {
  const n = document.createElement(tag);
  n.textContent = text;
  n.className = cls;
  return n;
}

async function read(path, signal) {
  const headers = token ? { Authorization: "Bearer " + token } : {};
  const res = await fetch("/v1/tenants/" + encodeURIComponent(tenant) + path, {
    signal,
    headers,
    redirect: "error",
  });
  if (!res.ok) {
    const messages = {
      400: "Use letters, numbers, underscores or hyphens for IDs.",
      401: "Open Workspace and enter your tenant ID and bearer token.",
      403: "This token cannot access that workspace.",
      404: "This lead is unavailable.",
    };
    throw new Error(
      messages[res.status] ||
        "Relay could not read the ledger. Check the server and refresh.",
    );
  }
  return res.json();
}

for (const [key, label] of Object.entries(labels)) {
  const b = node("button", label);
  b.append(node("span", "–"));
  b.onclick = () => {
    state = key;
    page = 1;
    load();
  };
  b.dataset.state = key;
  el("filters").append(b);
}

async function load() {
  clearTimeout(timer);
  current?.abort();
  const { signal } = (current = new AbortController());
  el("rows").replaceChildren();
  el("notice").textContent = "Loading deliveries…";
  el("stamp").textContent = el("range").textContent = "";
  el("back").disabled = el("next").disabled = true;
  for (const b of el("filters").children) {
    b.setAttribute("aria-pressed", String(state === b.dataset.state));
    b.lastChild.textContent = "–";
  }
  try {
    const q = el("search").value.trim();
    const params = new URLSearchParams({
      q,
      state: state === "all" ? "" : state,
      page,
    });
    const data = await read("/deliveries?" + params, signal);
    if (signal.aborted) return;
    data.all = data.done + data.review + data.ready + data.uncertain;
    for (const b of el("filters").children)
      b.lastChild.textContent = data[b.dataset.state];
    const total = data[state],
      start = (page - 1) * data.page_size;
    if (page > 1 && start >= total) {
      page = 1;
      return load();
    }
    el("notice").textContent = data.items.length
      ? ""
      : q || state !== "all"
        ? "No matches. Change your filter or search."
        : "No deliveries yet. Send a lead event to this tenant to get started.";
    for (const item of data.items) {
      const b = node("button", "", "row delivery");
      b.append(
        node("strong", item.lead_id),
        node("span", labels[item.state], "badge " + item.state),
        node("span", item.attempts),
        node("span", date.format(new Date(item.created))),
      );
      b.onclick = () => showHistory(item.lead_id);
      el("rows").append(b);
    }
    el("range").textContent = total
      ? start + 1 + "–" + (start + data.items.length) + " of " + total
      : "0 deliveries";
    el("back").disabled = page === 1;
    el("next").disabled = start + data.items.length >= total;
    el("stamp").textContent = "Updated " + new Date().toLocaleTimeString();
  } catch (e) {
    if (!signal.aborted)
      el("notice").textContent =
        e instanceof TypeError
          ? "Connection failed. Check the server and refresh."
          : e.message;
  }
}

async function showHistory(id) {
  detailRequest?.abort();
  const { signal } = (detailRequest = new AbortController());
  el("lead").textContent = id;
  const list = el("history");
  list.textContent = "Loading timeline…";
  el("detail").showModal();
  try {
    const entries = await read(
      "/leads/" + encodeURIComponent(id) + "/timeline",
      signal,
    );
    if (signal.aborted) return;
    list.replaceChildren();
    for (const e of entries) {
      const title = {
        event: "Event received",
        attempt: "Write intent recorded",
        decision: "Delivery decision",
        recheck: "Operator recheck",
      }[e.kind];
      const item = node("section", "");
      item.append(node("time", date.format(new Date(e.at))), node("h3", title));
      if (e.event) item.append(node("p", e.event));
      if (e.attempt)
        item.append(
          node("p", "Attempt " + e.attempt + (e.actor ? " · " + e.actor : "")),
        );
      if (e.outcome) {
        item.append(node("strong", labels[e.outcome] || "Retry authorized"));
        item.append(node("p", "Evidence: " + e.source));
        if (e.matches != null)
          item.append(
            node(
              "p",
              "Matches: " +
                e.matches +
                " · Authoritative: " +
                (e.authoritative ? "yes" : "no") +
                " · Settled: " +
                (e.settled ? "yes" : "no"),
            ),
          );
      }
      list.append(item);
    }
  } catch (e) {
    if (!signal.aborted)
      list.textContent =
        "Could not load the timeline. Close and reopen to retry.";
  }
}

el("refresh").onclick = load;
el("search").oninput = () => {
  clearTimeout(timer);
  current?.abort();
  el("back").disabled = el("next").disabled = true;
  page = 1;
  timer = setTimeout(load, 200);
};
el("back").onclick = () => {
  page--;
  load();
};
el("next").onclick = () => {
  page++;
  load();
};
el("switch").onclick = () => {
  el("tenant").value = tenant;
  el("connect").showModal();
};
for (const b of document.querySelectorAll("[data-close]"))
  b.onclick = () => b.closest("dialog").close();
el("connect").onclose = () => {
  el("token").value = "";
};
el("detail").onclose = () => {
  detailRequest.abort();
  el("history").replaceChildren();
  el("lead").textContent = "";
};
el("credentials").onsubmit = (e) => {
  e.preventDefault();
  tenant = el("tenant").value;
  token = el("token").value;
  el("workspace").textContent = tenant;
  el("connect").close();
  el("search").value = "";
  state = "all";
  page = 1;
  load();
};
load();
