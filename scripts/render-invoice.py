#!/usr/bin/env python3
"""render invoice-view/v1 (`aga fa view`) as the client copy of an
invoice: one bilingual (Polish / English) A4 page with the parties, the lines,
the total due, the annotations, the payment details and the KSeF verification
QR code (KOD I) with the KSeF number under it. the VAT and gross columns, the
totals per rate, the amount in words, paid / outstanding and the signature
boxes are printed when the view has them; `aga invoice print` is the
renderer aga itself uses, this one is an example of the contract

    aga fa view fv-2026-10.xml | scripts/render-invoice.py - -o fv-2026-10.html
    aga fa view fv-2026-10.xml --draft > preview.json
    scripts/render-invoice.py preview.json -o preview.html

open the html in a browser and print it to pdf. a draft (an invoice not in
KSeF) is marked PROJEKT / DRAFT and has no QR code. only the standard library
is used
"""
import argparse
import html
import json
import sys
from decimal import Decimal

COUNTRIES = {
    "AT": "Austria", "BE": "Belgia / Belgium", "BG": "Bułgaria / Bulgaria", "CY": "Cypr / Cyprus",
    "CZ": "Czechy / Czechia", "DE": "Niemcy / Germany", "DK": "Dania / Denmark", "EE": "Estonia",
    "ES": "Hiszpania / Spain", "FI": "Finlandia / Finland", "FR": "Francja / France",
    "HR": "Chorwacja / Croatia", "HU": "Węgry / Hungary", "IE": "Irlandia / Ireland",
    "IT": "Włochy / Italy", "LT": "Litwa / Lithuania", "LU": "Luksemburg / Luxembourg",
    "LV": "Łotwa / Latvia", "MT": "Malta", "NL": "Holandia / Netherlands", "PL": "Polska / Poland",
    "PT": "Portugalia / Portugal", "RO": "Rumunia / Romania", "SE": "Szwecja / Sweden",
    "SI": "Słowenia / Slovenia", "SK": "Słowacja / Slovakia",
}


def fail(msg):
    sys.exit(f"render-invoice: {msg}")


def esc(value):
    return html.escape(str(value)) if value not in (None, "") else ""


def money(value):
    """polish amount: 8 000,00"""
    d = Decimal(value)
    text = f"{abs(d):,.2f}".replace(",", " ").replace(".", ",")
    return ("-" if d < 0 else "") + text


def quantity(value):
    return str(Decimal(value).normalize()).replace(".", ",")


def date(value):
    """2026-10-31 → 31.10.2026"""
    y, m, d = value.split("-")
    return f"{d}.{m}.{y}"


def rate(r):
    # np, or a Polish rate of a domestic invoice
    return esc(r) if r == "np" else esc(r) + "%"


def bi(pl, en):
    return f"{pl}<span class='en'> / {en}</span>"


def party(title, p, tax_label):
    lines = "".join(f"<div>{esc(line)}</div>" for line in p["address"])
    nip = f"<div><span class='label'>NIP:</span> {esc(p['nip'])}</div>" if p.get("nip") else ""
    # a Polish buyer has a NIP and no EU VAT ID
    tax = f"<div class=\"tax\"><span class=\"label\">{tax_label}:</span> {esc(p['vat_id'])}</div>" if p.get("vat_id") else ""
    contact = ""
    c = p.get("contact") or {}
    if c.get("phone"):
        contact += f"<div><span class='label'>{bi('Telefon', 'Phone')}:</span> {esc(c['phone'])}</div>"
    if c.get("email"):
        contact += f"<div><span class='label'>E-mail:</span> {esc(c['email'])}</div>"
    return f"""<section class="party">
  <h3>{title}</h3>
  <div class="name">{esc(p['name'])}</div>
  {lines}
  <div>{esc(COUNTRIES.get(p['country'], p['country']))}</div>
  {tax}
  {nip}
  {contact}
</section>"""


