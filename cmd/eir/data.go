package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"text/tabwriter"
)

// The data commands. Each is named after the API collection it reads.

type deadline struct {
	Date    string `json:"date"`
	Country string `json:"country"`
	Name    string `json:"name"`
	Label   string `json:"label"`
	Text    string `json:"text"`
	Kind    string `json:"kind"`
}

type country struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Summary string `json:"summary"`
	Status  struct {
		B2B struct {
			State string `json:"state"`
		} `json:"b2b"`
	} `json:"status"`
	NextDeadline string     `json:"next_deadline"`
	Delivery     []string   `json:"delivery"`
	Formats      []string   `json:"formats"`
	Rulesets     []string   `json:"rulesets"`
	Deadlines    []deadline `json:"deadlines"`
	Sources      []struct {
		Title string `json:"title"`
		URL   string `json:"url"`
	} `json:"sources"`
	Guide   string `json:"guide"`
	Checked string `json:"checked"`
}

type format struct {
	Code      string   `json:"code"`
	Name      string   `json:"name"`
	Version   string   `json:"version"`
	Syntax    []string `json:"syntax"`
	Validate  bool     `json:"validate"`
	Create    bool     `json:"create"`
	Read      bool     `json:"read"`
	Rulesets  []string `json:"rulesets"`
	Countries []string `json:"countries"`
	Guide     string   `json:"guide"`
}

type ruleset struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Release     string `json:"release"`
	Rules       int    `json:"rules"`
	Upcoming    []struct {
		From    string `json:"from"`
		Release string `json:"release"`
	} `json:"upcoming"`
	Formats   []string `json:"formats"`
	Countries []string `json:"countries"`
}

