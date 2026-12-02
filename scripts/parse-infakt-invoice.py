#!/usr/bin/env python3
"""parse a sale invoice pdf issued in inFakt (the "Nr KSeF ... Seller: / Buyer:"
layout, english or polish/english) into sale-invoice/v1 json, for
`aga books import`

    pip install pypdf
    scripts/parse-infakt-invoice.py invoice.pdf > fv.json
    aga books import fv.json

only facts printed on the invoice go into the json. the service period is
printed as "Continuous service start / end". the unit column is usually empty:
then the unit is --unit. the KSeF number goes to stderr, for --ksef-number
"""
import argparse
import hashlib
import json
import os
import re
import sys
import unicodedata
from decimal import Decimal

try:
    from pypdf import PdfReader
except ImportError:
    sys.exit("parse-infakt-invoice: pypdf is required (pip install pypdf)")

DATE = r"\d{4}-\d{2}-\d{2}"
MONEY = r"-?\d{1,3}(?: \d{3})*,\d{2}"
# "np./na." (polish/english) or "n/a" (english): not subject to polish vat
NO_VAT = re.compile(r"(?i)^(np\.?(/na\.?)?|n/a)$")


def fail(msg):
    sys.exit(f"parse-infakt-invoice: {msg}")


def read_text(path):
    # nfkc undoes ligatures ("ﬂoor") and nbsp; inFakt also prints
    # non-breaking hyphens in postcodes
    text = unicodedata.normalize("NFKC", PdfReader(path).pages[0].extract_text())
    text = text.replace("‐", "-").replace("‑", "-")
    return "\n".join(re.sub(r"\s+", " ", l).strip() for l in text.splitlines())


def money(s):
    return str(Decimal(s.replace(" ", "").replace(",", ".")).quantize(Decimal("0.01")))


def find(pattern, text, what):
    m = re.search(pattern, text)
    if not m:
        fail(f"{what} not found")
    return m


def labelled_date(label, text):
    """inFakt prints the date on the line above its label"""
    return find(rf"({DATE})\n(?:[^\n]*/)?{label}\b", text, label.lower()).group(1)


def block(start, end, text, what):
    """lines from the one with the start label up to the one with the end label"""
    return find(rf"(?ms)^[^\n]*\b{start}:\s*(.*?)\n[^\n]*\b{end}:", text, what).group(1)


def party(start, end, text, what):
    """name, address (wrapped lines joined) and VAT code of a Seller/Buyer block"""
    body = block(start, end, text, what)
    name = body.split("\n", 1)[0].strip()
    addr = find(r"(?s)Address:\s*(.*?)\n[^\n]*VAT Code:", body, f"{what} address").group(1)
    vat = find(r"VAT Code:\s*(\S+)", body, f"{what} VAT code").group(1)
    return name, " ".join(addr.split()), vat


def parse_items(text, unit):
    """a row starts with its number and the name, the name may wrap, and the
    row ends with the numbers line: qty [unit] net price, net total, vat
    rate, vat amount, gross total"""
    lines = text.splitlines()
    start = next((i for i, l in enumerate(lines) if re.match(r"(Lp\./ )?No\.? Na", l)), None)
    if start is None:
        fail("item table not found")
    end = next((i for i, l in enumerate(lines) if i > start and re.match(r"(Razem/)?Total:", l)), None)
    if end is None:
        fail("item table end (Total row) not found")
    numbers = re.compile(
        rf"^(\d+(?:,\d+)?) (?:([^\d\s]\S*) )?({MONEY}) ({MONEY}) (\S+) ({MONEY}) ({MONEY})$"
    )
    items, name = [], None
    for l in lines[start + 1 : end]:
        m = numbers.match(l)
        if m:
            if name is None:
                fail("item numbers without a name")
            qty, printed_unit, price, net, rate, vat, _ = m.groups()
            if not NO_VAT.match(rate) or Decimal(money(vat)) != 0:
                fail(f"item {name!r} has vat rate {rate}: this script reads invoices to EU businesses, "
                     "under reverse charge; a Polish invoice in KSeF is booked from its XML "
                     "(aga invoice fetch, aga invoice book), and one outside KSeF is written "
                     "by hand as the sale-invoice/v1 fields docs/BOOKS.md lists")
            qty = qty.replace(",", ".")
            if (Decimal(qty) * Decimal(money(price))).quantize(Decimal("0.01")) != Decimal(money(net)):
                fail(f"item {name!r}: {qty} x {money(price)} is not {money(net)}")
            items.append({"name": name, "quantity": qty, "unit": printed_unit or unit, "net_price": money(price)})
            name = None
        elif name is None:
            row = re.match(r"^\d+ (.+)$", l)
            if row:
                name = row.group(1)
        else:
            name += " " + l
    if name is not None:
        fail(f"item {name!r} has no numbers line")
    if not items:
        fail("no item rows recognised")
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
    ap.add_argument("--unit", default="service", help="item unit when none is printed (default: service)")
    args = ap.parse_args()

    with open(args.pdf, "rb") as f:
        sha = hashlib.sha256(f.read()).hexdigest()

    text = read_text(args.pdf)
    if "inFakt" not in text:
        fail("not an inFakt invoice (for the \"Invoice No.\" layout use parse-invoice.py)")

    number = find(r"(?m)^(?:Nr/)?No\.? (\d\S*)$", text, "invoice number").group(1)
    issue = labelled_date("Date of issue", text)
    period_from = labelled_date("Continuous service start", text)
    period_to = labelled_date("Continuous service end", text)
    due = find(rf"Due date:\s*({DATE})", text, "due date").group(1)
    currency = find(rf"Total due:\s*{MONEY} ([A-Z]{{3}})", text, "currency").group(1)
    net_total = money(find(rf"(?m)^(?:Razem/)?Total:\s*({MONEY})", text, "net total").group(1))

    seller_name, seller_addr, nip = party("Seller", "Buyer", text, "seller")
    buyer_name, buyer_addr, buyer_vat = party("Buyer", "Method of payment", text, "buyer")
    if not re.fullmatch(r"\d{10}", nip):
        fail(f"seller VAT code {nip} is not a NIP")
    if not re.fullmatch(r"[A-Z]{2}[A-Z0-9]+", buyer_vat):
        fail(f"buyer VAT code {buyer_vat} is not an EU VAT ID")
    check_np_ii(currency, buyer_vat[:2])

    payment = {"due_date": due}
    iban = re.search(r"Account no:\s*(PL[\d\s]+)", text)
    if iban:
        payment["bank_account"] = re.sub(r"\s", "", iban.group(1))
        if not re.fullmatch(r"PL\d{26}", payment["bank_account"]):
            fail(f"bank account {payment['bank_account']} is not a polish IBAN")

    out = {
        "schema": "sale-invoice/v1",
        "number": number,
        "issue_date": issue,
        "service_period": {"from": period_from, "to": period_to},
        "currency": currency,
        "seller": {"name": seller_name, "nip": nip, "address": seller_addr},
        "buyer": {"name": buyer_name, "country": buyer_vat[:2], "vat_id": buyer_vat, "address": buyer_addr},
        "items": parse_items(text, args.unit),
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
    # the schema has no place for it: aga takes it as an import flag
    ksef = re.search(r"Nr KSeF:\s*(\S+)", text)
    if ksef:
        print(f"parse-infakt-invoice: import with --ksef-number {ksef.group(1)}", file=sys.stderr)


if __name__ == "__main__":
    main()