def items_table(v):
    # views from before the VAT and gross columns lack them
    gross = all("gross_amount" in it for it in v["items"])
    rows = []
    for it in v["items"]:
        unit = f" {esc(it['unit'])}" if it.get("unit") else ""
        extra = f"""<td class="num">{money(it['vat_amount'])}</td><td class="num">{money(it['gross_amount'])}</td>""" if gross else ""
        rows.append(f"""<tr><td class="lp">{it['number']}</td><td class="name">{esc(it['name'])}</td>
<td class="num">{quantity(it['quantity'])}{unit}</td><td class="num">{money(it['net_price'])}</td>
<td class="rate">{rate(it['vat_rate'])}</td><td class="num">{money(it['net_amount'])}</td>{extra}</tr>""")
    head_extra = f"<th>{bi('Kwota VAT', 'VAT amount')}</th><th>{bi('Wartość brutto', 'Gross amount')}</th>" if gross else ""
    if gross:
        foot = f"""<tr><th colspan="5">{bi('Razem', 'Total')}</th><td class="num">{money(v['net_total'])}</td>
<td class="num">{money(sum_vat(v))}</td><td class="num">{money(v['amount_due'])} {esc(v['currency'])}</td></tr>"""
        for r in v.get("rate_summary") or []:
            foot += f"""<tr class="rate"><th colspan="4">{bi('W tym', 'Tax rate')}</th><td class="rate">{rate(r['vat_rate'])}</td>
<td class="num">{money(r['net'])}</td><td class="num">{money(r['vat'])}</td><td class="num">{money(r['gross'])}</td></tr>"""
    else:
        foot = f"""<tr><th colspan="5">{bi('Razem netto', 'Net total')}</th><td class="num">{money(v['net_total'])} {esc(v['currency'])}</td></tr>"""
    return f"""<table class="items">
<thead><tr><th>Lp.<span class="en"> / No.</span></th><th>{bi('Nazwa towaru lub usługi', 'Description')}</th>
<th>{bi('Ilość', 'Quantity')}</th><th>{bi('Cena jedn. netto', 'Unit net price')}</th>
<th>{bi('Stawka VAT', 'VAT rate')}</th><th>{bi('Wartość netto', 'Net amount')}</th>{head_extra}</tr></thead>
<tbody>{''.join(rows)}</tbody>
<tfoot>{foot}</tfoot>
</table>"""


def sum_vat(v):
    return str(sum((Decimal(r["vat"]) for r in v.get("rate_summary") or []), Decimal("0")))


def due_block(v):
    rows = [f"""<div class="due">{bi('Kwota należności ogółem', 'Total due')}: <strong>{money(v['amount_due'])} {esc(v['currency'])}</strong></div>"""]
    if v.get("paid") is not None:
        rows.append(f"""<div class="paid">{bi('Zapłacono', 'Paid')}: {money(v['paid'])} {esc(v['currency'])} · {bi('Pozostało do zapłaty', 'Outstanding')}: {money(v['outstanding'])} {esc(v['currency'])}</div>""")
    words = v.get("amount_due_words")
    if words:
        rows.append(f"""<div class="words"><span class="label">{bi('Słownie', 'In words')}:</span> {esc(words['pl'])}<span class="en"> / {esc(words['en'])}</span></div>""")
    return "\n".join(rows)


def signatures(v):
    if not v.get("issuer"):
        return ""
    return f"""<div class="signatures">
  <div class="signature"><div class="who"></div><div class="line">{bi('podpis osoby upoważnionej do odebrania dokumentu', 'signature of the person authorised to receive the invoice')}</div></div>
  <div class="signature"><div class="who">{esc(v['issuer'])}</div><div class="line">{bi('podpis osoby upoważnionej do wystawienia dokumentu', 'signature of the person authorised to issue the invoice')}</div></div>
</div>"""


