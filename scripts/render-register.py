#!/usr/bin/env python3
"""render the register/v1 export (`aga books register --json`) as a
printable html ewidencja przychodów: one a4 landscape page per month, the
columns of the official layout (lp, dates, KSeF number, document, buyer tax id,
one column per ryczałt rate, total, notes), the month's totals and its PPE

    aga books register 2026 --json | scripts/render-register.py - > ewidencja-2026.html
    aga books register 2026-09 --json --entry-date revenue > 09.json
    scripts/render-register.py 09.json -o 2026-09.html

open the html in a browser and print it to pdf. only the standard library is
used
"""
import argparse
import html
import json
import sys
from decimal import Decimal

# the ryczałt rates of art. 12 ust. 1, the columns of the printed register
RATES = ["0.17", "0.15", "0.14", "0.125", "0.12", "0.10", "0.085", "0.055", "0.03"]

MONTHS = ["", "Styczeń", "Luty", "Marzec", "Kwiecień", "Maj", "Czerwiec", "Lipiec",
          "Sierpień", "Wrzesień", "Październik", "Listopad", "Grudzień"]

STATUS = {"filed": "złożona", "computed": "wyliczona", "unavailable": "niedostępna"}

ZERO = Decimal("0")


def fail(msg):
    sys.exit(f"render-register: {msg}")


def rate_key(rate):
    # "0.10" and "0.1" are the same rate
    return Decimal(rate).normalize()


def rate_label(rate):
    pct = (Decimal(rate) * 100).normalize()
    return f"{pct:f}".replace(".", ",") + "%"


def money(value, places=2):
    """polish amount: 30 571,54; exact amounts keep their extra decimals"""
    d = Decimal(value)
    exp = -d.as_tuple().exponent if d.as_tuple().exponent < 0 else 0
    text = f"{abs(d):,.{max(places, exp)}f}".replace(",", " ").replace(".", ",")
    return ("-" if d < 0 else "") + text


def esc(value):
    return html.escape(str(value)) if value not in (None, "") else ""


def rate_columns(export):
    """the statutory rates, then any other rate the export uses"""
    keys = [rate_key(r) for r in RATES]
    extra = []
    for m in export["months"]:
        for e in m["entries"]:
            for p in e["by_rate"]:
                k = rate_key(p["rate"])
                if k not in keys and k not in extra:
                    extra.append(k)
    return keys + sorted(extra, reverse=True)


def by_rate(parts, key="amount"):
    out = {}
    for p in parts:
        k = rate_key(p["rate"])
        out[k] = out.get(k, ZERO) + Decimal(p[key])
    return out


def header(export, month):
    year, mon = month["period"].split("-")
    rows = [("Firma", export.get("taxpayer_name")), ("Adres", export.get("taxpayer_address")),
            ("NIP", export.get("taxpayer_nip"))]
    party = "".join(f"<tr><th>{k}</th><td>{esc(v)}</td></tr>" for k, v in rows if v)
    status = "zamknięty" if month["status"] == "closed" else "otwarty"
    if month.get("version"):
        status += f", wersja {month['version']}"
    return f"""<header>
  <div><h1>Ewidencja przychodów</h1><h2>{MONTHS[int(mon)]} {year}</h2><p class="status">miesiąc {status}</p></div>
  <table class="party">{party}</table>
</header>"""


