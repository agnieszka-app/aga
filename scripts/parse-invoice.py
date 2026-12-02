#!/usr/bin/env python3
"""parse a sale invoice pdf (the "Invoice No. ... Seller / Buyer" layout) into
sale-invoice/v1 json, for `aga books import`

    pip install pypdf
    scripts/parse-invoice.py invoice.pdf > fv.json
    aga books import fv.json

only facts printed on the invoice go into the json. the service period is not
printed as such: it is read from a note like "Payment for December 2025", or
given with --period YYYY-MM. the unit is not printed either (--unit)
"""
import argparse
import calendar
import hashlib
import json
import os
import re
import sys
from datetime import date
from decimal import Decimal

try:
    from pypdf import PdfReader
except ImportError:
    sys.exit("parse-invoice: pypdf is required (pip install pypdf)")

MONTHS = {m.lower(): i for i, m in enumerate(calendar.month_name) if m}


def fail(msg):
    sys.exit(f"parse-invoice: {msg}")


def read_fragments(path):
    """text fragments of the first page as (x, y, text)"""
    frags = []

    def visit(text, cm, tm, font_dict, font_size):
        if text.strip():
            frags.append((tm[4], tm[5], text))

    PdfReader(path).pages[0].extract_text(visitor_text=visit)
    return frags


def group_lines(frags):
    """fragments with close y form one line, sorted left to right"""
    lines = []
    for x, y, t in sorted(frags, key=lambda f: (-f[1], f[0])):
        if lines and abs(lines[-1][0] - y) < 2:
            lines[-1][1].append((x, t))
        else:
            lines.append([y, [(x, t)]])
    return [(y, sorted(parts)) for y, parts in lines]


def line_text(parts):
    return re.sub(r"\s+", " ", " ".join(t for _, t in parts)).strip()


def columns(lines):
    """seller (left) and buyer (right) text lines, split at the Buyer header"""
    split = header_y = None
    for y, parts in lines:
        for x, t in parts:
            if t.strip() == "Buyer":
                split, header_y = x - 1, y
    if split is None:
        fail("no Seller/Buyer header found")
    left, right = [], []
    for y, parts in lines:
        if y >= header_y - 1:
            continue
        if "No." in line_text(parts) and "Item" in line_text(parts):
            break
        l = line_text([p for p in parts if p[0] < split])
        r = line_text([p for p in parts if p[0] >= split])
        if l:
            left.append(l)
        if r:
            right.append(r)
    return left, right


def money(s):
    return str(Decimal(s.replace(" ", "").replace("\xa0", "")).quantize(Decimal("0.01")))


def parse_date(s):
    d, m, y = s.split(".")
    return date(int(y), int(m), int(d)).isoformat()


def find(pattern, text, what):
    m = re.search(pattern, text)
    if not m:
        fail(f"{what} not found")
    return m


def service_period(notes, override):
    if override:
        y, m = map(int, override.split("-"))
    else:
        m = re.search(r"(?i)for\s+([A-Za-z]+)\s+(\d{4})", notes)
        if not m or m.group(1).lower() not in MONTHS:
            fail("service period not found in the notes; pass --period YYYY-MM")
        y, m = int(m.group(2)), MONTHS[m.group(1).lower()]
    last = calendar.monthrange(y, m)[1]
    return {"from": date(y, m, 1).isoformat(), "to": date(y, m, last).isoformat()}


def parse_items(lines, unit):
    """item rows by column position: the line with the row number at the far
    left holds qty and unit price; name lines (which may wrap above or below
    it) go to the nearest row"""
    texts = [line_text(p) for _, p in lines]
    start = next((i for i, t in enumerate(texts) if t.startswith("No.") and "Item" in t), None)
    if start is None:
        fail("item table not found")
    end = next((i for i, t in enumerate(texts) if i > start and t.startswith("Tax rate")), None)
    if end is None:
        fail("item table end (Tax rate row) not found")
    body = lines[start + 1 : end]

    def col(parts, lo, hi):
        return line_text([q for q in parts if lo <= q[0] < hi])

    rows = [(y, p) for y, p in body if any(x < 45 and t.strip().isdigit() for x, t in p)]
    if not rows:
        fail("no item rows recognised")
    names = [[] for _ in rows]
    for y, p in body:
        name = col(p, 45, 255)
        if name:
            nearest = min(range(len(rows)), key=lambda i: abs(rows[i][0] - y))
            names[nearest].append((-y, name))
    items = []
    for (y, p), wrapped in zip(rows, names):
        name = " ".join(n for _, n in sorted(wrapped))
        qty, price = col(p, 255, 285), col(p, 285, 360)
        if not name or not qty or not price:
            fail("item row is incomplete")
        items.append({"name": name, "quantity": qty, "unit": unit, "net_price": money(price)})
    return items