def payment(p, currency, total):
    rows = [
        (bi("Forma płatności", "Payment method"), "przelew / bank transfer" if p["method"] == "transfer" else esc(p["method"])),
        (bi("Termin płatności", "Due date"), date(p["due_date"])),
        (bi("Numer rachunku", "Bank account"), f"<span class='account'>{esc(p['bank_account'])}</span>"),
    ]
    if p.get("swift"):
        rows.append(("SWIFT / BIC", esc(p["swift"])))
    if p.get("bank_name"):
        rows.append(("Bank", esc(p["bank_name"])))
    rows.append((bi("Do zapłaty", "Amount due"), f"<strong>{money(total)} {esc(currency)}</strong>"))
    body = "".join(f"<tr><th>{k}</th><td>{val}</td></tr>" for k, val in rows)
    return f"<section class='payment'><h3>{bi('Płatność', 'Payment')}</h3><table>{body}</table></section>"


def ksef_block(k):
    if k["status"] == "draft":
        return ("<section class='ksef draft-note'><p>Faktura nie została wysłana do KSeF. To jest podgląd, nie faktura."
                "<span class='en'> / The invoice was not sent to KSeF. This is a preview, not an invoice.</span></p></section>")
    qr = k["qr"]
    pending = ""
    if k["status"] == "pending":
        pending = ("<p class='warning'>KSeF jeszcze nie nadał numeru tej fakturze."
                   "<span class='en'> / KSeF has not assigned a number to this invoice yet.</span></p>")
    return f"""<section class="ksef">
  <div class="qr">{qr['svg']}<div class="label">{esc(qr['label'])}</div></div>
  <div class="verify">
    <h3>{bi('Sprawdź, czy faktura jest w KSeF', 'Check that the invoice is in KSeF')}</h3>
    <p>{bi('Zeskanuj kod lub otwórz link', 'Scan the code or open the link')}:</p>
    <p class="url"><a href="{esc(qr['url'])}">{esc(qr['url'])}</a></p>
    {pending}
  </div>
</section>"""


CSS = """
@page { size: A4; margin: 14mm; }
* { box-sizing: border-box; }
body { font-family: "Helvetica Neue", Arial, sans-serif; font-size: 9pt; color: #222; margin: 0; position: relative; }
.en { color: #777; }
header { display: flex; justify-content: space-between; align-items: flex-start; border-bottom: 0.5pt solid #bbb; padding-bottom: 4mm; }
h1 { font-size: 18pt; font-weight: normal; margin: 0; }
h1 .number { font-weight: bold; }
h3 { font-size: 9pt; margin: 0 0 1.5mm; text-transform: none; }
.meta { text-align: right; }
.meta div { margin-bottom: 0.8mm; }
.label { color: #777; }
.parties { display: flex; gap: 10mm; margin: 5mm 0; }
.party { flex: 1; }
.party .name { font-weight: bold; font-size: 10pt; margin-bottom: 1mm; }
.party .tax { margin-top: 1.5mm; }
.details { display: flex; gap: 10mm; margin-bottom: 5mm; }
.details div { flex: 1; }
table.items { border-collapse: collapse; width: 100%; margin-bottom: 4mm; }
table.items th, table.items td { border: 0.5pt solid #bbb; padding: 1.5mm; vertical-align: top; }
table.items thead th { background: #f4f5f7; font-weight: normal; text-align: left; }
table.items td.num, table.items td.rate, table.items td.lp { text-align: right; white-space: nowrap; }
table.items td.rate { text-align: center; }
table.items tfoot th { text-align: right; font-weight: normal; }
table.items tfoot td { font-weight: bold; }
.due { text-align: right; font-size: 12pt; margin: 2mm 0 1mm; }
.paid { text-align: right; margin-bottom: 1mm; }
.words { margin: 2mm 0 5mm; }
table.items tfoot tr.rate td, table.items tfoot tr.rate th { font-weight: normal; }
.signatures { display: flex; gap: 14mm; margin-top: 10mm; }
.signature { flex: 1; text-align: center; }
.signature .who { height: 8mm; font-weight: bold; }
.signature .line { border-top: 0.5pt solid #222; padding-top: 1mm; font-size: 7pt; color: #777; }
.notes { margin-bottom: 5mm; }
.notes ul { margin: 0; padding-left: 4mm; }
.payment table th { text-align: left; font-weight: normal; padding: 0.8mm 6mm 0.8mm 0; }
.payment .account { font-family: Menlo, Consolas, monospace; }
.ksef { display: flex; gap: 6mm; align-items: flex-start; margin-top: 8mm; border-top: 0.5pt solid #bbb; padding-top: 4mm; }
.ksef .qr { width: 36mm; text-align: center; }
.ksef .qr svg { width: 36mm; height: 36mm; display: block; }
.ksef .qr .label { font-size: 6.5pt; margin-top: 1mm; word-break: break-all; }
.ksef .url { font-size: 7.5pt; word-break: break-all; }
.ksef .url a { color: #225; }
.warning { color: #a00; font-weight: bold; }
.draft-note p { color: #a00; font-weight: bold; }
.watermark { position: fixed; top: 40%; left: 0; right: 0; text-align: center; font-size: 60pt; color: rgba(200, 0, 0, 0.12);
             transform: rotate(-30deg); pointer-events: none; }
footer { margin-top: 6mm; color: #aaa; font-size: 7pt; }
"""


