// eir validates and creates e-invoices from the command line with the einvoicerules.com API.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/term"
)

var version = "dev"

// Exit codes.
const (
	exitOK      = 0
	exitInvalid = 1 // an invoice has errors
	exitFailed  = 2 // something could not be checked, or the command was wrong
)

const usage = `eir validates, reads and creates e-invoices: XRechnung, ZUGFeRD, Factur-X, Peppol BIS, EN 16931 and KSeF FA(3).
The commands have the names of the API they call.

Usage: eir <command> [options]

Invoices:
  eir validate <file or folder>...     validate e-invoices (XML or PDF)
  eir read <invoice.xml or .pdf>       print the invoice data as JSON. With an API key also from a PDF without XML,
                                       a scan or photos of the pages: eir read page1.jpg page2.jpg
  eir create <invoice.json>            create an e-invoice from JSON; the format is named in the JSON
  eir render <invoice.xml>             save the e-invoice as a PDF a person can read, with the XML attached
  eir rule <rule ID>                   explain a rule, such as BR-DE-15

A file into another format is two steps: eir read invoice.xml | eir create - --format zugferd -o invoice.pdf

Processes (saved lists of steps that run with one call; these need an API key):
  eir process list                     your saved processes
  eir process show <name>              one process as JSON
  eir process save <process.json>      save a process, or replace the one with that name
  eir process delete <name>            remove a process
  eir process run <name> <file>...     run it on a file, or on invoice JSON if it starts with create

Countries, formats and codes (these need an API key; a free one is enough):
  eir countries [code]                 the countries we follow, or everything on one: eir countries de
  eir deadlines [code]                 upcoming deadlines, of all countries or of one
  eir changes [code]                   what changed in the country data
  eir formats [code]                   the e-invoice formats and what the API does with each
  eir rulesets [code]                  the rule sets, the release in force and the releases to come
  eir codes [list]                     the code lists, or the codes of one: eir codes units --search hour
  eir identifiers check <type> <value> test an IBAN, VAT ID, Leitweg-ID or other number: is it well formed?

Account:
  eir login                            save your API key on this computer
  eir logout                           remove the saved API key
  eir usage                            show how many documents you have left
  eir version

Options:
  --lang <code>     language of the explanations: en, de, fr or pl (default: your system language,
                    else English)
  --json            print the API's answer as JSON
  --strict          validate: treat warnings as errors
  --rules-at <day>  validate: use the rules in force on that day (YYYY-MM-DD, up to two years ahead)
  --next            deadlines: only the next one
  --from, --to      deadlines: first and last day (YYYY-MM-DD)
  --since <day>     changes: only changes from that day on
  --search <text>   codes: only codes whose code or name contains the text
  --format <f>      create: write this format, whatever the JSON names: xrechnung, peppol, zugferd, ksef,
                    nlcius, hr-cius, ubl or cii
  --syntax <s>      create: ubl or cii, for the formats that have both (xrechnung, nlcius)
  --source <s>      read: auto (default: the XML of the file, else its pages), xml (never the pages)
                    or scan (always the pages). Pages are read by a language model.
  --set <json>      process run: invoice fields for this run, laid over the ones saved in the process
  -o <file>         read, create, render: where to write the file, or - for standard output.
                    process run: the folder to write the files into
  --force           read, create, render, process run: overwrite an existing file

Exit codes: 0 no errors, 1 an invoice has errors or an identifier is not well formed, 2 something could not be done.

Files are sent to einvoicerules.com, processed in memory and not stored. A file without invoice XML is passed on
to a language model to be read, only with an API key and never with --source xml.
Without an API key you can validate a few files a day. Get a free key: https://einvoicerules.com/account
Docs: https://einvoicerules.com/tools
`

