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

type converted struct {
	XML    string `json:"xml"`
	PDF    []byte `json:"pdf"` // base64 in the answer; only for the format zugferd
	Totals struct {
		Net string `json:"net"`
		VAT string `json:"vat"`
		Due string `json:"due"`
	} `json:"totals"`
	Warnings []finding `json:"warnings"`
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
		Timeout: 60 * time.Second,
		// The key must not follow a redirect to another address.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (c *client) call(method, path, contentType string, body io.Reader, into any) (json.RawMessage, error) {
	req, err := http.NewRequest(method, c.base+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "eir/"+version)
	req.Header.Set("Accept", "application/json")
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
	if err := json.Unmarshal(data, into); err != nil {
		return nil, fmt.Errorf("the API's answer can't be read: %w", err)
	}
	return data, nil
}

func (c *client) validate(path string) (json.RawMessage, *report, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	if info.Size() > maxFile {
		return nil, nil, fmt.Errorf("the file is larger than 10 MB")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", filepath.Base(path))
	if err != nil {
		return nil, nil, err
	}
	part.Write(data)
	form.Close()
	rep := &report{}
	raw, err := c.call("POST", "/api/v1/validate", form.FormDataContentType(), &body, rep)
	return raw, rep, err
}

func (c *client) convert(data []byte) (json.RawMessage, *converted, error) {
	res := &converted{}
	raw, err := c.call("POST", "/api/v1/convert", "application/json", bytes.NewReader(data), res)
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
