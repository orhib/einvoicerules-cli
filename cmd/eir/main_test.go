package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
)

const broken = `{"profiles":[{"name":"XRechnung"}],"error_count":2,"warning_count":1,"findings":[
{"rule":"BR-DE-15","severity":"error","title":"Reference missing\u001b[31m","fix":"Add it.","rule_url":"/rules/BR-DE-15"},
{"rule":"BR-DE-15","severity":"error","title":"Reference missing\u001b[31m","fix":"Add it.","rule_url":"/rules/BR-DE-15"},
{"rule":"BR-DE-21","severity":"warning","title":"Identifier","fix":"","rule_url":null}]}`

func setup(t *testing.T) (dir string, calls *atomic.Int32) {
	calls = &atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		auth := r.Header.Get("Authorization")
		if auth != "" && auth != "Bearer eir_good" {
			w.WriteHeader(401)
			io.WriteString(w, `{"error":"unauthorized","message":"Unknown API key."}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		switch {
		case r.URL.Path == "/api/v1/usage":
			io.WriteString(w, `{"plan":"free","used":3,"quota":100,"remaining":97}`)
		case strings.HasPrefix(r.URL.Path, "/api/v1/rules/"):
			fmt.Fprintf(w, `{"id":"BR-DE-15","slug":"BR-DE-15","title":"T-%s","summary":"S","fix":"F"}`, r.Header.Get("Accept-Language"))
		case (r.URL.Path == "/api/v1/invoices/read" || r.URL.Path == "/api/v1/invoices/render") && strings.Contains(string(body), "text"):
			w.WriteHeader(422)
			io.WriteString(w, `{"error":"invalid_input","message":"Not an invoice."}`)
		case r.URL.Path == "/api/v1/invoices/render" && r.Header.Get("Accept") == "application/pdf":
			io.WriteString(w, "%PDF-page")
		case r.URL.Path == "/api/v1/invoices/read" && r.URL.Query().Get("source") == "xml":
			w.WriteHeader(422)
			io.WriteString(w, `{"error":"invalid_input","message":"No XML in the file."}`)
		case r.URL.Path == "/api/v1/invoices/read" && strings.Count(string(body), `name="file"`) > 1:
			fmt.Fprintf(w, `{"source":"scan","invoice":{"number":"7"},"not_read_count":0,"scan":{"level":"review","review":["number","due_date"],"problems":["The lines add up to 9, the page prints 10."],"pages":%d}}`,
				strings.Count(string(body), `name="file"`))
		case r.URL.Path == "/api/v1/invoices/read" && r.URL.Query().Get("source") == "scan":
			io.WriteString(w, `{"source":"scan","invoice":{"number":"7"},"not_read_count":0,"scan":{"level":"checked","review":[],"problems":[]}}`)
		case r.URL.Path == "/api/v1/invoices/read":
			io.WriteString(w, `{"syntax":"CII","invoice":{"number":"42"},"not_read_count":3}`)
		case r.URL.Path == "/api/v1/processes" && r.Method == "GET":
			io.WriteString(w, `{"data":[{"name":"pdf-to-xrechnung","description":"Supplier PDFs","steps":[{"step":"read"},{"step":"create","format":"xrechnung"},{"step":"render"}],"input":"file"}],"meta":{"count":1}}`)
		case r.URL.Path == "/api/v1/processes" && r.Method == "POST":
			w.WriteHeader(201)
			io.WriteString(w, `{"name":"new-one","description":"","steps":[{"step":"create"}],"input":"invoice"}`)
		case r.URL.Path == "/api/v1/processes/new-one" && r.Method == "PUT":
			w.WriteHeader(404)
			io.WriteString(w, `{"error":"not_found","message":"There is no process with this name."}`)
		case r.URL.Path == "/api/v1/processes/pdf-to-xrechnung" && r.Method == "PUT" && strings.Contains(string(body), "fly"):
			w.WriteHeader(422)
			io.WriteString(w, `{"error":"invalid_request","message":"The process can't be saved as it is.","problems":[{"field":"steps[0]","message":"Each step is an object with step."}]}`)
		case r.URL.Path == "/api/v1/processes/pdf-to-xrechnung" && (r.Method == "PUT" || r.Method == "GET"):
			io.WriteString(w, `{"name":"pdf-to-xrechnung","description":"Supplier PDFs","steps":[{"step":"read"},{"step":"create","format":"xrechnung"},{"step":"render"}],"input":"file"}`)
		case r.URL.Path == "/api/v1/processes/pdf-to-xrechnung" && r.Method == "DELETE":
			w.WriteHeader(204)
		case r.URL.Path == "/api/v1/processes/pdf-to-xrechnung/run" && strings.Contains(string(body), "Leitweg"):
			io.WriteString(w, `{"process":"pdf-to-xrechnung","completed":false,"steps":[{"step":"read","ok":true,"status":200,"result":{"invoice":{"number":"42"},"not_read_count":0}},{"step":"create","ok":false,"status":422,"result":{"error":"invalid_invoice","message":"The invoice breaks the rules listed in findings.","findings":[{"rule":"BR-DE-15","severity":"error","title":"Reference missing","fix":"Add it."}]}}],"skipped":["render"]}`)
		case r.URL.Path == "/api/v1/processes/pdf-to-xrechnung/run":
			fmt.Fprintf(w, `{"process":"pdf-to-xrechnung","completed":true,"steps":[{"step":"read","ok":true,"status":200,"result":{"invoice":{"number":"42"},"not_read_count":0,"scan":{"level":"checked","review":[],"problems":[]}}},{"step":"create","ok":true,"status":200,"result":{"xml":"<Made set=%t/>","totals":{"net":"10.00","vat":"1.90","due":"11.90"},"warnings":[]}},{"step":"render","ok":true,"status":200,"result":{"pdf":"JVBERi1wYWdl"}}],"skipped":[]}`, strings.Contains(string(body), "PO-7781"))
		case r.URL.Path == "/api/v1/processes/checked-read/run":
			io.WriteString(w, `{"process":"checked-read","completed":true,"steps":[{"step":"validate","ok":true,"status":200,"result":{"profiles":[],"error_count":0,"warning_count":1,"findings":[]}},{"step":"read","ok":true,"status":200,"result":{"invoice":{"number":"42"},"not_read_count":0}}],"skipped":[]}`)
		case r.URL.Path == "/api/v1/invoices/convert" || strings.HasPrefix(r.URL.Path, "/api/v1/processes/"): // gone, or no such process
			w.WriteHeader(404)
			io.WriteString(w, `{"error":"not_found","message":"Unknown."}`)
		case r.URL.Path == "/api/v1/invoices/create" && strings.Contains(string(body), `"number":"7"`): // the invoice read from pages
			io.WriteString(w, `{"xml":"<FromPages/>","totals":{"net":"10.00","vat":"1.90","due":"11.90"},"warnings":[]}`)
		case r.URL.Path == "/api/v1/invoices/create" && strings.Contains(string(body), `"number":"42"`) && strings.Contains(string(body), "zugferd"):
			io.WriteString(w, `{"xml":"<CII/>","pdf":"JVBERi1mcm9tLWZpbGU=","totals":{"net":"10.00","vat":"1.90","due":"11.90"},"warnings":[]}`)
		case r.URL.Path == "/api/v1/invoices/create" && strings.Contains(string(body), `"number":"42"`):
			io.WriteString(w, `{"xml":"<Peppol/>","totals":{"net":"10.00","vat":"1.90","due":"11.90"},"warnings":[]}`)
		case r.URL.Path == "/api/v1/validate" && r.URL.Query().Get("rules_at") != "":
			fmt.Fprintf(w, `{"profiles":[{"name":"Rules of %s"}],"error_count":0,"warning_count":0,"findings":[]}`, r.URL.Query().Get("rules_at"))
		case r.URL.Path == "/api/v1/invoices/create" && strings.Contains(string(body), "bad"):
			w.WriteHeader(422)
			io.WriteString(w, `{"error":"invalid_request","message":"No match.","problems":[{"field":"number","message":"Field required"}]}`)
		case r.URL.Path == "/api/v1/invoices/create" && strings.Contains(string(body), "zugferd"):
			io.WriteString(w, `{"xml":"<CII/>","pdf":"JVBERg==","totals":{"net":"10.00","vat":"1.90","due":"11.90"},"warnings":[]}`)
		case r.URL.Path == "/api/v1/invoices/create":
			io.WriteString(w, `{"xml":"<Invoice/>","totals":{"net":"10.00","vat":"1.90","due":"11.90"},"warnings":[]}`)
		case strings.HasPrefix(r.URL.Path, "/api/v1/countries") || strings.HasPrefix(r.URL.Path, "/api/v1/formats") || strings.HasPrefix(r.URL.Path, "/api/v1/rulesets") ||
			strings.HasPrefix(r.URL.Path, "/api/v1/codes") || strings.HasPrefix(r.URL.Path, "/api/v1/identifiers"):
			if auth == "" {
				w.WriteHeader(401)
				io.WriteString(w, `{"error":"unauthorized","message":"This endpoint needs an API key."}`)
				return
			}
			dl := `{"id":"de-3","date":"2027-01-01","country":"DE","name":"Germany","label":"1 January 2027","text":"Issue e-invoices.","kind":"mandate"}`
			switch p := strings.TrimPrefix(r.URL.Path, "/api/v1"); {
			case p == "/countries":
				io.WriteString(w, `{"data":[{"code":"DE","name":"Germany","status":{"b2b":{"state":"upcoming"}},"next_deadline":"2027-01-01","formats":["xrechnung","zugferd"]}],"meta":{"count":1}}`)
			case p == "/countries/de":
				io.WriteString(w, `{"code":"DE","name":"Germany","summary":"Three steps.","status":{"b2b":{"state":"upcoming"}},"formats":["xrechnung"],"rulesets":["en16931"],"deadlines":[`+dl+`],"sources":[{"title":"BMF","url":"https://example.org"}],"guide":"https://x/guides/countries/germany","checked":"2026-12-26"}`)
			case p == "/countries/deadlines/next" || p == "/countries/de/deadlines/next":
				io.WriteString(w, dl)
			case p == "/countries/deadlines" || p == "/countries/de/deadlines":
				fmt.Fprintf(w, `{"data":[%s],"meta":{"count":1,"from":%q}}`, dl, r.URL.Query().Get("from")+r.URL.Query().Get("to"))
			case p == "/countries/changes" || p == "/countries/de/changes":
				fmt.Fprintf(w, `{"data":[{"date":"2026-12-26","country":"DE","text":"Changed since %s."}],"meta":{"count":1}}`, r.URL.Query().Get("since"))
			case p == "/formats":
				io.WriteString(w, `{"data":[{"code":"xrechnung","name":"XRechnung","version":"3.0","syntax":["ubl","cii"],"validate":true,"create":true,"read":true,"countries":["DE"]},{"code":"edifact","name":"EDIFACT","version":null,"syntax":["edifact"],"validate":false,"create":false,"read":false,"countries":["ES"]}],"meta":{"count":2}}`)
			case p == "/formats/xrechnung":
				io.WriteString(w, `{"code":"xrechnung","name":"XRechnung","version":"3.0","syntax":["ubl","cii"],"validate":true,"create":true,"read":true,"rulesets":["en16931","xrechnung"],"countries":["DE"],"guide":"https://x/guides/formats/xrechnung"}`)
			case p == "/rulesets":
				io.WriteString(w, `{"data":[{"code":"peppol","name":"Peppol BIS Billing","release":"3.0.22","rules":273,"upcoming":[{"from":"2027-02-22","release":"3.1.0"}]}],"meta":{"count":1}}`)
			case p == "/rulesets/peppol":
				io.WriteString(w, `{"code":"peppol","name":"Peppol BIS Billing","description":"The Peppol rules.","release":"3.0.22","rules":273,"upcoming":[]}`)
			case p == "/codes":
				io.WriteString(w, `{"data":[{"code":"units","name":"Units of measure","count":2162}],"meta":{"count":1}}`)
			case p == "/codes/units":
				fmt.Fprintf(w, `{"data":[{"code":"HUR","name":"hour %s"}],"meta":{"count":1}}`, r.URL.Query().Get("search"))
			case p == "/identifiers/check" && strings.Contains(string(body), "DE00"):
				io.WriteString(w, `{"type":"iban","value":"DE00","valid":false,"checked":"format","message":"Too short."}`)
			case p == "/identifiers/check":
				io.WriteString(w, `{"type":"iban","value":"DE75 5121","valid":true,"checked":"checksum","message":""}`)
			default:
				w.WriteHeader(404)
				io.WriteString(w, `{"error":"not_found","message":"Unknown."}`)
			}
		case strings.Contains(string(body), "limit"):
			w.WriteHeader(429)
			io.WriteString(w, `{"error":"limit_reached","message":"Limit reached."}`)
		case strings.Contains(string(body), "broken"):
			io.WriteString(w, broken)
		case strings.Contains(string(body), "warn"):
			io.WriteString(w, `{"profiles":[],"error_count":0,"warning_count":1,"findings":[{"rule":"W","severity":"warning","title":"W"}]}`)
		case strings.Contains(string(body), "text"):
			w.WriteHeader(422)
			io.WriteString(w, `{"error":"invalid_input","message":"Not an invoice."}`)
		default:
			io.WriteString(w, `{"profiles":[{"name":"XRechnung"}],"error_count":0,"warning_count":0,"findings":[]}`)
		}
	}))
	t.Cleanup(srv.Close)
	dir = t.TempDir()
	t.Setenv("EIR_API_URL", srv.URL)
	t.Setenv("EIR_KEY", "")
	t.Setenv("LC_ALL", "C")
	for _, v := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(v, filepath.Join(dir, "home"))
	}
	for name, text := range map[string]string{"in/ok.xml": "fine", "in/sub/broken.PDF": "broken", "in/readme.txt": "text", "in/.git/x.xml": "fine", "warn.xml": "warn", "text.xml": "text", "limit.xml": "limit", "a.json": "{}", "bad.json": "bad"} {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
	}
	return dir, calls
}

func eir(t *testing.T, want int, stdin string, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	if got := run(args, strings.NewReader(stdin), &out, &out); got != want {
		t.Fatalf("eir %v: exit %d, want %d\n%s", args, got, want, out.String())
	}
	return out.String()
}

func has(t *testing.T, s string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(s, p) {
			t.Fatalf("%q is missing in:\n%s", p, s)
		}
	}
}

func TestCheck(t *testing.T) {
	dir, calls := setup(t)
	f := func(n string) string { return filepath.Join(dir, n) }
	has(t, eir(t, 0, "", "check", f("in/ok.xml")), "no errors")
	out := eir(t, 1, "", "check", f("in"))
	has(t, out, "2 errors", "1 warning", "(2 places)", "Fix: Add it.", "/rules/BR-DE-15", "2 files: 1 without errors, 1 with errors")
	if strings.Contains(out, "\x1b") {
		t.Fatal("control characters reached the terminal")
	}
	has(t, eir(t, 1, "", "check", f("in/*/*.PDF")), "2 errors")
	eir(t, 0, "", "check", f("warn.xml"))
	eir(t, 1, "", "check", "--strict", f("warn.xml"))
	eir(t, 1, "", "check", f("warn.xml"), "--strict")
	has(t, eir(t, 2, "", "check", f("text.xml"), f("in/ok.xml")), "Not an invoice.", "1 not checked")
	has(t, eir(t, 1, "", "check", "--json", f("in")), `"file"`, `"error_count": 2`)
	has(t, eir(t, 1, "", "check", "--lang", "de", f("in")), "2 Fehler", "Behebung:")
	has(t, eir(t, 1, "", "check", "--lang", "fr", f("in")), "2 erreurs", "Correction :")
	has(t, eir(t, 1, "", "check", "--lang", "pl", f("in")), "liczba błędów: 2", "Jak poprawić:")
	eir(t, 2, "", "check", f("nope.xml"))
	eir(t, 2, "", "check")
	calls.Store(0)
	args := []string{"check"}
	for range 10 {
		args = append(args, f("limit.xml"), f("in/ok.xml"))
	}
	for i := range 20 {
		p := f(fmt.Sprintf("many%d.xml", i))
		os.WriteFile(p, []byte("limit"), 0o644)
		args = append(args, p)
	}
	has(t, eir(t, 2, "", args...), "Limit reached.", "were not checked")
	if calls.Load() > 6 {
		t.Fatalf("%d calls after the limit was reached", calls.Load())
	}
}

func TestConvert(t *testing.T) {
	dir, _ := setup(t)
	in := filepath.Join(dir, "a.json")
	has(t, eir(t, 0, "", "create", in), "a.xml", "amount due 11.90")
	b, _ := os.ReadFile(filepath.Join(dir, "a.xml"))
	if string(b) != "<Invoice/>" {
		t.Fatalf("wrote %q", b)
	}
	has(t, eir(t, 2, "", "create", in), "already exists")
	z := filepath.Join(dir, "z.json")
	os.WriteFile(z, []byte(`{"format": "zugferd"}`), 0o644)
	has(t, eir(t, 0, "", "create", z), "z.pdf")
	eir(t, 0, "", "create", z, "-o", filepath.Join(dir, "z.xml"))
	for name, want := range map[string]string{"z.pdf": "%PDF", "z.xml": "<CII/>"} {
		if b, _ := os.ReadFile(filepath.Join(dir, name)); string(b) != want {
			t.Fatalf("%s: %q", name, b)
		}
	}
	eir(t, 0, "", "create", in, "--force")
	eir(t, 0, "", "create", in, "-o", filepath.Join(dir, "b.xml"))
	if out := eir(t, 0, "{}", "create", "-"); out != "<Invoice/>" {
		t.Fatalf("standard output: %q", out)
	}
	has(t, eir(t, 1, "", "create", filepath.Join(dir, "bad.json")), "number: Field required")
	if _, err := os.Stat(filepath.Join(dir, "bad.xml")); err == nil {
		t.Fatal("wrote a file for a failed conversion")
	}
}

func TestKey(t *testing.T) {
	setup(t)
	has(t, eir(t, 2, "", "usage"), "eir login")
	has(t, eir(t, 2, "eir_wrong\n", "login"), "Unknown API key")
	has(t, eir(t, 2, "", "usage"), "eir login")
	has(t, eir(t, 0, "eir_good\n", "login"), "97 of 100")
	path, _ := keyPath()
	if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Fatalf("key file: %v %v", info, err)
	}
	has(t, eir(t, 0, "", "usage"), "3 of 100", "97 left")
	t.Setenv("EIR_KEY", "eir_other")
	eir(t, 2, "", "usage")
	t.Setenv("EIR_KEY", "")
	eir(t, 0, "", "logout")
	eir(t, 0, "", "logout")
	eir(t, 2, "", "usage")
}

func TestOther(t *testing.T) {
	setup(t)
	has(t, eir(t, 0, "", "rule", "br-de-15"), "T-en", "/rules/BR-DE-15")
	has(t, eir(t, 0, "", "rule", "BR-DE-15", "--lang=de"), "T-de", "/de/rules/BR-DE-15")
	t.Setenv("LC_ALL", "de_AT.UTF-8")
	has(t, eir(t, 0, "", "rule", "BR-DE-15"), "T-de")
	for value, want := range map[string]string{"fr_FR.UTF-8": "/fr/rules/", "pl": "/pl/rules/", "C.UTF-8": "com/rules/", "_": "com/rules/", "fro_XX": "com/rules/"} {
		t.Setenv("LC_ALL", value)
		if got := systemLang(); (got == "en") != (want == "com/rules/") || got != "en" && !strings.Contains(want, "/"+got+"/") {
			t.Fatalf("%q gave %q", value, got)
		}
	}
	for code, texts := range translations {
		if len(texts) != len(german) {
			t.Fatalf("%s has %d texts, German has %d", code, len(texts), len(german))
		}
	}
	has(t, eir(t, 0, ""), "Usage:")
	has(t, eir(t, 0, "", "--help"), "Usage:")
	has(t, eir(t, 0, "", "--version"), "eir dev")
	has(t, eir(t, 2, "", "nope"), "Unknown command")
	eir(t, 2, "", "check", "--nope", "x")
	eir(t, 2, "", "rule", "X", "--lang", "it")
	t.Setenv("EIR_API_URL", "http://127.0.0.1:1")
	has(t, eir(t, 2, "", "rule", "X"), "No connection")
}

func TestGermanKeepsPlaceholders(t *testing.T) {
	re := regexp.MustCompile(`%[sd]`)
	for en, de := range german {
		if a, b := re.FindAllString(en, -1), re.FindAllString(de, -1); strings.Join(a, "") != strings.Join(b, "") {
			t.Errorf("%q: %v and %v", en, a, b)
		}
	}
}

func TestReadAndFileConversion(t *testing.T) {
	dir, _ := setup(t)
	in := filepath.Join(dir, "in", "ok.xml")
	has(t, eir(t, 0, "", "read", in), `"number": "42"`, "3 elements of the file have no place")
	has(t, eir(t, 0, "", "read", in, "--json"), `"not_read_count": 3`)
	page := filepath.Join(dir, "page.pdf")
	has(t, eir(t, 0, "", "read", in, "-o", page), "page.pdf")
	if b, _ := os.ReadFile(page); string(b) != "%PDF-page" {
		t.Fatalf("page: %q", b)
	}
	has(t, eir(t, 2, "", "read", in, "-o", page), "already exists")
	data := filepath.Join(dir, "data.json")
	eir(t, 0, "", "read", in, "-o", data)
	if b, _ := os.ReadFile(data); !strings.Contains(string(b), `"number": "42"`) {
		t.Fatalf("data: %q", b)
	}
	has(t, eir(t, 2, "", "read", filepath.Join(dir, "text.xml")), "Not an invoice.")
	has(t, eir(t, 2, "", "read"), "Which file?")

	// render is the name for the PDF page; without -o it is written beside the file
	has(t, eir(t, 0, "", "render", in), "ok.pdf")
	if b, _ := os.ReadFile(filepath.Join(dir, "in", "ok.pdf")); string(b) != "%PDF-page" {
		t.Fatalf("rendered: %q", b)
	}
	has(t, eir(t, 2, "", "render", in), "already exists")
	if got := eir(t, 0, "", "render", in, "-o", "-"); got != "%PDF-page" {
		t.Fatalf("rendered to standard output: %q", got)
	}
	has(t, eir(t, 2, "", "render", filepath.Join(dir, "text.xml")), "Not an invoice.")
	has(t, eir(t, 2, "", "render"), "eir render invoice.xml")
	os.Remove(filepath.Join(dir, "in", "ok.pdf"))

	// pages: the source option, several images of one invoice, and how far the reading can be trusted
	has(t, eir(t, 0, "", "read", in, "--source", "scan"), `"number": "7"`, "Read from the pages and checked")
	has(t, eir(t, 2, "", "read", in, "--source", "xml"), "No XML in the file.")
	has(t, eir(t, 0, "", "read", in, in), `"number": "7"`, "Compare it with the original", "The lines add up to 9", "Compare with the original: number, due_date")
	has(t, eir(t, 0, "", "read", in, in, in, "--json"), `"pages": 3`)
	has(t, eir(t, 0, "", "read", in, in, "--lang", "de"), "Mit dem Original vergleichen: number, due_date")
	has(t, eir(t, 2, "", "create", in, in), "Which file?")

	// a file into another format is two steps: read, then create with the format named on the command line
	data42 := `{"number":"42","format":"xrechnung","syntax":"cii"}` // what eir read prints for the file
	if got := eir(t, 0, data42, "create", "-", "--format", "zugferd"); got != "%PDF-from-file" {
		t.Fatalf("read, then create as zugferd: %q", got)
	}
	has(t, eir(t, 0, data42, "create", "-", "--format", "peppol", "--syntax", "cii", "-o", filepath.Join(dir, "piped.xml")), "piped.xml")
	if b, _ := os.ReadFile(filepath.Join(dir, "piped.xml")); string(b) != "<Peppol/>" {
		t.Fatalf("piped: %q", b)
	}
	has(t, eir(t, 2, "{", "create", "-", "--format", "peppol"), "not JSON")
	for _, old := range [][]string{{"convert", in, "--to", "peppol"}, {"create", in, "--to", "peppol"}, {"convert", in}} {
		has(t, eir(t, 2, "", old...), "eir read invoice.xml | eir create - --format zugferd", "eir process run")
	}
	has(t, eir(t, 0, "", "check", in, "--rules-at", "2027-03-01"), "Rules of 2027-03-01")
}

func TestValidateIsTheName(t *testing.T) {
	dir, _ := setup(t)
	f := func(n string) string { return filepath.Join(dir, n) }
	has(t, eir(t, 0, "", "validate", f("in/ok.xml")), "no errors")
	has(t, eir(t, 1, "", "validate", f("in")), "2 errors")
	has(t, eir(t, 2, "", "validate", f("a.json")), "eir create a.json") // invoice JSON is checked by create
	has(t, eir(t, 0, "", "help"), "eir validate", "eir identifiers check")
	if strings.Contains(eir(t, 0, "", "help"), "eir check") {
		t.Fatal("the help still names the old command")
	}
	has(t, eir(t, 2, "", f("in/ok.xml")), "eir validate")
}

func TestData(t *testing.T) {
	setup(t)
	has(t, eir(t, 2, "", "countries"), "needs an API key")
	t.Setenv("EIR_KEY", "eir_good")
	has(t, eir(t, 0, "", "countries"), "Germany", "upcoming", "2027-01-01", "xrechnung, zugferd")
	has(t, eir(t, 0, "", "countries", "DE"), "Three steps.", "Issue e-invoices.", "BMF", "https://example.org", "2026-12-26")
	has(t, eir(t, 0, "", "countries", "--json"), `"data"`, `"next_deadline"`)
	has(t, eir(t, 0, "", "deadlines"), "2027-01-01", "Germany", "mandate", "Issue e-invoices.")
	has(t, eir(t, 0, "", "deadlines", "de", "--from", "2027-01-01", "--to", "2027-12-31", "--json"), "2027-01-012027-12-31")
	has(t, eir(t, 0, "", "deadlines", "--next"), "2027-01-01")
	has(t, eir(t, 0, "", "changes", "--since", "2026-12-01"), "Changed since 2026-12-01.")
	has(t, eir(t, 0, "", "formats"), "XRechnung 3.0", "EDIFACT", "yes", "DE")
	has(t, eir(t, 0, "", "formats", "xrechnung"), "ubl, cii", "en16931, xrechnung", "/guides/formats/xrechnung")
	has(t, eir(t, 0, "", "rulesets"), "3.0.22", "273", "3.1.0 from 2027-02-22")
	has(t, eir(t, 0, "", "rulesets", "peppol"), "The Peppol rules.")
	has(t, eir(t, 0, "", "codes"), "units", "2162")
	has(t, eir(t, 0, "", "codes", "units", "--search", "hour"), "HUR", "hour hour")
	eir(t, 2, "", "codes", "--search", "hour")
	has(t, eir(t, 2, "", "codes", "nope"), "Unknown.")
	has(t, eir(t, 0, "", "identifiers", "check", "iban", "DE75", "5121"), "well formed", "checksum")
	has(t, eir(t, 1, "", "identifiers", "check", "iban", "DE00"), "Too short.")
	eir(t, 2, "", "identifiers", "iban", "DE00")
}

func TestProcesses(t *testing.T) {
	dir, _ := setup(t)
	f := func(n string) string { return filepath.Join(dir, n) }
	has(t, eir(t, 2, "", "process", "list"), "eir login")
	t.Setenv("EIR_KEY", "eir_good")
	has(t, eir(t, 0, "", "process"), "pdf-to-xrechnung", "read, create, render", "takes a file", "Supplier PDFs")
	has(t, eir(t, 0, "", "process", "show", "pdf-to-xrechnung"), `"name": "pdf-to-xrechnung"`)
	os.WriteFile(f("p.json"), []byte(`{"name":"pdf-to-xrechnung","steps":["read","create","render"]}`), 0o644)
	has(t, eir(t, 0, "", "process", "save", f("p.json")), "pdf-to-xrechnung saved: read, create, render")
	os.WriteFile(f("new.json"), []byte(`{"name":"new-one","steps":["create"]}`), 0o644)
	has(t, eir(t, 0, "", "process", "save", f("new.json")), "new-one saved: create") // not there yet: created
	os.WriteFile(f("bad.json"), []byte(`{"name":"pdf-to-xrechnung","steps":["fly"]}`), 0o644)
	has(t, eir(t, 2, "", "process", "save", f("bad.json")), "can't be saved", "steps[0]")
	has(t, eir(t, 2, "", "process", "save", f("in/ok.xml")), "is not a process")
	has(t, eir(t, 0, "", "process", "delete", "pdf-to-xrechnung"), "deleted")
	has(t, eir(t, 2, "", "process", "run", "pdf-to-xrechnung"), "Usage: eir process")

	// a run writes what its steps made, beside the file or into the folder of -o
	out := f("out")
	os.Mkdir(out, 0o755)
	in := f("in/ok.xml")
	has(t, eir(t, 0, "", "process", "run", "pdf-to-xrechnung", in, "-o", out, "--set", `{"order_reference":"PO-7781"}`),
		"read", "create", "ok.xml", "amount due 11.90", "render", "ok.page.pdf", "Read from the pages and checked")
	if b, _ := os.ReadFile(filepath.Join(out, "ok.xml")); string(b) != "<Made set=true/>" {
		t.Fatalf("made: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(out, "ok.page.pdf")); string(b) != "%PDF-page" {
		t.Fatalf("page: %q", b)
	}
	has(t, eir(t, 0, "", "process", "run", "pdf-to-xrechnung", in, "-o", out), "already exists")
	has(t, eir(t, 0, "", "process", "run", "pdf-to-xrechnung", in), "is the file you sent", "ok.page.pdf") // never over the input
	has(t, eir(t, 2, "", "process", "run", "pdf-to-xrechnung", in, "--set", "{"), "--set is not JSON")
	has(t, eir(t, 2, "", "process", "run", "pdf-to-xrechnung", in, "-o", f("nowhere")), "is not a folder")
	// a failed step: what it said, what did not run, and the exit code of an invalid invoice
	os.WriteFile(f("leitweg.xml"), []byte("<Invoice>Leitweg</Invoice>"), 0o644)
	has(t, eir(t, 1, "", "process", "run", "pdf-to-xrechnung", f("leitweg.xml")), "breaks the rules", "BR-DE-15", "render  not run")
	has(t, eir(t, 1, "", "process", "run", "pdf-to-xrechnung", f("leitweg.xml"), "--json"), `"completed": false`)
	// nothing made: the invoice data is the result
	has(t, eir(t, 0, "", "process", "run", "checked-read", in), "validate  0 errors, 1 warnings", `"number": "42"`)
	has(t, eir(t, 2, "", "process", "run", "none", in), "Unknown.")
}
