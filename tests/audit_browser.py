import os
import shutil
import subprocess
from pathlib import Path

from playwright.sync_api import sync_playwright

PORT = int(os.getenv("RELAY_HTTP_PORT", "8080"))


def verify(engine):
    b = engine.launch()
    page = b.new_page(viewport={"width": 1360, "height": 820})
    page.set_default_timeout(3500)
    errors = []
    page.on("pageerror", lambda e: errors.append(str(e)))
    page.goto(f"http://127.0.0.1:{PORT}/")
    page.evaluate("document.fonts.ready")

    def widths():
        for w in [320, 390, 768, 1024, 1360]:
            page.set_viewport_size({"width": w, "height": 820})
            width = page.evaluate("document.documentElement.scrollWidth")
            assert width <= w, (engine.name, w, width, page.url)

    widths()
    page.click('a[href="/audit#compare"]')
    page.wait_for_selector("#summary")
    assert page.inner_text("#headline") == "Audit comparison"
    page.goto(f"http://127.0.0.1:{PORT}/")
    page.click('a[href="/audit#sample"]')
    page.wait_for_selector("#summary")
    page.evaluate("document.fonts.ready")
    assert page.inner_text("#summary") == "4 of 6 flagged for review"
    widths()
    page.click("[data-filter=missing]")
    assert page.locator("tbody tr").count() == 1
    page.click("#pin")
    assert page.inner_text("#headline") == "Audit comparison"
    assert page.inner_text("[data-filter=recovered] strong") == "1"
    assert page.inner_text("[data-filter=fresh] strong") == "1"
    assert page.inner_text("[data-filter=recurring] strong") == "3"
    widths()
    page.click("#reset")
    widths()
    page.wait_for_load_state("networkidle")
    requests = []
    page.on("request", lambda r: requests.append(r.url))
    # WebKit's Playwright offline mode also rejects File API reads on Windows.
    if engine.name == "webkit":
        page.route("**/*", lambda route: route.abort())
    else:
        page.context.set_offline(True)

    def choose(i, content, enc="utf-8"):
        page.locator("#files input[type=file]").nth(i).set_input_files(
            {
                "name": "example.csv",
                "mimeType": "text/csv",
                "buffer": content.encode(enc),
            }
        )

    def verify_pdf(expected):
        page.click("#agencyOpen")
        assert not page.is_visible("#risk")
        page.fill("#agencyName", "Fieldwork Studio")
        page.fill("#clientName", "Cedar & Coast")
        page.fill("#period", "April 2026")
        page.select_option("#accent", "forest")
        page.fill("#dealValue", "18000")
        assert page.is_disabled("#savePDF")
        page.fill("#closeRate", "101")
        assert page.is_disabled("#savePDF")
        page.fill("#closeRate", "12.5")
        assert page.inner_text("#amount") == expected
        page.locator("#logo").set_input_files(
            {"name": "invalid.png", "mimeType": "image/png", "buffer": b"<svg/>"}
        )
        page.wait_for_selector("#agencyError:not(:empty)")
        assert page.is_disabled("#savePDF")
        page.click("#removeLogo")
        page.locator("#logo").set_input_files(
            Path(__file__).resolve().parents[1] / "internal/api/site/courier.png"
        )
        page.wait_for_selector("#mark")
        assert page.is_enabled("#savePDF")
        widths()
        page.evaluate(
            "window.printRequested=false; window.print=()=>{window.printRequested=true}"
        )
        page.click("#savePDF")
        assert page.evaluate("window.printRequested")
        page.emulate_media(media="print")
        assert not page.is_visible("#editor")
        assert page.is_visible("#sheet")
        if engine.name == "chromium":
            pdf = page.pdf(prefer_css_page_size=True)
            assert pdf.startswith(b"%PDF")
            if shutil.which("pdftotext"):
                body = subprocess.run(
                    ["pdftotext", "-", "-"], input=pdf, capture_output=True, check=True
                ).stdout.decode()
                assert body.count("\f") == 1
                for phrase in [
                    "Fieldwork Studio",
                    "Cedar & Coast",
                    "Executive summary",
                    expected,
                ]:
                    assert phrase in body
                for hidden in [
                    "@example.org",
                    "secret",
                    "example.csv",
                    "Print / Save PDF",
                    "Choose File",
                ]:
                    assert hidden not in body
        page.emulate_media(media="screen")
        page.click("#agencyBack")

    choose(0, "email,email\nx,x")
    page.wait_for_selector("#error:not(:empty)")
    assert "unique" in page.inner_text("#error")
    choose(
        0,
        "Mail\t<img src=x>\tcreated_time\n"
        + "private@example.org\t=SECRET\t2026-01-01T00:00Z\n" * 21
        + "other@example.org\tdata\t2026-01-01T00:00Z",
        "utf-16",
    )
    choose(
        1,
        "contact_id,email,owner,created_at\n0001,private@example.org,,2026-01-01T00:25Z",
    )
    choose(2, "contact_id\n0002")
    page.wait_for_selector(".source:last-child select")
    page.click("#run")
    assert "same identifier" in page.inner_text("#error")
    page.locator(".source:first-child select").nth(1).select_option("0")
    widths()
    page.click("#run")
    assert "22 of 22" in page.inner_text("#summary")
    assert page.locator("tbody tr").count() == 20
    page.click("#next")
    assert page.locator("tbody tr").count() == 2
    page.click("[data-filter=missing]")
    assert page.locator("tbody tr").count() == 1
    with page.expect_download() as dl:
        page.click("#download")
    contents = dl.value.path().read_text()
    assert (
        len(contents.splitlines()) == 23
        and "private" not in contents
        and "SECRET" not in contents
        and "Slow creation" in contents
        and "No opportunity" in contents
    )
    verify_pdf("USD 2,250.00")
    page.click("#edit")
    page.fill("#minutes", "30")
    page.click("#run")
    assert page.is_disabled("[data-filter=delay]")
    page.click("#reset")
    meta = "id\tcreated_time\tform_id\temail\tphone_number\nl:123\t2026-04-02T10:00:00+0000\tf:1\tbuyer@example.org\tp:+12125550100"
    for contacts, deals in [
        (
            "Record ID,Email,Additional Emails,Phone Number,Mobile Phone Number,Contact owner,Create Date,Facebook Lead ID\n001,,buyer@example.org,2125550101,12125550100,Kim,04/02/2026 3:55 PM,123",
            "Record ID,Associated Contact IDs\n33,002;001",
        ),
        (
            "Id,Email,Phone,MobilePhone,OwnerId,CreatedDate\n003abc,buyer@example.org,,12125550100,005abc,04/02/2026 3:55 PM",
            "OpportunityId,ContactId\n006abc,003abc",
        ),
        (
            "Record Id,Secondary Email,Mobile,Contact Owner,Created Time\nzcrm_01,buyer@example.org,12125550100,Kim,04/02/2026 3:55 PM",
            "Contact Name.id\nzcrm_01",
        ),
        (
            "Person - ID,Person - Email (Work),Person - Phone (Mobile),Person - Owner,Person - Add time\n1,buyer@example.org,12125550100,Kim,04/02/2026 3:55 PM",
            "Deal - ID,Person - ID\n22,1",
        ),
    ]:
        choose(0, meta, "utf-16")
        choose(1, contacts, "utf-8-sig")
        choose(2, deals)
        page.wait_for_selector(".source:last-child select")
        page.fill('[aria-label="CRM contacts — UTC offset"]', "+05:30")
        page.select_option('[aria-label="CRM contacts — Date order"]', "MDY")
        widths()
        page.click("#run")
        page.wait_for_selector("#summary")
        evidence = page.inner_text("tbody")
        assert "25 min" in evidence and "Slow creation" in evidence
        assert "email → CRM 2" in evidence and "phone → CRM 2" in evidence
        assert "No opportunity" not in evidence
        assert "1 checked for opportunities" in page.inner_text("#coverage")
        assert "1 checked for owners" in page.inner_text("#coverage")
        page.click("#reset")
    choose(
        0,
        "id,email\n=secret,a@example.org\nB,b@example.org\nC,c@example.org\nD,d@example.org",
    )
    choose(1, "email\nb@example.org")
    page.wait_for_selector(".source:nth-child(2) select")
    page.click("#run")
    page.click("#pin")
    assert page.is_visible("#baseline")
    assert page.locator("#files input[type=file]").nth(0).input_value() == ""
    choose(0, "email\nc@example.org\nb@example.org\na@example.org")
    choose(1, "email\na@example.org")
    page.wait_for_selector(".source:nth-child(2) select")
    page.click("#run")
    assert "usable values" in page.inner_text("#error")
    choose(
        0,
        "id,email\nC,c@example.org\nB,b@example.org\n=secret,a@example.org\nE,e@example.org",
    )
    page.wait_for_selector(".source:first-child select")
    page.click("#run")
    assert page.inner_text("#summary") == "3 paired by Lead ID"
    assert page.inner_text("#stamp") == "LOCAL"
    widths()
    page.click("[data-filter=recovered]")
    assert page.locator("tbody tr").count() == 1
    assert "2 → 4" in page.inner_text("tbody")
    with page.expect_download() as dl:
        page.click("#download")
    contents = dl.value.path().read_text()
    assert (
        len(contents.splitlines()) == 6
        and "secret" not in contents
        and "@" not in contents
    )
    for finding in [
        "Recovered",
        "New leaks",
        "Recurring",
        "Earlier only",
        "First seen",
    ]:
        assert finding in contents
    verify_pdf("USD 6,750.00")
    page.click("#toggle")
    assert page.inner_text("#headline") == "Later audit"
    page.click("#toggle")
    page.click("#edit")
    page.click("#run")
    assert page.inner_text("#headline") == "Audit comparison"
    page.click("#reset")
    assert (
        page.input_value("#agencyName") == "" and page.input_value("#dealValue") == ""
    )
    assert page.inner_text("#stage") == "Choose your exports"
    assert page.locator("#files select option, #results select option").count() == 0
    assert page.evaluate(
        "Array.from(document.querySelectorAll('input[type=file]')).every(f=>!f.files.length)&&!localStorage.length&&!sessionStorage.length"
    )
    assert page.locator("img").count() == 1
    assert not errors, errors

    assert not [r for r in requests if not r.startswith("blob:")]
    print(engine.name, "passed without network requests during the audit")
    b.close()


with sync_playwright() as pw:
    for browser in [pw.chromium, pw.firefox, pw.webkit]:
        verify(browser)
