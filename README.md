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

## Check invoices

```sh
eir check invoice.xml
eir check invoices/            # every XML and PDF in the folder
eir check --lang de invoice.pdf
eir check --rules-at 2027-03-01 invoice.xml   # with the rules in force on that day
```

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
eir convert invoice.json                 # writes invoice.xml
eir convert invoice.json -o out.xml
cat invoice.json | eir convert - > out.xml
```

The [API docs](https://einvoicerules.com/docs#fields) list all JSON fields. [example.json](example.json) is a complete example, and [example-ksef.json](example-ksef.json) one for Poland (`"format": "ksef"`).

## Read an invoice

```sh
eir read invoice.xml                     # the invoice data as JSON
eir read invoice.xml -o invoice.pdf      # a readable PDF page with the XML attached
eir read invoice.xml --json              # also the totals in the file and what has no place in the JSON
```

It reads XRechnung, Peppol and other EN 16931 files (UBL or CII), ZUGFeRD / Factur-X PDFs and Polish KSeF FA(3) files. The amounts are the ones written in the file. The file is not checked here; use `eir check` for that.

## Turn an invoice into another format

```sh
eir convert xrechnung.xml --to zugferd   # writes xrechnung.pdf
eir convert invoice.xml --to peppol      # writes invoice.peppol.xml
```

The file is read, written in the new format (`xrechnung`, `peppol`, `zugferd` or `ksef`) and checked against that format's rules. Totals are calculated again, and data outside the [JSON fields](https://einvoicerules.com/docs#fields) is not carried over; `--json` shows both under `source`. This counts as a created document.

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