def render(v):
    if v.get("schema") != "invoice-view/v1":
        fail(f"expected invoice-view/v1, got {v.get('schema')!r}")
    if v.get("correction"):
        fail("this is a correction invoice, which this script does not lay out; print it with aga invoice print")
    k = v["ksef"]
    draft = k["status"] == "draft"
    ksef_line = ""
    if k.get("number"):
        ksef_line = f"<div><span class='label'>{bi('Numer KSeF', 'KSeF number')}:</span> {esc(k['number'])}</div>"
    meta = f"""<div class="meta">
  <div><span class="label">{bi('Data wystawienia', 'Issue date')}:</span> {date(v['issue_date'])}</div>
  {ksef_line}
</div>"""
    period = v["service_period"]
    notes = "".join(f"<li>{esc(n)}</li>" for n in v["notes"])
    watermark = "<div class='watermark'>PROJEKT / DRAFT</div>" if draft else ""
    title = f"{'PROJEKT ' if draft else ''}Faktura {v['number']}"
    return f"""<!doctype html>
<html lang="pl"><head><meta charset="utf-8"><title>{esc(title)}</title><style>{CSS}</style></head>
<body>
{watermark}
<header>
  <h1>{bi('Faktura', 'Invoice')} <span class="number">{esc(v['number'])}</span></h1>
  {meta}
</header>
<div class="parties">
  {party(bi('Sprzedawca', 'Seller'), v['seller'], bi('NIP UE', 'EU VAT ID'))}
  {party(bi('Nabywca', 'Buyer'), v['buyer'], bi('Numer VAT-UE', 'EU VAT ID'))}
</div>
<div class="details">
  <div><span class="label">{bi('Okres świadczenia usług', 'Service period')}:</span> {date(period['from'])} – {date(period['to'])}</div>
  <div><span class="label">{bi('Waluta', 'Currency')}:</span> {esc(v['currency'])}</div>
</div>
{items_table(v)}
{due_block(v)}
<section class="notes"><h3>{bi('Adnotacje', 'Notes')}</h3><ul>{notes}</ul></section>
{payment(v['payment'], v['currency'], v['amount_due'])}
{ksef_block(k)}
{signatures(v)}
<footer>aga · {esc(v['source']['file'])} · SHA-256 {esc(v['source']['sha256'][:16])}…</footer>
</body></html>
"""


def main():
    # json and html are utf-8 whatever the console's code page (windows uses
    # cp1252 when input or output is piped or redirected)
    sys.stdin.reconfigure(encoding="utf-8")
    sys.stdout.reconfigure(encoding="utf-8")
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("view", help="invoice-view/v1 json file, or - for stdin")
    ap.add_argument("-o", "--output", help="html file to write (default: stdout)")
    args = ap.parse_args()
    try:
        data = sys.stdin.read() if args.view == "-" else open(args.view, encoding="utf-8").read()
        view = json.loads(data)
    except (OSError, json.JSONDecodeError) as e:
        fail(str(e))
    out = render(view)
    if args.output:
        with open(args.output, "w", encoding="utf-8") as f:
            f.write(out)
    else:
        sys.stdout.write(out)


if __name__ == "__main__":
    main()