# the member states aga books np II to: the EU without Poland and Greece
EU_BUYER_COUNTRIES = {"AT", "BE", "BG", "CY", "CZ", "DE", "DK", "EE", "ES", "FI", "FR", "HR", "HU", "IE",
                      "IT", "LT", "LU", "LV", "MT", "NL", "PT", "RO", "SE", "SI", "SK"}

XML_ROUTE = ("an invoice in KSeF is booked from its XML (aga invoice fetch, aga invoice book), "
             "and one outside KSeF is written by hand as the sale-invoice/v1 fields docs/BOOKS.md lists")


def check_np_ii(currency, country):
    """Refuse what this script does not read: an invoice in another currency
    than EUR, or one to a buyer outside the EU (np I)"""
    if currency != "EUR":
        fail(f"the invoice is in {currency}: this script reads invoices to EU businesses in EUR; {XML_ROUTE}")
    if country not in EU_BUYER_COUNTRIES:
        fail(f"the buyer's country is {country}: this script reads invoices to EU businesses (np II), "
             f"not np I to a buyer outside the EU; {XML_ROUTE}")


def main():
    # json and html are utf-8 whatever the console's code page (windows uses
    # cp1252 when the output is piped or redirected)
    sys.stdout.reconfigure(encoding="utf-8")
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("pdf")
    ap.add_argument("--period", help="service period month, YYYY-MM (default: from the notes)")
    ap.add_argument("--unit", default="service", help="item unit (default: service)")
    args = ap.parse_args()

    with open(args.pdf, "rb") as f:
        sha = hashlib.sha256(f.read()).hexdigest()

    lines = group_lines(read_fragments(args.pdf))
    all_text = "\n".join(line_text(p) for _, p in lines)

    number = find(r"Invoice No\.\s*(\S+)", all_text, "invoice number").group(1)
    issue = parse_date(find(r"Issue date:\s*(\d\d\.\d\d\.\d{4})", all_text, "issue date").group(1))
    due = parse_date(find(r"Due date:\s*(\d\d\.\d\d\.\d{4})", all_text, "due date").group(1))
    notes = find(r"Notes:\s*(.*)", all_text, "notes").group(1)
    currency = find(r"Total net price\s+([A-Z]{3})", all_text, "currency").group(1)
    net_total = money(find(r"Total net price\s+[A-Z]{3}\s+(-?\d[\d ]*\.\d{2})", all_text, "net total").group(1))
    if not re.search(r"(?i)reverse charge", all_text):
        fail("no reverse charge statement: this script reads invoices to EU businesses, "
             "under reverse charge; a Polish invoice in KSeF is booked from its XML "
             "(aga invoice fetch, aga invoice book), and one outside KSeF is written "
             "by hand as the sale-invoice/v1 fields docs/BOOKS.md lists")

    left, right = columns(lines)
    seller_text, buyer_text = "\n".join(left), "\n".join(right)
    seller_name = re.sub(r"^Individual Entrepreneur\s+", "", left[0])
    nip = find(r"Tax ID\s+(\d{10})", seller_text, "seller NIP").group(1)
    iban = re.search(r"\b(PL\d{26})\b", seller_text)
    seller_addr = left[1] if len(left) > 1 else ""

    buyer_vat = find(r"VAT ID\s+([A-Z]{2}[A-Z0-9]+)", buyer_text, "buyer VAT ID").group(1)
    check_np_ii(currency, buyer_vat[:2])
    buyer = {
        "name": right[0],
        "country": buyer_vat[:2],
        "vat_id": buyer_vat,
        "address": right[1] if len(right) > 1 else "",
    }

    payment = {"due_date": due}
    if iban:
        payment["bank_account"] = iban.group(1)

    out = {
        "schema": "sale-invoice/v1",
        "number": number,
        "issue_date": issue,
        "service_period": service_period(notes, args.period),
        "currency": currency,
        "seller": {"name": seller_name, "nip": nip, "address": seller_addr},
        "buyer": {k: v for k, v in buyer.items() if v},
        "items": parse_items(lines, args.unit),
        "net_total": net_total,
        "vat_treatment": "reverse_charge",
        "payment": payment,
        "source": {"file": os.path.basename(args.pdf), "sha256": sha},
    }
    total = sum((Decimal(i["quantity"]) * Decimal(i["net_price"])).quantize(Decimal("0.01")) for i in out["items"])
    if total != Decimal(net_total):
        fail(f"items sum to {total}, the invoice says net total {net_total}")
    json.dump(out, sys.stdout, indent=2, ensure_ascii=False)
    print()


if __name__ == "__main__":
    main()