type app struct {
	api            *client
	in             io.Reader
	out, err       io.Writer
	colour         bool
	asJSON, strict bool
	force          bool
	output         string
	rulesAt, to    string
	syntax, source string
	format, set    string
	from, since    string
	search         string
	next           bool
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, in io.Reader, out, errOut io.Writer) int {
	a := &app{in: in, out: out, err: errOut, colour: useColour(out)}
	lang := ""
	fs := flag.NewFlagSet("eir", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&lang, "lang", "", "")
	fs.BoolVar(&a.asJSON, "json", false, "")
	fs.BoolVar(&a.strict, "strict", false, "")
	fs.BoolVar(&a.force, "force", false, "")
	fs.StringVar(&a.output, "o", "", "")
	fs.StringVar(&a.rulesAt, "rules-at", "", "")
	fs.StringVar(&a.to, "to", "", "")
	fs.StringVar(&a.syntax, "syntax", "", "")
	fs.StringVar(&a.format, "format", "", "")
	fs.StringVar(&a.set, "set", "", "")
	fs.StringVar(&a.source, "source", "", "")
	fs.StringVar(&a.from, "from", "", "")
	fs.StringVar(&a.since, "since", "", "")
	fs.StringVar(&a.search, "search", "", "")
	fs.BoolVar(&a.next, "next", false, "")
	showVersion := fs.Bool("version", false, "")

	// Go's flag package stops at the first argument, so parse around the arguments.
	var words []string
	for rest := args; ; {
		if err := fs.Parse(rest); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				fmt.Fprint(out, usage)
				return exitOK
			}
			return a.fail("%v. Run \"eir help\" to see all options.", err)
		}
		if fs.NArg() == 0 {
			break
		}
		if consumed := len(rest) - fs.NArg(); consumed > 0 && rest[consumed-1] == "--" {
			words = append(words, fs.Args()...)
			break
		}
		words = append(words, fs.Arg(0))
		rest = fs.Args()[1:]
	}
	if *showVersion {
		words = []string{"version"}
	}
	if len(words) == 0 {
		fmt.Fprint(out, usage)
		return exitOK
	}
	if lang == "" {
		lang = systemLang()
	}
	if lang != "en" && translations[lang] == nil {
		return a.fail("--lang can be en, de, fr or pl.")
	}
	key, err := loadKey()
	if err != nil {
		return a.fail("The saved API key can't be read: %v", err)
	}
	a.api = newClient(key, lang)

	cmd, rest := words[0], words[1:]
	switch cmd {
	case "validate", "check": // "check" was the name until v1.3
		return a.validate(rest)
	case "read":
		return a.read(rest)
	case "render":
		return a.render(rest)
	case "create":
		if a.to != "" {
			return a.fail(noConvert)
		}
		return a.create(rest)
	case "convert": // a command until v1.5
		return a.fail(noConvert)
	case "process", "processes":
		return a.process(rest)
	case "rule":
		return a.rule(rest)
	case "login":
		return a.login()
	case "logout":
		return a.logout()
	case "countries":
		return a.countries(rest)
	case "deadlines":
		return a.deadlines(rest)
	case "changes":
		return a.changes(rest)
	case "formats":
		return a.formats(rest)
	case "rulesets":
		return a.rulesets(rest)
	case "codes":
		return a.codes(rest)
	case "identifiers":
		return a.identifiers(rest)
	case "usage":
		return a.usage()
	case "version":
		fmt.Fprintln(out, "eir", version)
		return exitOK
	case "help":
		fmt.Fprint(out, usage)
		return exitOK
	}
	if _, err := os.Stat(cmd); err == nil {
		return a.fail("Did you mean \"eir validate %s\"?", clean(cmd))
	}
	return a.fail("Unknown command %q. Run \"eir help\" to see all commands.", cmd)
}

const noConvert = "eir convert and --to are gone: the API has no convert step. A file into another format is two steps:\n" +
	"  eir read invoice.xml | eir create - --format zugferd -o invoice.pdf\n" +
	"or one call to a process you saved: eir process run <name> invoice.xml"

func (a *app) fail(format string, v ...any) int {
	fmt.Fprintf(a.err, format+"\n", v...)
	return exitFailed
}

type result struct {
	File   string          `json:"file"`
	Report json.RawMessage `json:"report,omitempty"`
	Error  string          `json:"error,omitempty"`
	report *report
	fatal  bool
}

func (a *app) validate(paths []string) int {
	if len(paths) == 0 {
		return a.fail("Which files? For example: eir validate invoice.xml")
	}
	files, err := expand(paths)
	if err != nil {
		return a.fail("%v", err)
	}
	if len(files) == 0 {
		return a.fail("No XML or PDF files found.")
	}

	results := make([]result, len(files))
	done := make([]chan struct{}, len(files))
	for i := range done {
		done[i] = make(chan struct{})
	}
	var mu sync.Mutex
	stopped := ""
	next := make(chan int)
	for range min(3, len(files)) {
		go func() {
			for i := range next {
				mu.Lock()
				reason := stopped
				mu.Unlock()
				if reason != "" { // the key is wrong or the limit is reached: don't send the rest
					results[i] = result{File: files[i], Error: reason, fatal: true}
				} else {
					results[i] = a.validateFile(files[i])
					if results[i].fatal {
						mu.Lock()
						stopped = results[i].Error
						mu.Unlock()
					}
				}
				close(done[i])
			}
		}()
	}
	go func() {
		for i := range files {
			next <- i
		}
		close(next)
	}()

	valid, invalid, failed := 0, 0, 0
	for i := range files {
		<-done[i]
		r := results[i]
		switch {
		case r.report == nil:
			failed++
		case r.report.ErrorCount > 0 || a.strict && r.report.WarningCount > 0:
			invalid++
		default:
			valid++
		}
		if a.asJSON {
			continue
		}
		if r.fatal {
			fmt.Fprintln(a.err, a.red(clean(r.Error)))
			fmt.Fprintf(a.err, a.t("%d of %d files were not checked.")+"\n", len(files)-i, len(files))
			return exitFailed
		}
		a.printResult(r)
	}
	if a.asJSON {
		if code := a.printJSON(results); code != exitOK {
			return code
		}
	} else if len(files) > 1 {
		fmt.Fprintf(a.out, a.t("%d files: %d without errors, %d with errors, %d not checked")+"\n", len(files), valid, invalid, failed)
	}
	switch {
	case failed > 0:
		return exitFailed
	case invalid > 0:
		return exitInvalid
	}
	return exitOK
}

