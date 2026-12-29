package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxFile = 10 << 20

type client struct {
	base, key, lang string
	http            *http.Client
}

type finding struct {
	Rule     string `json:"rule"`
	Severity string `json:"severity"`
	Title    string `json:"title"`
	Fix      string `json:"fix"`
	RuleURL  string `json:"rule_url"`
	Field    string `json:"field"`
}

type report struct {
	Profiles []struct {
		Name string `json:"name"`
	} `json:"profiles"`
	ErrorCount   int       `json:"error_count"`
	WarningCount int       `json:"warning_count"`
	Findings     []finding `json:"findings"`
}

// pageInfo says how far an invoice read from its pages (a PDF without XML, a scan, photos) can be trusted.
type pageInfo struct {
	Level    string   `json:"level"` // checked or review
	Review   []string `json:"review"`
	Problems []string `json:"problems"`
}

type converted struct {
	Read struct {
		Page *pageInfo `json:"scan"`
	} `json:"-"` // filled by convertFile from the read step
	XML    string `json:"xml"`
	PDF    []byte `json:"pdf"` // base64 in the answer; only for the format zugferd
	Totals struct {
		Net string `json:"net"`
		VAT string `json:"vat"`
		Due string `json:"due"`
	} `json:"totals"`
	Warnings []finding `json:"warnings"`
}

type readResult struct {
	Invoice      json.RawMessage `json:"invoice"`
	NotReadCount int             `json:"not_read_count"`
	Page         *pageInfo       `json:"scan"` // only when the pages were read
}

