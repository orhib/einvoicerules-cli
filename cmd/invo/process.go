package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// A saved process: a named list of the core steps, run with one call.
type processInfo struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Steps       []json.RawMessage `json:"steps"`
	Takes       string            `json:"takes"` // what a run has to send: file or invoice
}

type processRun struct {
	Completed bool `json:"completed"`
	Steps     []struct {
		Step   string          `json:"step"`
		OK     bool            `json:"ok"`
		Status int             `json:"status"`
		Result json.RawMessage `json:"result"`
	} `json:"steps"`
	Skipped []string `json:"skipped"`
}

const processHelp = "invo process list | show <name> | save <process.json> | delete <name> | run <name> <file>..."

func (a *app) process(args []string) int {
	if len(args) == 0 {
		args = []string{"list"}
	}
	if a.api.key == "" {
		return a.fail("Processes belong to your account. Save your API key first: invo login")
	}
	switch cmd, rest := args[0], args[1:]; {
	case cmd == "list" && len(rest) == 0:
		return a.processList()
	case cmd == "show" && len(rest) == 1:
		raw, err := a.api.do("GET", "/v1/processes/"+url.PathEscape(rest[0]), "", "application/json", nil)
		if err != nil {
			return a.apiFailed(err)
		}
		return a.printRaw(raw)
	case cmd == "save" && len(rest) == 1:
		return a.processSave(rest[0])
	case cmd == "delete" && len(rest) == 1:
		if _, err := a.api.do("DELETE", "/v1/processes/"+url.PathEscape(rest[0]), "", "application/json", nil); err != nil {
			return a.apiFailed(err)
		}
		fmt.Fprintf(a.out, "%s %s deleted\n", a.green("✓"), a.bold(clean(rest[0])))
		return exitOK
	case cmd == "run" && len(rest) >= 2:
		return a.processRun(rest[0], rest[1:])
	}
	return a.fail("Usage: %s", processHelp)
}

// apiFailed prints an error of the API with its problems, or as JSON when asked.
func (a *app) apiFailed(err error) int {
	var e *apiError
	if !errors.As(err, &e) {
		return a.fail("%v", err)
	}
	if a.asJSON && len(e.Raw) > 0 {
		a.printRaw(e.Raw)
		return exitFailed
	}
	fmt.Fprintln(a.err, a.red(clean(e.Message)))
	for _, p := range e.Problems {
		fmt.Fprintf(a.err, "    %s: %s\n", a.bold(clean(p.Field)), clean(p.Message))
	}
	return exitFailed
}

func stepNames(steps []json.RawMessage) string {
	var names []string
	for _, raw := range steps {
		var s struct{ Step string }
		if json.Unmarshal(raw, &s) == nil {
			names = append(names, s.Step)
		}
	}
	return strings.Join(names, ", ")
}

func (a *app) processList() int {
	var res struct {
		Data []processInfo `json:"data"`
	}
	raw, err := a.api.call("GET", "/v1/processes", "", nil, &res)
	if err != nil {
		return a.apiFailed(err)
	}
	if a.asJSON {
		return a.printRaw(raw)
	}
	if len(res.Data) == 0 {
		fmt.Fprintln(a.out, "No processes saved. Save one with: invo process save process.json")
		return exitOK
	}
	for _, p := range res.Data {
		fmt.Fprintf(a.out, "%s  %s  (takes %s)\n", a.bold(clean(p.Name)), clean(stepNames(p.Steps)), map[bool]string{true: "invoice JSON", false: "a file"}[p.Takes == "invoice"])
		if p.Description != "" {
			fmt.Fprintf(a.out, "    %s\n", clean(p.Description))
		}
	}
	return exitOK
}

// processSave creates the process named in the file, or replaces the one that has that name.
func (a *app) processSave(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return a.fail("%v", err)
	}
	var def struct{ Name string }
	if err := json.Unmarshal(data, &def); err != nil || def.Name == "" {
		return a.fail("%s is not a process: it needs JSON with name and steps.", clean(path))
	}
	saved := &processInfo{}
	raw, err := a.api.call("PUT", "/v1/processes/"+url.PathEscape(def.Name), "application/json", bytes.NewReader(data), saved)
	var e *apiError
	if errors.As(err, &e) && e.Status == 404 { // not there yet
		raw, err = a.api.call("POST", "/v1/processes", "application/json", bytes.NewReader(data), saved)
	}
	if err != nil {
		return a.apiFailed(err)
	}
	if a.asJSON {
		return a.printRaw(raw)
	}
	fmt.Fprintf(a.out, "%s %s saved: %s\n", a.green("✓"), a.bold(clean(saved.Name)), clean(stepNames(saved.Steps)))
	return exitOK
}

