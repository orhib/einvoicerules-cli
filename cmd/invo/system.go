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
	return filepath.Join(dir, "invo", "key"), nil
}

// loadKey prefers INVO_KEY. A missing file only means that nobody has logged in.
func loadKey() (string, error) {
	if k := strings.TrimSpace(os.Getenv("INVO_KEY")); k != "" {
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
			// "de_AT.UTF-8" and "de" are German; "C.UTF-8" is no language.
			code := strings.ToLower(s)
			if i := strings.IndexAny(code, "_.@-"); i >= 0 {
				code = code[:i]
			}
			if translations[code] != nil {
				return code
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
	"%d elements of the file have no place in this JSON. Add --json to see them.":   "%d Elemente der Datei haben in diesem JSON keinen Platz. Mit --json sehen Sie sie.",
	"Read from the pages and checked: the lines add up to the printed totals.":      "Aus den Seiten gelesen und geprüft: Die Positionen ergeben die gedruckten Summen.",
	"Read from the pages. Compare it with the original before you use it.":          "Aus den Seiten gelesen. Vergleichen Sie die Daten vor der Verwendung mit dem Original.",
	"Compare with the original: %s":                                                 "Mit dem Original vergleichen: %s",
	"Get a free key at %s/account, then paste it here.":                             "Einen kostenlosen API-Key erhalten Sie unter %s/de/account. Fügen Sie ihn hier ein.",
	"API key (not shown while you paste): ":                                         "API-Key (wird beim Einfügen nicht angezeigt): ",
	"No key entered.":                                                               "Kein API-Key eingegeben.",
	"Key saved in %s. You have %d of %d documents left this month.":                 "Der API-Key ist in %s gespeichert. In diesem Monat sind noch %d von %d Dokumenten übrig.",
	"The saved key is removed from this computer.":                                  "Der gespeicherte API-Key wurde von diesem Computer entfernt.",
	"No API key saved. Run \"invo login\" first.":                                    "Es ist kein API-Key gespeichert. Führen Sie zuerst „invo login“ aus.",
	"Plan %s: %d of %d documents used this month, %d left.":                         "Tarif %s: %d von %d Dokumenten in diesem Monat genutzt, %d übrig.",
}

var french = map[string]string{
	"no errors":   "aucune erreur",
	"%d error":    "%d erreur",
	"%d errors":   "%d erreurs",
	"%d warning":  "%d avertissement",
	"%d warnings": "%d avertissements",
	"(%d places)": "(%d endroits)",
	"Fix:":        "Correction :",
	"JSON field:": "Champ JSON :",
	"%d files: %d without errors, %d with errors, %d not checked":                   "%d fichiers : %d sans erreur, %d avec des erreurs, %d non contrôlés",
	"%d of %d files were not checked.":                                              "%d fichiers sur %d n'ont pas été contrôlés.",
	"%s already exists. Use --force to overwrite it, or -o to choose another name.": "%s existe déjà. Utilisez --force pour l'écraser, ou -o pour choisir un autre nom.",
	"Net %s, VAT %s, amount due %s":                                                 "HT %s, TVA %s, net à payer %s",
	"%d elements of the file have no place in this JSON. Add --json to see them.":   "%d éléments du fichier n'ont pas de place dans ce JSON. Ajoutez --json pour les voir.",
	"Read from the pages and checked: the lines add up to the printed totals.":      "Lu à partir des pages et vérifié : les lignes donnent les totaux imprimés.",
	"Read from the pages. Compare it with the original before you use it.":          "Lu à partir des pages. Comparez avec l'original avant de l'utiliser.",
	"Compare with the original: %s":                                                 "À comparer avec l'original : %s",
	"Get a free key at %s/account, then paste it here.":                             "Obtenez une API key gratuite sur %s/fr/account, puis collez-la ici.",
	"API key (not shown while you paste): ":                                         "API key (non affichée pendant que vous la collez) : ",
	"No key entered.":                                                               "Aucune API key saisie.",
	"Key saved in %s. You have %d of %d documents left this month.":                 "API key enregistrée dans %s. Il vous reste %d documents sur %d ce mois-ci.",
	"The saved key is removed from this computer.":                                  "L'API key enregistrée a été supprimée de cet ordinateur.",
	"No API key saved. Run \"invo login\" first.":                                    "Aucune API key enregistrée. Lancez d'abord « invo login ».",
	"Plan %s: %d of %d documents used this month, %d left.":                         "Formule %s : %d documents sur %d utilisés ce mois-ci, %d restants.",
}

var polish = map[string]string{
	"no errors":   "brak błędów",
	"%d error":    "%d błąd",
	"%d errors":   "liczba błędów: %d",
	"%d warning":  "%d ostrzeżenie",
	"%d warnings": "liczba ostrzeżeń: %d",
	"(%d places)": "(liczba miejsc: %d)",
	"Fix:":        "Jak poprawić:",
	"JSON field:": "Pole JSON:",
	"%d files: %d without errors, %d with errors, %d not checked":                   "Pliki: %d, bez błędów: %d, z błędami: %d, niesprawdzone: %d",
	"%d of %d files were not checked.":                                              "Niesprawdzone pliki: %d z %d.",
	"%s already exists. Use --force to overwrite it, or -o to choose another name.": "Plik %s już istnieje. Użyj --force, aby go nadpisać, lub -o, aby wybrać inną nazwę.",
	"Net %s, VAT %s, amount due %s":                                                 "Netto %s, VAT %s, do zapłaty %s",
	"%d elements of the file have no place in this JSON. Add --json to see them.":   "Elementy pliku bez miejsca w tym JSON: %d. Dodaj --json, aby je zobaczyć.",
	"Read from the pages and checked: the lines add up to the printed totals.":      "Odczytano ze stron i sprawdzono: pozycje dają wydrukowane sumy.",
	"Read from the pages. Compare it with the original before you use it.":          "Odczytano ze stron. Przed użyciem porównaj z oryginałem.",
	"Compare with the original: %s":                                                 "Porównaj z oryginałem: %s",
	"Get a free key at %s/account, then paste it here.":                             "Bezpłatny API key otrzymasz na %s/pl/account. Wklej go tutaj.",
	"API key (not shown while you paste): ":                                         "API key (niewidoczny podczas wklejania): ",
	"No key entered.":                                                               "Nie podano API key.",
	"Key saved in %s. You have %d of %d documents left this month.":                 "API key zapisano w %s. Pozostałe dokumenty w tym miesiącu: %d z %d.",
	"The saved key is removed from this computer.":                                  "Zapisany API key usunięto z tego komputera.",
	"No API key saved. Run \"invo login\" first.":                                    "Brak zapisanego API key. Najpierw uruchom „invo login”.",
	"Plan %s: %d of %d documents used this month, %d left.":                         "Plan %s: wykorzystane dokumenty w tym miesiącu: %d z %d, pozostało: %d.",
}

// Languages other than English. Texts without a translation stay in English.
var translations = map[string]map[string]string{"de": german, "fr": french, "pl": polish}

func (a *app) t(s string) string {
	if a.api != nil {
		if tr, ok := translations[a.api.lang][s]; ok {
			return tr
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