type ruleInfo struct {
	ID      string `json:"id"`
	Slug    string `json:"slug"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Fix     string `json:"fix"`
	English bool   `json:"english"`
}

type usageInfo struct {
	Plan      string `json:"plan"`
	Used      int    `json:"used"`
	Quota     int    `json:"quota"`
	Remaining int    `json:"remaining"`
}

// apiError is an answer of the API with a status other than 200.
type apiError struct {
	Status   int             `json:"-"`
	Raw      json.RawMessage `json:"-"`
	Message  string          `json:"message"`
	Problems []struct {
		Field   string `json:"field"`
		Message string `json:"message"`
	} `json:"problems"`
	Findings []finding `json:"findings"`
}

func (e *apiError) Error() string { return e.Message }

type networkError struct{ err error }

func (e *networkError) Error() string { return "No connection to the API: " + e.err.Error() }

func newClient(key, lang string) *client {
	base := strings.TrimRight(os.Getenv("EIR_API_URL"), "/")
	if base == "" {
		base = "https://einvoicerules.com"
	}
	return &client{base: base, key: key, lang: lang, http: &http.Client{
		Timeout: 150 * time.Second, // reading an invoice from its pages takes a while
		// The key must not follow a redirect to another address.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (c *client) call(method, path, contentType string, body io.Reader, into any) (json.RawMessage, error) {
	data, err := c.do(method, path, contentType, "application/json", body)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, into); err != nil {
		return nil, fmt.Errorf("the API's answer can't be read: %w", err)
	}
	return data, nil
}

// do sends one request and returns the body of a 200 answer as it is.
func (c *client) do(method, path, contentType, accept string, body io.Reader) ([]byte, error) {
	req, err := http.NewRequest(method, c.base+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "eir/"+version)
	req.Header.Set("Accept", accept)
	req.Header.Set("Accept-Language", c.lang)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if c.key != "" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, &networkError{err}
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if err != nil {
		return nil, &networkError{err}
	}
	if res.StatusCode != http.StatusOK {
		e := &apiError{}
		if json.Unmarshal(data, e) == nil {
			e.Raw = data
		}
		e.Status = res.StatusCode
		if e.Message == "" {
			e.Message = fmt.Sprintf("The API answered with status %d. Try again later.", res.StatusCode)
		}
		return nil, e
	}
	return data, nil
}

// fileForm puts a file of up to 10 MB and extra fields into a form.
func fileForm(path string, fields map[string]string) (*bytes.Buffer, string, error) {
	return filesForm([]string{path}, fields)
}

// filesForm puts files of up to 10 MB each into the field file. Several are the pages of one invoice, in their order.
func filesForm(paths []string, fields map[string]string) (*bytes.Buffer, string, error) {
	body := &bytes.Buffer{}
	form := multipart.NewWriter(body)
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			return nil, "", err
		}
		if info.Size() > maxFile {
			return nil, "", fmt.Errorf("the file is larger than 10 MB")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, "", err
		}
		part, err := form.CreateFormFile("file", filepath.Base(path))
		if err != nil {
			return nil, "", err
		}
		part.Write(data)
	}
	for k, v := range fields {
		form.WriteField(k, v)
	}
	form.Close()
	return body, form.FormDataContentType(), nil
}

// validate checks an e-invoice file, with the rules of today or of the day rulesAt (YYYY-MM-DD).
func (c *client) validate(path, rulesAt string) (json.RawMessage, *report, error) {
	if strings.EqualFold(filepath.Ext(path), ".json") {
		return nil, nil, fmt.Errorf("validate takes an e-invoice file (XML or PDF). Invoice JSON is checked when you create from it: eir create %s", filepath.Base(path))
	}
	body, kind, err := fileForm(path, nil)
	if err != nil {
		return nil, nil, err
	}
	target := "/api/v1/validate"
	if rulesAt != "" {
		target += "?rules_at=" + url.QueryEscape(rulesAt)
	}
	rep := &report{}
	raw, err := c.call("POST", target, kind, body, rep)
	return raw, rep, err
}

// read returns the data of an e-invoice as JSON.
// Several paths are images of the pages of one invoice. source is auto, xml or page; empty leaves it to the API.
func (c *client) read(paths []string, source string) (json.RawMessage, *readResult, error) {
	body, kind, err := filesForm(paths, nil)
	if err != nil {
		return nil, nil, err
	}
	target := "/api/v1/invoices/read"
	if source != "" {
		target += "?source=" + url.QueryEscape(source)
	}
	res := &readResult{}
	raw, err := c.call("POST", target, kind, body, res)
	return raw, res, err
}

// render returns an e-invoice as a page a person can read: a PDF with the XML attached.
func (c *client) render(path string) ([]byte, error) {
	body, kind, err := fileForm(path, nil)
	if err != nil {
		return nil, err
	}
	return c.do("POST", "/api/v1/invoices/render", kind, "application/pdf", body)
}

// convertFile turns an existing file into another format, in two calls: read it, then create the invoice of the answer in the new format.
// The answer is the one of create, with what the read step found added as "read".
func (c *client) convertFile(paths []string, format, syntax, source string) (json.RawMessage, *converted, error) {
	was, got, err := c.read(paths, source)
	if err != nil {
		return nil, nil, err
	}
	inv := map[string]json.RawMessage{}
	if err := json.Unmarshal(got.Invoice, &inv); err != nil {
		return nil, nil, fmt.Errorf("the read answer has no invoice: %v", err)
	}
	delete(inv, "syntax") // a new format is written in its own default syntax, unless one is named
	inv["format"], _ = json.Marshal(format)
	if syntax != "" {
		inv["syntax"], _ = json.Marshal(syntax)
	}
	data, _ := json.Marshal(inv)
	raw, res, err := c.create(data)
	if err != nil {
		return nil, nil, err
	}
	res.Read.Page = got.Page
	var read, out map[string]json.RawMessage
	if json.Unmarshal(was, &read) == nil && json.Unmarshal(raw, &out) == nil {
		delete(read, "invoice")
		out["read"], _ = json.Marshal(read)
		if merged, err := json.Marshal(out); err == nil {
			raw = merged
		}
	}
	return raw, res, nil
}

// create makes an e-invoice from invoice JSON.
func (c *client) create(data []byte) (json.RawMessage, *converted, error) {
	res := &converted{}
	raw, err := c.call("POST", "/api/v1/invoices/create", "application/json", bytes.NewReader(data), res)
	return raw, res, err
}

func (c *client) rule(id string) (json.RawMessage, *ruleInfo, error) {
	r := &ruleInfo{}
	raw, err := c.call("GET", "/api/v1/rules/"+url.PathEscape(id), "", nil, r)
	return raw, r, err
}

func (c *client) usage() (json.RawMessage, *usageInfo, error) {
	u := &usageInfo{}
	raw, err := c.call("GET", "/api/v1/usage", "", nil, u)
	return raw, u, err
}