func (a *app) validateFile(path string) result {
	r := result{File: path}
	raw, rep, err := a.api.validate(path, a.rulesAt)
	if err != nil {
		r.Error = err.Error()
		var e *apiError
		if errors.As(err, &e) {
			r.fatal = e.Status == 401 || e.Status == 429
		} else {
			var n *networkError
			r.fatal = errors.As(err, &n)
		}
		return r
	}
	r.Report, r.report = raw, rep
	return r
}

func (a *app) printResult(r result) {
	name := clean(r.File)
	if r.report == nil {
		fmt.Fprintf(a.out, "%s %s\n    %s\n", a.red("?"), a.bold(name), clean(r.Error))
		return
	}
	rep := r.report
	names := make([]string, len(rep.Profiles))
	for i, p := range rep.Profiles {
		names[i] = clean(p.Name)
	}
	mark, verdict := a.green("✓"), a.green(a.t("no errors"))
	if rep.ErrorCount > 0 {
		mark, verdict = a.red("✗"), a.red(a.count(rep.ErrorCount, "%d error", "%d errors"))
	}
	if rep.WarningCount > 0 {
		verdict += ", " + a.yellow(a.count(rep.WarningCount, "%d warning", "%d warnings"))
	}
	fmt.Fprintf(a.out, "%s %s: %s  %s\n", mark, a.bold(name), verdict, a.dim(strings.Join(names, ", ")))
	a.printFindings(rep.Findings)
}

// printFindings shows each rule once, with the number of places it was found in.
func (a *app) printFindings(findings []finding) {
	places := map[string]int{}
	for _, f := range findings {
		places[f.Rule+f.Title]++
	}
	for _, f := range findings {
		n := places[f.Rule+f.Title]
		if n == 0 {
			continue
		}
		places[f.Rule+f.Title] = 0
		id := a.red(clean(f.Rule))
		if f.Severity == "warning" {
			id = a.yellow(clean(f.Rule))
		}
		title := clean(f.Title)
		if n > 1 {
			title += a.dim(fmt.Sprintf(" "+a.t("(%d places)"), n))
		}
		fmt.Fprintf(a.out, "\n    %s  %s\n", id, title)
		if f.Fix != "" {
			a.wrap(a.t("Fix:")+" "+clean(f.Fix), "      ")
		}
		if f.Field != "" {
			fmt.Fprintf(a.out, "      %s %s\n", a.t("JSON field:"), clean(f.Field))
		}
		if f.RuleURL != "" {
			fmt.Fprintf(a.out, "      %s\n", a.dim(a.api.base+clean(f.RuleURL)))
		}
	}
	if len(findings) > 0 {
		fmt.Fprintln(a.out)
	}
}

