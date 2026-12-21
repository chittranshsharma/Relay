"""Run against the loopback site. Each engine gets an isolated browser profile."""

import os
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

URL = f"http://127.0.0.1:{int(os.getenv('RELAY_HTTP_PORT', '8080'))}/audit#workspace"


def verify(engine):
    browser = engine.launch()
    context = browser.new_context()
    page = context.new_page()
    page.set_default_timeout(4000)
    errors = []
    page.on("pageerror", lambda exc: errors.append(str(exc)))
    page.on("dialog", lambda dialog: dialog.accept())
    page.goto(URL)
    page.wait_for_selector("#profile")
    page.wait_for_load_state("networkidle")
    requests = []
    page.on("request", lambda r: requests.append(r.url))
    page.route("**/*", lambda route: route.abort())

    def widths():
        for w in [320, 390, 768, 1200]:
            page.set_viewport_size({"width": w, "height": 820})
            assert page.evaluate("document.documentElement.scrollWidth") <= w, (
                engine.name,
                w,
            )

    def records():
        return page.evaluate("""async () =>new Promise((resolve,reject)=>{
          const req=indexedDB.open('relay-agency')
          req.onsuccess=()=>{
          const db=req.result
          const all=db.transaction('clients').objectStore('clients').getAll()
          all.onsuccess=()=>{resolve(all.result.map(({logo,...other})=>({...other,hasLogo:!!logo})));db.close()}
          all.onerror=()=>reject(all.error)
          }
        })""")

    def audit(match):
        for i, content in enumerate(
            ["id,email\nsecret,a@example.org\nb,b@example.org", "email\n" + match]
        ):
            page.locator("#files input[type=file]").nth(i).set_input_files(
                {
                    "name": "hidden.csv",
                    "mimeType": "text/csv",
                    "buffer": content.encode(),
                }
            )
        page.wait_for_selector(".source:nth-child(2) select")
        page.click("#run")
        page.wait_for_selector("#historySave")

    def save(date):
        page.fill("#auditDate", date)
        page.click("#saveAudit")
        expect(page.locator("#historyMessage")).to_contain_text(date)

    def create(name):
        page.fill("#profileName", name)
        page.click("#saveProfile")
        expect(page.locator("#selectedName")).to_have_text(name)

    widths()
    page.fill("#profileAgency", "Studio")
    create("Aster")
    page.click("#clientAudit")
    audit("a@example.org")
    assert records()[0]["history"] == []
    save("2026-03-01")
    page.click("#edit")
    audit("a@example.org\nb@example.org")
    save("2026-02-01")
    save("2026-02-01")
    page.click("#agencyOpen")
    assert page.input_value("#clientName") == "Aster"
    page.fill("#agencyName", "Studio One")
    page.select_option("#accent", "plum")
    page.fill("#dealValue", "123456")
    page.fill("#closeRate", "55")
    page.fill("#period", "Sensitive period")
    page.locator("#logo").set_input_files(
        Path(__file__).resolve().parents[1] / "internal/api/site/courier.png"
    )
    page.wait_for_selector("#mark")
    page.click("#saveBrand")
    expect(page.locator("#brandMessage")).to_have_text("Branding saved.")
    saved = records()
    assert saved[0]["hasLogo"] and len(saved[0]["history"]) == 2
    for value in ["secret", "example.org", "hidden.csv", "123456", "Sensitive period"]:
        assert value not in str(saved)
    page.click("#agencyBack")
    page.click("#workspaceOpen")
    page.wait_for_selector("#chart svg")
    widths()
    assert page.locator("#chart circle").count() == 2
    assert "50.0%" in page.inner_text("#chart")
    page.select_option("#metric", "late")
    assert page.locator("#chart circle").count() == 0
    assert "Unchecked" in page.inner_text("#entries")
    page.click("#addClient")
    create("Birch")
    assert page.locator("#entries div").count() == 0
    page.click("#clientAudit")
    audit("b@example.org")
    page.click("#agencyOpen")
    assert page.input_value("#clientName") == "Birch"
    assert not page.input_value("#agencyName") and not page.is_visible("#mark")
    assert not page.input_value("#dealValue")
    page.click("#workspaceOpen")
    page.click("#backups summary")
    phrase = "synthetic demo phrase"
    page.fill("#passphrase", phrase)
    with page.expect_download() as dl:
        page.click("#exportBackup")
    raw = dl.value.path().read_bytes()
    assert b"Studio One" not in raw and b"Aster" not in raw
    for data, password in [
        (raw, phrase + "x"),
        (raw[:-1] + bytes([raw[-1] ^ 1]), phrase),
    ]:
        page.fill("#passphrase", password)
        page.locator("#backupFile").set_input_files(
            {
                "name": "bad.relay",
                "mimeType": "application/octet-stream",
                "buffer": data,
            }
        )
        page.click("#restore")
        expect(page.locator("#backupStatus")).to_contain_text("Cannot unlock")
        assert len(records()) == 2
    page.fill("#passphrase", phrase)
    page.locator("#backupFile").set_input_files(dl.value.path())
    page.click("#restore")
    expect(page.locator("#backupStatus")).to_contain_text("Restored 2")
    expect(page.locator("#clients button")).to_have_count(4)
    assert any(
        c["name"] == "Aster (copy 1)" and c["hasLogo"] and len(c["history"]) == 2
        for c in records()
    )
    for name in ["Aster (copy 1)", "Birch (copy 1)"]:
        page.get_by_role("button", name=name, exact=True).click()
        page.click("#deleteClient")
        expect(page.get_by_role("button", name=name, exact=True)).to_have_count(0)
    assert not requests, requests
    page.unroute("**/*")
    page.goto(URL)
    page.reload()
    expect(page.locator("#selectedName")).to_have_text("Aster")
    page.click("#clientAudit")
    audit("b@example.org")
    page.click("#agencyOpen")
    assert page.input_value("#agencyName") == "Studio One"
    assert page.input_value("#accent") == "plum" and page.is_visible("#mark")
    page.click("#agencyBack")
    other = context.new_page()
    other.goto(URL)
    other.click("#editClient")
    other.fill("#profileName", "Aster updated")
    other.click("#saveProfile")
    expect(other.locator("#selectedName")).to_have_text("Aster updated")
    page.click("#saveAudit")
    expect(page.locator("#historyMessage")).to_contain_text("another tab")
    page.click("#workspaceOpen")
    page.click("#entries button")
    expect(page.locator("#entries button")).to_have_count(1)
    page.click("#eraseHistory")
    expect(page.locator("#entries button")).to_have_count(0)
    page.click("#deleteClient")
    expect(page.locator("#selectedName")).to_have_text("Birch")
    assert len(records()) == 1
    page.click("#deleteClient")
    page.wait_for_selector("#profile")
    assert records() == []
    assert not errors, errors
    print(
        engine.name,
        "passed profile isolation, opt-in storage, charts, branding, stale tab and deletion",
    )
    browser.close()


with sync_playwright() as pw:
    for browser_engine in [pw.chromium, pw.firefox, pw.webkit]:
        verify(browser_engine)