// processRun sends the files (or invoice JSON) through a saved process and writes what its steps made:
// the e-invoice of create, the page of render; without either, the invoice data of read goes to standard output.
func (a *app) processRun(name string, paths []string) int {
	target := "/v1/processes/" + url.PathEscape(name) + "/run"
	var body *bytes.Buffer
	var kind string
	if len(paths) == 1 && strings.EqualFold(filepath.Ext(paths[0]), ".json") { // a process that starts with create
		if a.set != "" {
			return a.fail("--set goes with a file. In invoice JSON, write the fields into the JSON.")
		}
		data, err := os.ReadFile(paths[0])
		if err != nil {
			return a.fail("%v", err)
		}
		body, kind = bytes.NewBuffer(data), "application/json"
	} else {
		fields := map[string]string{}
		if a.set != "" {
			if !json.Valid([]byte(a.set)) {
				return a.fail("--set is not JSON. For example: --set '{\"buyer_reference\": \"04011000-12345-06\"}'")
			}
			fields["set"] = a.set
		}
		var err error
		if body, kind, err = filesForm(paths, fields); err != nil {
			return a.fail("%v", err)
		}
	}
	dir := filepath.Dir(paths[0])
	if a.output != "" {
		dir = a.output
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			return a.fail("-o names the folder to write into, and %s is not a folder.", clean(dir))
		}
	}
	run := &processRun{}
	raw, err := a.api.call("POST", target, kind, body, run)
	if err != nil {
		return a.apiFailed(err)
	}
	if a.asJSON {
		a.printRaw(raw)
		if run.Completed {
			return exitOK
		}
		return exitInvalid
	}
	stem := strings.TrimSuffix(filepath.Base(paths[0]), filepath.Ext(paths[0]))
	write := func(file string, data []byte) string {
		path := filepath.Join(dir, file)
		if _, err := os.Stat(path); err == nil && (!a.force || samePath(path, paths)) {
			if samePath(path, paths) {
				return a.red("not written: " + clean(path) + " is the file you sent. Use -o to write into another folder.")
			}
			return a.red(clean(path) + " already exists. Use --force to overwrite it, or -o to write into another folder.")
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return a.red(err.Error())
		}
		return a.bold(clean(path))
	}
	code, made := exitOK, false
	var invoice json.RawMessage
	for _, s := range run.Steps {
		mark, note := a.green("✓"), ""
		if !s.OK {
			mark = a.red("✗")
		}
		switch {
		case s.Step == "read" && s.OK:
			res := &readResult{}
			if json.Unmarshal(s.Result, res) == nil {
				invoice = res.Invoice
				a.printPage(res.Page)
			}
		case s.Step == "create" && s.OK:
			res := &created{}
			if json.Unmarshal(s.Result, res) == nil {
				made = true
				if len(res.PDF) > 0 {
					note = write(stem+".pdf", res.PDF)
				} else {
					note = write(stem+".xml", []byte(res.XML))
				}
				note += "  " + fmt.Sprintf(a.t("Net %s, VAT %s, amount due %s"), clean(res.Totals.Net), clean(res.Totals.VAT), clean(res.Totals.Due))
			}
		case s.Step == "render" && s.OK:
			var res struct {
				PDF string `json:"pdf"`
			}
			if json.Unmarshal(s.Result, &res) == nil {
				if page, err := base64.StdEncoding.DecodeString(res.PDF); err == nil {
					made = true
					note = write(stem+".page.pdf", page)
				}
			}
		case s.Step == "validate":
			rep := &report{}
			if json.Unmarshal(s.Result, rep) == nil && s.Status == 200 {
				note = fmt.Sprintf("%d errors, %d warnings", rep.ErrorCount, rep.WarningCount)
				if !s.OK {
					fmt.Fprintf(a.out, "%s %s  %s\n", mark, s.Step, note)
					a.printFindings(rep.Findings)
					code = exitInvalid
					continue
				}
			}
		}
		fmt.Fprintf(a.out, "%s %s  %s\n", mark, s.Step, note)
		if !s.OK && s.Status != 200 {
			e := &apiError{}
			json.Unmarshal(s.Result, e)
			fmt.Fprintln(a.out, "    "+a.red(clean(e.Message)))
			for _, p := range e.Problems {
				fmt.Fprintf(a.out, "    %s: %s\n", a.bold(clean(p.Field)), clean(p.Message))
			}
			a.printFindings(e.Findings)
			code = exitFailed
			if s.Status == 422 {
				code = exitInvalid
			}
		}
	}
	for _, name := range run.Skipped {
		fmt.Fprintf(a.out, "- %s  not run\n", name)
	}
	if run.Completed && !made && invoice != nil { // nothing was made: the data is the result
		var pretty bytes.Buffer
		if json.Indent(&pretty, invoice, "", "  ") == nil {
			pretty.WriteByte('\n')
			a.out.Write(pretty.Bytes())
		}
	}
	return code
}

func samePath(path string, paths []string) bool {
	for _, p := range paths {
		if a, err := filepath.Abs(p); err == nil {
			if b, err := filepath.Abs(path); err == nil && a == b {
				return true
			}
		}
	}
	return false
}
