// Only aggregate figures pass from the audit to the printable view.
export function summarize(data, comparisons) {
  const { results, coverage: c, comparison, limit } = data;
  const counts = {};
  const frequencies = new Map();
  for (const row of comparison) {
    for (const key of ["lead", "email", "phone"]) {
      if (!row[key]) continue;
      const id = key + ":" + row[key];
      frequencies.set(id, (frequencies.get(id) || 0) + 1);
    }
  }
  let eligible = 0;
  results.forEach(({ flags }, i) => {
    for (const flag of flags) counts[flag] = (counts[flag] || 0) + 1;
    if (
      flags.includes("missing") &&
      ["lead", "email", "phone"].every(
        (k) =>
          !comparison[i][k] ||
          frequencies.get(k + ":" + comparison[i][k]) === 1,
      )
    )
      eligible++;
  });
  const total = results.length;
  const review = total - (counts.clear || 0);
  const missing = counts.missing || 0;
  const unknown = counts.unknown || 0;
  const ambiguous = total - c.matched - missing - unknown;
  const actions = [];
  if (missing)
    actions.push(
      "Verify unmatched submissions in the live CRM before importing them.",
    );
  if (unknown || ambiguous || counts.repeat)
    actions.push(
      "Check shared, conflicting or missing identifiers against the original forms.",
    );
  if (counts.owner)
    actions.push("Assign an owner to each active contact without one.");
  if (counts.deal)
    actions.push("Check sales eligibility and link any missing opportunities.");
  if (counts.delay)
    actions.push("Inspect sync logs for delays over " + limit + " minutes.");
  if (!actions.length)
    actions.push(
      "Confirm the exports cover the full period and repeat the audit after the next sync.",
    );
  const metrics = [
    ["Submissions", total],
    ["One CRM match", c.matched],
    ["No match", missing],
    ["Need review", review],
  ];
  const findings = [
    ["Ambiguous CRM matches", ambiguous, total - unknown],
    ["No usable identifier", unknown, total],
    [
      "Repeated lead ID",
      counts.repeat || 0,
      comparison.filter((r) => r.lead).length,
    ],
    ["Missing owner", counts.owner || 0, c.owner],
    ["No linked opportunity", counts.deal || 0, c.deals],
    ["Creation over " + limit + " min", counts.delay || 0, c.timed],
  ];
  let summary =
    review === 0
      ? "No issues surfaced in the checks that ran."
      : review +
        " of " +
        total +
        " submissions need review. " +
        missing +
        " had no match in the CRM export.";
  let movement = null;
  if (comparisons) {
    const count = (k) => comparisons.filter((r) => r.tags.includes(k)).length;
    const paired = comparisons.filter((r) => r.earlier && r.later).length;
    movement = [
      ["Recovered", count("recovered")],
      ["New leaks", count("fresh")],
      ["Recurring", count("recurring")],
      ["Issues fixed", count("fixed")],
    ];
    summary +=
      " " +
      paired +
      " records paired across audits. " +
      count("first") +
      " first seen, " +
      count("absent") +
      " earlier only and " +
      count("review") +
      " for manual comparison.";
    if (!paired)
      actions.unshift(
        "Check the comparison key and export scope before drawing conclusions.",
      );
  }
  return {
    metrics,
    findings,
    summary,
    actions: actions.slice(0, 3),
    movement,
    eligible,
    missing,
    comparable: total - unknown,
  };
}

// Scale both inputs by 100. Round once, half up, to the nearest cent.
function hundredths(value) {
  if (!/^\d{1,9}(?:\.\d{1,2})?$/.test(value))
    throw Error(
      "Use non-negative numbers with up to 9 digits and 2 decimal places. Leave out currency signs and commas.",
    );
  const [whole, fraction = ""] = value.split(".");
  return BigInt(whole) * 100n + BigInt(fraction.padEnd(2, "0"));
}
export function estimate(count, amount, rate, currency) {
  if (!amount && !rate) return null;
  if (!amount || !rate)
    throw Error(
      "Enter both average deal value and close rate, or leave both blank.",
    );
  const cents = hundredths(amount),
    percent = hundredths(rate);
  if (percent > 10000n) throw Error("Close rate must be between 0 and 100%.");
  const risk = (BigInt(count) * cents * percent + 5000n) / 10000n;
  const money = (n) =>
    currency +
    " " +
    (n / 100n).toLocaleString("en-US") +
    "." +
    String(n % 100n).padStart(2, "0");
  return {
    value: money(risk),
    formula:
      count +
      " eligible × " +
      Number(percent) / 100 +
      "% close rate × " +
      money(cents) +
      " average deal",
  };
}
