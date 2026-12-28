# eir

Check and create e-invoices from the command line. One small program for Linux, macOS and Windows, nothing else to install.

- **Checks** XRechnung, ZUGFeRD, Factur-X, Peppol BIS and other EN 16931 invoices, and Polish KSeF FA(3) files, as XML or PDF, against the official rules.
- **Explains** every error with its rule ID and how to fix it, in English, German, French or Polish. Rules that are not translated yet come in English.
- **Creates** XRechnung and Peppol BIS invoices, ZUGFeRD / Factur-X PDFs and Polish KSeF FA(3) files from plain JSON.

## Install

Linux and macOS:

```sh
curl -fsSL https://einvoicerules.com/install.sh | sh
```

Windows (PowerShell):

```powershell
irm https://einvoicerules.com/install.ps1 | iex
```

With Go: `go install github.com/orhib/einvoicerules-cli/cmd/eir@latest`. Or download a file from the [releases](https://github.com/orhib/einvoicerules-cli/releases). Run the same command again to update.

## Validate invoices

```sh
eir validate invoice.xml
eir validate invoices/            # every XML and PDF in the folder
eir validate --lang de invoice.pdf
eir validate --rules-at 2027-03-01 invoice.xml   # with the rules in force on that day
eir validate invoice.json         # invoice JSON, tested before you create from it
```

The command was called `check` up to v1.3; that name still works.

```
✗ invoice.xml: 1 error  EN 16931 (European standard), XRechnung 3.0 (Germany)

    BR-DE-15  Buyer reference (Leitweg-ID) is missing
      Fix: Add a non-empty cbc:BuyerReference (UBL) or
      ram:ApplicableHeaderTradeAgreement/ram:BuyerReference (CII), usually containing the
      Leitweg-ID the buyer gave you.
      https://einvoicerules.com/rules/BR-DE-15
```

## Create an invoice

```sh
eir create invoice.json                  # writes invoice.xml
eir create invoice.json -o out.xml
cat invoice.json | eir create - > out.xml
```

The [API docs](https://einvoicerules.com/docs#fields) list all JSON fields. [example.json](example.json) is a complete example, and [example-ksef.json](example-ksef.json) one for Poland (`"format": "ksef"`).

## Read an invoice

```sh
eir read invoice.xml                     # the invoice data as JSON
eir read invoice.xml --json              # also the totals in the file and what has no place in the JSON
```

It reads XRechnung, Peppol and other EN 16931 files (UBL or CII), ZUGFeRD / Factur-X PDFs and Polish KSeF FA(3) files. The amounts are the ones written in the file. The file is not checked here; use `eir validate` for that.

### A PDF without XML, a scan or photos

With an API key, `read` also takes an invoice that is only pages. A language model reads them into the same JSON.

```sh
eir read invoice.pdf                     # a PDF without XML, up to 5 pages
eir read page1.jpg page2.jpg             # photos of a paper invoice, one per page, up to 5
eir read invoice.pdf --source xml        # never read pages: a file without XML is refused
```

A page is a reading, not exact data, so `eir` says how far to trust it: *checked* when the lines add up to the printed totals and two independent readings agree, otherwise which fields to compare with the original. `--json` shows the details under `page`. These reads have their own monthly limit, and you can switch them off for your account at [einvoicerules.com/account](https://einvoicerules.com/account).

## Render an invoice as PDF

```sh
eir render invoice.xml                   # writes invoice.pdf: a readable page with the XML attached
eir render invoice.xml -o page.pdf
```

The page shows the invoice as it is in the file; nothing is checked or rewritten. It is a copy for reading and filing, not a ZUGFeRD file. (`eir read invoice.xml -o invoice.pdf` still does the same.)

## Turn an invoice into another format

```sh
eir convert xrechnung.xml --to zugferd   # writes xrechnung.pdf
eir convert invoice.xml --to peppol      # writes invoice.peppol.xml
eir convert invoice.xml --to xrechnung --syntax cii
eir convert invoice.pdf --to xrechnung   # from a PDF without XML, with an API key
```

The file is read, written in the new format (`xrechnung`, `peppol`, `zugferd`, `ksef`, `nlcius`, `hr-cius`, `ubl` or `cii`) and checked against that format's rules. Totals are calculated again, and data outside the [JSON fields](https://einvoicerules.com/docs#fields) is not carried over; `--json` shows both under `read`. This counts as a created document.

## Countries, formats and codes

These commands read the data API and need an API key; a free one is enough. Each has the name of the API collection it reads.

```sh
eir countries                     # the countries we follow, with their next deadline
eir countries de                  # everything on one country, with sources
eir deadlines                     # upcoming deadlines of all countries
eir deadlines de --next           # the next one for Germany
eir changes --since 2026-12-01    # what changed in the country data
eir formats                       # the formats and what the API does with each
eir rulesets                      # rule sets, the release in force and the ones to come
eir codes units --search hour     # codes of one list
eir identifiers check iban "DE75 5121 0800 1245 1261 99"
```

Add `--json` to any of them for the API's answer as it is. `eir identifiers check` exits with 1 when the number is not well formed.

## API key

Without a key you can make a few calls a day to try it. A [free key](https://einvoicerules.com/account) gives you 50 created invoices and 1,000 checks a month.

```sh
eir login     # saves the key in your user folder
eir usage     # documents left this month
```

On servers and in CI, set the environment variable `EIR_KEY` instead.

## In scripts

`--json` prints the full answer. The exit code is 0 when there are no errors, 1 when an invoice has errors, and 2 when something could not be checked. With `--strict`, warnings count as errors.

For GitHub there is a ready-made [Action](https://github.com/marketplace/actions/einvoicerules-e-invoice-validator).

## Privacy

Files are sent to einvoicerules.com, checked in memory and not stored. The tool doesn't work offline and sends nothing else.

A check finds technical errors in the file. It is not legal or tax advice.

## Licence

MIT