def entries_table(export, month, cols):
    n = len(cols)
    rate_heads = "".join(f"<th class='rate'>{rate_label(str(c))}</th>" for c in cols)
    numbers = "".join(f"<td>{i}</td>" for i in range(1, n + 9))
    head = f"""<thead>
<tr><th rowspan="2">Lp.</th><th rowspan="2">Data wpisu</th><th rowspan="2">Data uzyskania przychodu</th>
<th colspan="2">Oznaczenie dowodu księgowego</th><th rowspan="2">Identyfikator podatkowy kontrahenta</th>
<th colspan="{n}">Przychody objęte ryczałtem od przychodów ewidencjonowanych według stawki</th>
<th rowspan="2">Ogółem przychody</th><th rowspan="2">Uwagi</th></tr>
<tr><th>Nr KSeF</th><th>Nr dowodu księgowego</th>{rate_heads}</tr>
<tr class="numbers">{numbers}</tr>
</thead>"""

    rows = []
    for e in month["entries"]:
        parts = by_rate(e["by_rate"])
        cells = "".join(f"<td class='num'>{money(parts.get(c, ZERO))}</td>" for c in cols)
        rows.append(f"""<tr><td>{e['lp']}</td><td class="date">{esc(e['entry_date'])}</td><td class="date">{esc(e['revenue_date'])}</td>
<td class="ksef">{esc(e.get('ksef_number'))}</td><td>{esc(e['document'])}</td><td>{esc(e.get('buyer_tax_id'))}</td>
{cells}<td class="num total">{money(e['amount'])}</td><td class="notes">{esc(e.get('notes')) or '-'}</td></tr>""")
    if not rows:
        rows.append(f"<tr><td colspan='{n + 8}' class='empty'>brak wpisów w tym miesiącu</td></tr>")

    totals = by_rate(month["totals"]["by_rate"])
    sums = "".join(f"<td class='num'>{money(totals.get(c, ZERO))}</td>" for c in cols)
    blank = "<td></td>" * n
    foot = f"""<tfoot>
<tr><th colspan="6">Suma przychodów w miesiącu</th>{sums}<td class="num total">{money(month['totals']['total'])}</td><td></td></tr>
<tr><th colspan="6">Przychody od początku roku</th>{blank}<td class="num total">{money(month['ytd_total'])}</td><td></td></tr>
</tfoot>"""
    return f"<table class='register'>{head}<tbody>{''.join(rows)}</tbody>{foot}</table>"


def ppe_table(month, cols):
    p = month.get("pit")
    if not p:
        return ""
    status = STATUS.get(p["status"], p["status"])
    title = f"<h3>Zaliczka na zryczałtowany podatek dochodowy (PPE) — {status}, termin {esc(p['due'])}</h3>"
    if p["status"] == "unavailable":
        return title + ("<p class='warning'>Przychód według jednej ze stawek jest ujemny w roku z kilkoma stawkami ryczałtu: "
                        "aga nie oblicza zaliczki, dopóki księgowy nie zdecyduje, jak to rozliczyć.</p>")

    parts = {rate_key(r["rate"]): r for r in p["by_rate"]}
    used = [c for c in cols if c in parts]

    def row(label, field, fmt=money, total=None, always=True):
        values = [Decimal(parts[c][field]) for c in used]
        if not always and all(v == 0 for v in values):
            return ""
        cells = "".join(f"<td class='num'>{fmt(v)}</td>" for v in values)
        tot = total if total is not None else sum(values, ZERO)
        return f"<tr><th>{label}</th>{cells}<td class='num total'>{fmt(tot)}</td></tr>"

    heads = "".join(f"<th class='rate'>{rate_label(str(c))}</th>" for c in used)
    body = "".join([
        row("Struktura przychodów wg stawek", "revenue"),
        row("Odliczenia z poprzednich miesięcy", "carry_in", always=False),
        row("Odliczenia od przychodów (ubezpieczenie społeczne)", "social"),
        row("Odliczenia od przychodów (50% ubezpieczenia zdrowotnego)", "health"),
        row("Podstawa opodatkowania wg stawek", "base"),
        row("Zryczałtowany podatek dochodowy wg stawek", "tax"),
    ])
    due = f"<tr class='due'><th>Należny zryczałtowany podatek dochodowy</th><td colspan='{len(used)}'></td><td class='num total'>{money(p['tax_due'])}</td></tr>"
    paid = []
    if p.get("health_paid") is not None:
        paid.append(f"składka zdrowotna zapłacona w miesiącu: {money(p['health_paid'])}")
    if Decimal(p["carry_out"]) != 0:
        paid.append(f"odliczenia przeniesione na kolejne miesiące: {money(p['carry_out'])}")
    note = f"<p class='note'>{'; '.join(paid)}</p>" if paid else ""
    return f"""{title}<table class="ppe"><thead><tr><th></th>{heads}<th>Ogółem</th></tr></thead>
<tbody>{body}{due}</tbody></table>{note}"""