func (a *app) create(args []string) int {
	if len(args) != 1 {
		return a.fail("Which file? For example: eir create invoice.json")
	}
	var data []byte
	var err error
	if args[0] == "-" {
		data, err = io.ReadAll(a.in)
	} else {
		data, err = os.ReadFile(args[0])
	}
	if err != nil {
		return a.fail("%v", err)
	}
	if a.format != "" || a.syntax != "" { // the format on the command line wins over the one in the JSON
		inv := map[string]json.RawMessage{}
		if err := json.Unmarshal(data, &inv); err != nil {
			return a.fail("The invoice is not JSON: %v", err)
		}
		if a.format != "" {
			delete(inv, "syntax") // a new format is written in its own default syntax, unless one is named
			inv["format"], _ = json.Marshal(a.format)
		}
		if a.syntax != "" {
			inv["syntax"], _ = json.Marshal(a.syntax)
		}
		data, _ = json.Marshal(inv)
	}
	target := a.output
	if target == "" {
		target = "-"
		if args[0] != "-" {
			ext := ".xml"
			var in struct{ Format string }
			if json.Unmarshal(data, &in) == nil && in.Format == "zugferd" {
				ext = ".pdf"
			}
			target = strings.TrimSuffix(args[0], filepath.Ext(args[0])) + ext
		}
	}
	if target != "-" && !a.force && !a.asJSON { // before the call, so it doesn't use up a document
		if _, err := os.Stat(target); err == nil {
			return a.fail(a.t("%s already exists. Use --force to overwrite it, or -o to choose another name."), clean(target))
		}
	}
	raw, res, err := a.api.create(data)
	if err != nil {
		var e *apiError
		if !errors.As(err, &e) {
			return a.fail("%v", err)
		}
		if a.asJSON && len(e.Raw) > 0 {
			a.printRaw(e.Raw)
		} else {
			fmt.Fprintln(a.err, a.red(clean(e.Message)))
			for _, p := range e.Problems {
				fmt.Fprintf(a.err, "    %s: %s\n", a.bold(clean(p.Field)), clean(p.Message))
			}
			a.out = a.err
			a.printFindings(e.Findings)
		}
		if e.Status == 422 {
			return exitInvalid
		}
		return exitFailed
	}
	if a.asJSON {
		return a.printRaw(raw)
	}
	file := []byte(res.XML)
	if len(res.PDF) > 0 && !strings.EqualFold(filepath.Ext(target), ".xml") {
		file = res.PDF
	}
	if target == "-" {
		if _, err := a.out.Write(file); err != nil {
			return a.fail("%v", err)
		}
		return exitOK
	}
	if err := os.WriteFile(target, file, 0o644); err != nil {
		return a.fail("%v", err)
	}
	fmt.Fprintf(a.out, "%s %s\n    %s\n", a.green("✓"), a.bold(clean(target)),
		fmt.Sprintf(a.t("Net %s, VAT %s, amount due %s"), clean(res.Totals.Net), clean(res.Totals.VAT), clean(res.Totals.Due)))
	a.printFindings(res.Warnings)
	return exitOK
}

// printPage says how far an invoice read from its pages can be trusted. It goes to the error stream, beside the data.
func (a *app) printPage(p *pageInfo) {
	if p == nil {
		return
	}
	if p.Level == "checked" {
		fmt.Fprintln(a.err, a.t("Read from the pages and checked: the lines add up to the printed totals."))
	} else {
		fmt.Fprintln(a.err, a.yellow(a.t("Read from the pages. Compare it with the original before you use it.")))
	}
	for _, problem := range p.Problems {
		fmt.Fprintf(a.err, "    %s\n", clean(problem))
	}
	if len(p.Review) > 0 {
		fmt.Fprintf(a.err, "    "+a.t("Compare with the original: %s")+"\n", clean(strings.Join(p.Review, ", ")))
	}
}

// render saves an e-invoice as a PDF a person can read, with the XML attached. Nothing in it is checked or rewritten.
func (a *app) render(args []string) int {
	if len(args) != 1 {
		return a.fail("Which file? For example: eir render invoice.xml")
	}
	target := a.output
	if target == "" {
		target = strings.TrimSuffix(args[0], filepath.Ext(args[0])) + ".pdf"
		if target == args[0] { // a ZUGFeRD PDF: invoice.page.pdf
			target = strings.TrimSuffix(args[0], filepath.Ext(args[0])) + ".page.pdf"
		}
	}
	if target != "-" && !a.force {
		if _, err := os.Stat(target); err == nil {
			return a.fail(a.t("%s already exists. Use --force to overwrite it, or -o to choose another name."), clean(target))
		}
	}
	page, err := a.api.render(args[0])
	if err != nil {
		var e *apiError
		if errors.As(err, &e) && a.asJSON && len(e.Raw) > 0 {
			a.printRaw(e.Raw)
			return exitFailed
		}
		return a.fail("%v", err)
	}
	if target == "-" {
		if _, err := a.out.Write(page); err != nil {
			return a.fail("%v", err)
		}
		return exitOK
	}
	if err := os.WriteFile(target, page, 0o644); err != nil {
		return a.fail("%v", err)
	}
	fmt.Fprintf(a.out, "%s %s\n", a.green("✓"), a.bold(clean(target)))
	return exitOK
}