type code struct {
	Code  string `json:"code"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type listOf[T any] struct {
	Data []T `json:"data"`
}

// get fetches one answer of the data API. done says the command is finished: an error was printed, or --json printed the answer.
func (a *app) get(path string, q url.Values, into any) (code int, done bool) {
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	raw, err := a.api.call("GET", "/api/v1"+path, "", nil, into)
	if err != nil {
		var e *apiError
		if errors.As(err, &e) && a.asJSON && len(e.Raw) > 0 {
			a.printRaw(e.Raw)
			return exitFailed, true
		}
		return a.fail("%s", clean(err.Error())), true
	}
	if a.asJSON {
		return a.printRaw(raw), true
	}
	return exitOK, false
}

// one says which single object is asked for: "" for the whole collection.
func (a *app) one(args []string, example string) (string, bool) {
	if len(args) > 1 {
		a.fail("Too many arguments. For example: %s", example)
		return "", false
	}
	if len(args) == 1 {
		return "/" + url.PathEscape(strings.ToLower(args[0])), true
	}
	return "", true
}

func (a *app) table(rows [][]string) {
	w := tabwriter.NewWriter(a.out, 0, 0, 2, ' ', 0)
	for _, r := range rows {
		for i := range r {
			r[i] = clean(r[i])
		}
		fmt.Fprintln(w, strings.Join(r, "\t"))
	}
	w.Flush()
}

// title is a format's name with its version, unless the name says it already.
func title(f format) string {
	if f.Version == "" || strings.Contains(f.Name, f.Version) {
		return f.Name
	}
	return f.Name + " " + f.Version
}

func yes(b bool) string {
	if b {
		return "yes"
	}
	return "-"
}

func (a *app) printDeadline(d deadline, withCountry bool) {
	head := a.bold(clean(d.Label))
	if d.Date != "" {
		head = a.bold(clean(d.Date))
	}
	if withCountry && d.Name != "" {
		head += "  " + clean(d.Name)
	}
	fmt.Fprintln(a.out, head+"  "+a.dim(clean(d.Kind)))
	a.wrap(clean(d.Text), "    ")
}

func (a *app) countries(args []string) int {
	which, ok := a.one(args, "eir countries de")
	if !ok {
		return exitFailed
	}
	if which == "" {
		var got listOf[country]
		if code, done := a.get("/countries", nil, &got); done {
			return code
		}
		rows := [][]string{{"CODE", "COUNTRY", "B2B", "NEXT DEADLINE", "FORMATS"}}
		for _, c := range got.Data {
			rows = append(rows, []string{c.Code, c.Name, c.Status.B2B.State, c.NextDeadline, strings.Join(c.Formats, ", ")})
		}
		a.table(rows)
		return exitOK
	}
	var c country
	if code, done := a.get("/countries"+which, nil, &c); done {
		return code
	}
	fmt.Fprintf(a.out, "%s  %s\n\n", a.bold(clean(c.Code)), clean(c.Name))
	a.wrap(clean(c.Summary), "")
	fmt.Fprintf(a.out, "\nB2B: %s   Formats: %s   Rule sets: %s\n\n", clean(c.Status.B2B.State), clean(strings.Join(c.Formats, ", ")), clean(strings.Join(c.Rulesets, ", ")))
	for _, d := range c.Deadlines {
		a.printDeadline(d, false)
	}
	if len(c.Sources) > 0 {
		fmt.Fprintln(a.out)
	}
	for _, s := range c.Sources {
		fmt.Fprintf(a.out, "%s\n    %s\n", clean(s.Title), a.dim(clean(s.URL)))
	}
	fmt.Fprintf(a.out, "\n%s\n", a.dim(clean(c.Guide)+"  ("+clean(c.Checked)+")"))
	return exitOK
}

func (a *app) deadlines(args []string) int {
	which, ok := a.one(args, "eir deadlines de")
	if !ok {
		return exitFailed
	}
	if a.next {
		var d deadline
		if code, done := a.get("/countries"+which+"/deadlines/next", nil, &d); done {
			return code
		}
		a.printDeadline(d, true)
		return exitOK
	}
	q := url.Values{}
	if a.from != "" {
		q.Set("from", a.from)
	}
	if a.to != "" {
		q.Set("to", a.to)
	}
	var got listOf[deadline]
	if code, done := a.get("/countries"+which+"/deadlines", q, &got); done {
		return code
	}
	if len(got.Data) == 0 {
		fmt.Fprintln(a.out, "No dated deadlines in this period.")
	}
	for _, d := range got.Data {
		a.printDeadline(d, which == "")
	}
	return exitOK
}

func (a *app) changes(args []string) int {
	which, ok := a.one(args, "eir changes de --since 2026-12-01")
	if !ok {
		return exitFailed
	}
	q := url.Values{}
	if a.since != "" {
		q.Set("since", a.since)
	}
	var got listOf[struct {
		Date    string `json:"date"`
		Country string `json:"country"`
		Text    string `json:"text"`
	}]
	if code, done := a.get("/countries"+which+"/changes", q, &got); done {
		return code
	}
	if len(got.Data) == 0 {
		fmt.Fprintln(a.out, "No changes.")
	}
	for _, c := range got.Data {
		fmt.Fprintf(a.out, "%s  %s\n", a.bold(clean(c.Date)), clean(c.Country))
		a.wrap(clean(c.Text), "    ")
	}
	return exitOK
}

func (a *app) formats(args []string) int {
	which, ok := a.one(args, "eir formats xrechnung")
	if !ok {
		return exitFailed
	}
	if which == "" {
		var got listOf[format]
		if code, done := a.get("/formats", nil, &got); done {
			return code
		}
		rows := [][]string{{"CODE", "FORMAT", "VALIDATE", "CREATE", "READ", "COUNTRIES"}}
		for _, f := range got.Data {
			rows = append(rows, []string{f.Code, title(f), yes(f.Validate), yes(f.Create), yes(f.Read), strings.Join(f.Countries, ", ")})
		}
		a.table(rows)
		return exitOK
	}
	var f format
	if code, done := a.get("/formats"+which, nil, &f); done {
		return code
	}
	fmt.Fprintf(a.out, "%s  %s\n\n", a.bold(clean(f.Code)), clean(title(f)))
	a.table([][]string{{"Syntax", strings.Join(f.Syntax, ", ")}, {"Validate", yes(f.Validate)}, {"Create", yes(f.Create)}, {"Read", yes(f.Read)},
		{"Rule sets", strings.Join(f.Rulesets, ", ")}, {"Countries", strings.Join(f.Countries, ", ")}})
	if f.Guide != "" {
		fmt.Fprintf(a.out, "\n%s\n", a.dim(clean(f.Guide)))
	}
	return exitOK
}

func (a *app) rulesets(args []string) int {
	which, ok := a.one(args, "eir rulesets peppol")
	if !ok {
		return exitFailed
	}
	sets := []ruleset{{}}
	if which == "" {
		var got listOf[ruleset]
		if code, done := a.get("/rulesets", nil, &got); done {
			return code
		}
		sets = got.Data
	} else if code, done := a.get("/rulesets"+which, nil, &sets[0]); done {
		return code
	}
	rows := [][]string{{"CODE", "RULE SET", "RELEASE", "RULES", "UPCOMING"}}
	for _, s := range sets {
		var next []string
		for _, u := range s.Upcoming {
			next = append(next, u.Release+" from "+u.From)
		}
		rows = append(rows, []string{s.Code, s.Name, s.Release, fmt.Sprint(s.Rules), strings.Join(next, ", ")})
	}
	a.table(rows)
	if which != "" && sets[0].Description != "" {
		fmt.Fprintln(a.out)
		a.wrap(clean(sets[0].Description), "")
	}
	return exitOK
}

func (a *app) codes(args []string) int {
	which, ok := a.one(args, "eir codes units --search hour")
	if !ok {
		return exitFailed
	}
	q := url.Values{}
	if a.search != "" {
		if which == "" {
			return a.fail("--search needs a list. For example: eir codes units --search hour")
		}
		q.Set("search", a.search)
	}
	var got listOf[code]
	if code, done := a.get("/codes"+which, q, &got); done {
		return code
	}
	var rows [][]string
	for _, c := range got.Data {
		if which == "" {
			rows = append(rows, []string{c.Code, c.Name, fmt.Sprint(c.Count)})
		} else {
			rows = append(rows, []string{c.Code, c.Name})
		}
	}
	if len(rows) == 0 {
		fmt.Fprintln(a.out, "No codes match.")
	}
	a.table(rows)
	return exitOK
}

// identifiers has one action, as in the API: check.
func (a *app) identifiers(args []string) int {
	if len(args) < 3 || args[0] != "check" {
		return a.fail("For example: eir identifiers check iban \"DE75 5121 0800 1245 1261 99\"")
	}
	body, _ := json.Marshal(map[string]string{"type": strings.ToLower(args[1]), "value": strings.Join(args[2:], " ")})
	var res struct {
		Type    string `json:"type"`
		Value   string `json:"value"`
		Valid   bool   `json:"valid"`
		Checked string `json:"checked"`
		Message string `json:"message"`
	}
	raw, err := a.api.call("POST", "/api/v1/identifiers/check", "application/json", bytes.NewReader(body), &res)
	if err != nil {
		var e *apiError
		if errors.As(err, &e) && a.asJSON && len(e.Raw) > 0 {
			a.printRaw(e.Raw)
			return exitFailed
		}
		return a.fail("%s", clean(err.Error()))
	}
	if a.asJSON {
		a.printRaw(raw)
	} else if res.Valid {
		fmt.Fprintf(a.out, "%s %s %s  %s\n", a.green("✓"), clean(res.Type), a.bold(clean(res.Value)), a.dim("well formed ("+clean(res.Checked)+" tested)"))
	} else {
		fmt.Fprintf(a.out, "%s %s %s\n    %s\n", a.red("✗"), clean(res.Type), a.bold(clean(res.Value)), clean(res.Message))
	}
	if !res.Valid {
		return exitInvalid
	}
	return exitOK
}
