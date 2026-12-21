// Store an explicit allowlist of aggregate counts. Never persist audit rows.
export function totals(data, date) {
  if (
    !/^\d{4}-\d\d-\d\d$/.test(date) ||
    !Number.isFinite(Date.parse(date)) ||
    new Date(date).toISOString().slice(0, 10) !== date
  )
    throw Error("Choose a valid audit date.");
  const { results, coverage } = data;
  const count = (flag) => results.filter((r) => r.flags.includes(flag)).length;
  return {
    date,
    total: results.length,
    review: results.length - count("clear"),
    matched: coverage.matched,
    comparable: results.length - count("unknown"),
    missing: count("missing"),
    unassigned: count("owner"),
    owners: coverage.owner,
    late: count("delay"),
    timed: coverage.timed,
    limit: data.limit,
  };
}
export const metrics = {
  missing: [
    "Unmatched rate",
    "missing",
    "comparable",
    "submissions with usable identifiers",
  ],
  review: ["Review rate", "review", "total", "all submissions"],
  unassigned: [
    "Unassigned rate",
    "unassigned",
    "owners",
    "contacts checked for owners",
  ],
  late: ["Slow creation rate", "late", "timed", "timed submissions"],
};
export function trend(entries, metric) {
  const [, num, den] = metrics[metric];
  return [...entries]
    .sort((a, b) => a.date.localeCompare(b.date))
    .map((e) => ({
      date: e.date,
      count: e[num],
      checked: e[den],
      rate: e[den] ? (100 * e[num]) / e[den] : null,
      limit: e.limit,
    }));
}
export function profile(name, agency, accent) {
  name = name.trim();
  if (!name || name.length > 52)
    throw Error("Enter a client name up to 52 characters.");
  return { name, agency: agency.trim().slice(0, 52), accent };
}

// Transactions check revisions so a stale tab cannot restore a deleted profile
// or silently overwrite an audit saved elsewhere.
async function transact(mode, action) {
  const db = await new Promise((resolve, reject) => {
    const req = indexedDB.open("relay-agency", 1);
    req.onupgradeneeded = () =>
      req.result.createObjectStore("clients", { keyPath: "id" });
    req.onerror = () => reject(req.error);
    req.onsuccess = () => resolve(req.result);
  });
  try {
    return await new Promise((resolve, reject) => {
      const tx = db.transaction("clients", mode);
      const clients = tx.objectStore("clients");
      const request = clients.getAll();
      let result;
      request.onsuccess = () => {
        try {
          result = action(request.result, clients);
        } catch (err) {
          tx.abort();
          reject(err);
        }
      };
      tx.oncomplete = () => resolve(result);
      tx.onabort = () => reject(tx.error);
    });
  } finally {
    db.close();
  }
}
export function listClients() {
  return transact("readonly", (rows) =>
    rows.sort((a, b) => a.name.localeCompare(b.name)),
  );
}
export function commit(previous, change) {
  return transact("readwrite", (rows, store) => {
    const stored = previous && rows.find((r) => r.id === previous.id);
    if (previous && stored?.revision !== previous.revision)
      throw Error(
        "This client changed in another tab. Reopen the workspace before saving.",
      );
    if (!change) {
      store.delete(stored.id);
      return null;
    }
    const next = {
      ...(stored || { id: crypto.randomUUID(), history: [] }),
      ...change,
      revision: (stored?.revision || 0) + 1,
    };
    if (
      rows.some(
        (r) =>
          r.id !== next.id && r.name.toLowerCase() === next.name.toLowerCase(),
      )
    )
      throw Error("That client already exists. Use a distinct name.");
    store.put(next);
    return next;
  });
}

export function importClients(clients) {
  return transact("readwrite", (rows, store) => {
    const names = new Set(rows.map((r) => r.name.toLowerCase()));
    for (const client of clients) {
      let name = client.name,
        n = 1;
      while (names.has(name.toLowerCase()))
        name = client.name.slice(0, 32) + " (copy " + n++ + ")";
      names.add(name.toLowerCase());
      store.add({ ...client, name, id: crypto.randomUUID(), revision: 1 });
    }
  });
}