// read prints the data of an invoice as JSON. Several files are images of the pages of one invoice.
// With -o ending in .pdf it renders, as it did before render had its own name.
func (a *app) read(args []string) int {
	if len(args) < 1 {
		return a.fail("Which file? For example: eir read invoice.xml")
	}
	if strings.EqualFold(filepath.Ext(a.output), ".pdf") {
		return a.render(args)
	}
	target := a.output
	if target == "" {
		target = "-"
	}
	if target != "-" && !a.force {
		if _, err := os.Stat(target); err == nil {
			return a.fail(a.t("%s already exists. Use --force to overwrite it, or -o to choose another name."), clean(target))
		}
	}
	failed := func(err error) int {
		var e *apiError
		if errors.As(err, &e) && a.asJSON && len(e.Raw) > 0 {
			a.printRaw(e.Raw)
			return exitFailed
		}
		return a.fail("%v", err)
	}
	raw, res, err := a.api.read(args, a.source)
	if err != nil {
		return failed(err)
	}
	if a.asJSON {
		return a.printRaw(raw)
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, res.Invoice, "", "  "); err != nil {
		return a.fail("%v", err)
	}
	pretty.WriteByte('\n')
	if res.NotReadCount > 0 {
		fmt.Fprintf(a.err, a.t("%d elements of the file have no place in this JSON. Add --json to see them.")+"\n", res.NotReadCount)
	}
	a.printPage(res.Page)
	if target == "-" {
		if _, err := a.out.Write(pretty.Bytes()); err != nil {
			return a.fail("%v", err)
		}
		return exitOK
	}
	if err := os.WriteFile(target, pretty.Bytes(), 0o644); err != nil {
		return a.fail("%v", err)
	}
	fmt.Fprintf(a.out, "%s %s\n", a.green("✓"), a.bold(clean(target)))
	return exitOK
}

func (a *app) rule(args []string) int {
	if len(args) != 1 {
		return a.fail("Which rule? For example: eir rule BR-DE-15")
	}
	raw, r, err := a.api.rule(strings.ToUpper(args[0]))
	if err != nil {
		return a.fail("%s", clean(err.Error()))
	}
	if a.asJSON {
		return a.printRaw(raw)
	}
	fmt.Fprintf(a.out, "%s  %s\n\n", a.bold(clean(r.ID)), clean(r.Title))
	a.wrap(clean(r.Summary), "")
	if r.Fix != "" {
		fmt.Fprintln(a.out)
		a.wrap(a.t("Fix:")+" "+clean(r.Fix), "")
	}
	page := "/rules/"
	if a.api.lang != "en" && !r.English {
		page = "/" + a.api.lang + "/rules/"
	}
	fmt.Fprintf(a.out, "\n%s\n", a.dim(a.api.base+page+clean(r.Slug)))
	return exitOK
}

func (a *app) login() int {
	fmt.Fprintf(a.err, a.t("Get a free key at %s/account, then paste it here.")+"\n"+a.t("API key (not shown while you paste): "), a.api.base)
	var key string
	if f, ok := a.in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		b, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(a.err)
		if err != nil {
			return a.fail("%v", err)
		}
		key = string(b)
	} else {
		key, _ = bufio.NewReader(a.in).ReadString('\n')
		fmt.Fprintln(a.err)
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return a.fail("%s", a.t("No key entered."))
	}
	a.api.key = key
	_, u, err := a.api.usage()
	if err != nil {
		return a.fail("%s", clean(err.Error()))
	}
	path, err := saveKey(key)
	if err != nil {
		return a.fail("%v", err)
	}
	fmt.Fprintf(a.out, a.t("Key saved in %s. You have %d of %d documents left this month.")+"\n", path, u.Remaining, u.Quota)
	return exitOK
}

func (a *app) logout() int {
	if err := deleteKey(); err != nil {
		return a.fail("%v", err)
	}
	fmt.Fprintln(a.out, a.t("The saved key is removed from this computer."))
	return exitOK
}

func (a *app) usage() int {
	if a.api.key == "" {
		return a.fail("%s", a.t("No API key saved. Run \"eir login\" first."))
	}
	raw, u, err := a.api.usage()
	if err != nil {
		return a.fail("%s", clean(err.Error()))
	}
	if a.asJSON {
		return a.printRaw(raw)
	}
	fmt.Fprintf(a.out, a.t("Plan %s: %d of %d documents used this month, %d left.")+"\n", clean(u.Plan), u.Used, u.Quota, u.Remaining)
	return exitOK
}

func (a *app) printJSON(v any) int {
	enc := json.NewEncoder(a.out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return a.fail("%v", err)
	}
	return exitOK
}

func (a *app) printRaw(raw json.RawMessage) int { return a.printJSON(raw) }
