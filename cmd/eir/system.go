package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"

	"golang.org/x/term"
)

// expand turns folders and patterns into the XML and PDF files they contain.
func expand(paths []string) ([]string, error) {
	var files []string
	seen := map[string]bool{}
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			files = append(files, p)
		}
	}
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil && strings.ContainsAny(p, "*?[") { // Windows shells don't expand patterns
			matches, globErr := filepath.Glob(p)
			if globErr != nil || len(matches) == 0 {
				return nil, fmt.Errorf("no files match %s", clean(p))
			}
			for _, m := range matches {
				if i, err := os.Stat(m); err == nil && !i.IsDir() {
					add(m)
				}
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			add(p)
			continue
		}
		err = filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && path != p && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			ext := strings.ToLower(filepath.Ext(path))
			if d.Type().IsRegular() && (ext == ".xml" || ext == ".pdf") {
				add(path)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}

func keyPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "eir", "key"), nil
}

// loadKey prefers EIR_KEY. A missing file only means that nobody has logged in.
func loadKey() (string, error) {
	if k := strings.TrimSpace(os.Getenv("EIR_KEY")); k != "" {
		return k, nil
	}
	path, err := keyPath()
	if err != nil {
		return "", nil // no home folder, as in some containers
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return strings.TrimSpace(string(b)), err
}

func saveKey(key string) (string, error) {
	path, err := keyPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(key+"\n"), 0o600); err != nil {
		return "", err
	}
	return path, os.Chmod(path, 0o600)
}

func deleteKey() error {
	path, err := keyPath()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func systemLang() string {
	for _, v := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if s := os.Getenv(v); s != "" {
			if strings.HasPrefix(strings.ToLower(s), "de") {
				return "de"
			}
			return "en"
		}
	}
	return "en"
}

func useColour(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok || os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" || !term.IsTerminal(int(f.Fd())) {
		return false
	}
	// The old Windows console prints colour codes as text.
	return runtime.GOOS != "windows" || os.Getenv("WT_SESSION") != "" || os.Getenv("TERM") != ""
}

// clean removes control characters, so text from a file or the network can't control the terminal.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

func (a *app) paint(code, s string) string {
	if !a.colour {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}
func (a *app) red(s string) string    { return a.paint("31", s) }
func (a *app) green(s string) string  { return a.paint("32", s) }
func (a *app) yellow(s string) string { return a.paint("33", s) }
func (a *app) bold(s string) string   { return a.paint("1", s) }
func (a *app) dim(s string) string    { return a.paint("2", s) }

// wrap prints text in lines of at most 96 characters.
func (a *app) wrap(text, indent string) {
	line := indent
	for _, word := range strings.Fields(text) {
		if len([]rune(line))+len([]rune(word)) > 95 && line != indent {
			fmt.Fprintln(a.out, strings.TrimRight(line, " "))
			line = indent
		}
		line += word + " "
	}
	fmt.Fprintln(a.out, strings.TrimRight(line, " "))
}

var german = map[string]string{
	"no errors":   "keine Fehler",
	"%d error":    "%d Fehler",
	"%d errors":   "%d Fehler",
	"%d warning":  "%d Warnung",
	"%d warnings": "%d Warnungen",
	"(%d places)": "(%d Fundstellen)",
	"Fix:":        "Behebung:",
	"JSON field:": "JSON-Feld:",
	"%d files: %d without errors, %d with errors, %d not checked":                   "%d Dateien: %d ohne Fehler, %d mit Fehlern, %d nicht geprüft",
	"%d of %d files were not checked.":                                              "%d von %d Dateien wurden nicht geprüft.",
	"%s already exists. Use --force to overwrite it, or -o to choose another name.": "%s gibt es schon. Mit --force überschreiben Sie die Datei, mit -o wählen Sie einen anderen Namen.",
	"Net %s, VAT %s, amount due %s":                                                 "Netto %s, USt %s, fälliger Betrag %s",
	"Get a free key at %s/account, then paste it here.":                             "Einen kostenlosen Schlüssel erhalten Sie unter %s/de/account. Fügen Sie ihn hier ein.",
	"API key (not shown while you paste): ":                                         "API-Schlüssel (wird beim Einfügen nicht angezeigt): ",
	"No key entered.":                                                               "Kein Schlüssel eingegeben.",
	"Key saved in %s. You have %d of %d documents left this month.":                 "Der Schlüssel ist in %s gespeichert. In diesem Monat sind noch %d von %d Dokumenten übrig.",
	"The saved key is removed from this computer.":                                  "Der gespeicherte Schlüssel wurde von diesem Computer entfernt.",
	"No API key saved. Run \"eir login\" first.":                                    "Es ist kein API-Schlüssel gespeichert. Führen Sie zuerst „eir login“ aus.",
	"Plan %s: %d of %d documents used this month, %d left.":                         "Tarif %s: %d von %d Dokumenten in diesem Monat genutzt, %d übrig.",
}

func (a *app) t(s string) string {
	if a.api != nil && a.api.lang == "de" {
		if g, ok := german[s]; ok {
			return g
		}
	}
	return s
}

func (a *app) count(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf(a.t(one), n)
	}
	return fmt.Sprintf(a.t(many), n)
}