def page(export, month, cols, first):
    opening = ""
    op = export.get("opening")
    if first and op and (op["last_lp"] or Decimal(op["ytd_revenue"]) != 0):
        opening = (f"<p class='note'>Przed rozpoczęciem ksiąg ({esc(op['start'])}): ostatnia lp {op['last_lp']}, "
                   f"przychód od początku roku {money(op['ytd_revenue'])}.</p>")
    return f"""<section class="page">
{header(export, month)}
{opening}
{entries_table(export, month, cols)}
{ppe_table(month, cols)}
<footer>aga · {esc(export['inputs_hash'][:12])}</footer>
</section>"""


CSS = """
@page { size: A4 landscape; margin: 10mm; }
* { box-sizing: border-box; }
body { font-family: "Helvetica Neue", Arial, sans-serif; font-size: 8pt; color: #222; margin: 0; }
.page { page-break-after: always; break-after: page; padding: 4mm 0; }
.page:last-child { page-break-after: auto; break-after: auto; }
header { display: flex; justify-content: space-between; align-items: flex-start; margin-bottom: 4mm; }
h1 { font-size: 15pt; font-weight: normal; margin: 0; }
h2 { font-size: 18pt; margin: 1mm 0 0; }
h3 { font-size: 9pt; margin: 5mm 0 2mm; }
.status { color: #777; margin: 1mm 0 0; }
.party th { text-align: right; color: #888; font-weight: normal; padding-right: 2mm; }
table.register, table.ppe { border-collapse: collapse; width: 100%; }
table.register th, table.register td, table.ppe td, table.ppe th { border: 0.5pt solid #bbb; padding: 1mm; }
table.register thead th { background: #f4f5f7; font-weight: normal; text-align: center; }
table.register .numbers td { text-align: center; color: #999; font-size: 7pt; }
table.register td { text-align: center; }
td.num, td.date { text-align: right; white-space: nowrap; }
td.date { text-align: center; }
td.total { font-weight: bold; }
td.ksef { font-size: 7pt; }
td.notes { text-align: left; }
td.empty { color: #888; }
tfoot th { text-align: right; font-weight: normal; }
table.ppe { width: auto; margin-left: auto; }
table.ppe th { text-align: right; font-weight: normal; }
table.ppe thead th { text-align: center; background: #f4f5f7; }
table.ppe tr.due th, table.ppe tr.due td { font-weight: bold; }
.note { color: #555; }
.warning { color: #a00; font-weight: bold; }
footer { margin-top: 4mm; color: #aaa; font-size: 7pt; }
"""


def render(export):
    if export.get("schema") != "register/v1":
        fail(f"expected register/v1, got {export.get('schema')!r}")
    if not export["months"]:
        fail("the export has no months")
    cols = rate_columns(export)
    title = f"Ewidencja przychodów {export.get('period') or export['year']}"
    pages = "\n".join(page(export, m, cols, i == 0) for i, m in enumerate(export["months"]))
    return f"""<!doctype html>
<html lang="pl"><head><meta charset="utf-8"><title>{esc(title)}</title><style>{CSS}</style></head>
<body>
{pages}
</body></html>
"""


def main():
    # json and html are utf-8 whatever the console's code page (windows uses
    # cp1252 when input or output is piped or redirected)
    sys.stdin.reconfigure(encoding="utf-8")
    sys.stdout.reconfigure(encoding="utf-8")
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("export", help="register/v1 json file, or - for stdin")
    ap.add_argument("-o", "--output", help="html file to write (default: stdout)")
    args = ap.parse_args()
    try:
        data = sys.stdin.read() if args.export == "-" else open(args.export, encoding="utf-8").read()
        export = json.loads(data)
    except (OSError, json.JSONDecodeError) as e:
        fail(str(e))
    out = render(export)
    if args.output:
        with open(args.output, "w", encoding="utf-8") as f:
            f.write(out)
    else:
        sys.stdout.write(out)


if __name__ == "__main__":
    main()
