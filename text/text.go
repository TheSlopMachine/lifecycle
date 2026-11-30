// Package text translates the text a program prints for a person: help,
// errors and status lines. The framework and the program register their
// catalogs into one process-wide translator, so both speak one language.
// Machine-read output (JSON, configuration names, flags) stays untranslated.
package text

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// Language is a language code: "en", "ru".
type Language string

// Supported language codes of the framework catalog.
const (
	English Language = "en"
	Russian Language = "ru"
)

// Catalog maps languages to messages by key. English is the fallback of
// every key.
type Catalog map[Language]map[string]string

var state struct {
	mutex    sync.RWMutex
	language Language
	catalogs []Catalog
}

// Framework is the catalog of the framework's own text. Its keys start
// with "lifecycle.".
var Framework = Catalog{English: frameworkEnglish, Russian: frameworkRussian}

func init() {
	state.language = English
	state.catalogs = []Catalog{Framework}
}

// Register adds the catalogs of a program to the process translator. A
// catalog registered again is skipped. A key registered twice keeps the
// first text.
func Register(catalogs ...Catalog) {
	state.mutex.Lock()
	defer state.mutex.Unlock()
	for _, catalog := range catalogs {
		if !slices.ContainsFunc(state.catalogs, func(registered Catalog) bool { return sameCatalog(registered, catalog) }) {
			state.catalogs = append(state.catalogs, catalog)
		}
	}
}

// sameCatalog reports whether two catalogs are one map.
func sameCatalog(first, second Catalog) bool {
	return reflect.ValueOf(first).UnsafePointer() == reflect.ValueOf(second).UnsafePointer()
}

// Use selects the output language.
func Use(language Language) {
	state.mutex.Lock()
	defer state.mutex.Unlock()
	state.language = language
}

// Current returns the selected language.
func Current() Language {
	state.mutex.RLock()
	defer state.mutex.RUnlock()
	return state.language
}

// Supported reports whether every registered catalog has language.
func Supported(language Language) bool {
	state.mutex.RLock()
	defer state.mutex.RUnlock()
	if len(state.catalogs) == 0 {
		return language == English
	}
	for _, catalog := range state.catalogs {
		if _, found := catalog[language]; !found {
			return false
		}
	}
	return true
}

// Lookup returns the unformatted text for key in the current language,
// else in English.
func Lookup(key string) (string, bool) {
	state.mutex.RLock()
	defer state.mutex.RUnlock()
	for _, language := range []Language{state.language, English} {
		for _, catalog := range state.catalogs {
			if message, found := catalog[language][key]; found {
				return message, true
			}
		}
	}
	return "", false
}

// T returns the text for key formatted with arguments. A key missing
// everywhere returns the key itself, so a missing translation shows up
// instead of vanishing.
func T(key string, arguments ...any) string {
	message, found := Lookup(key)
	if !found {
		return key
	}
	if len(arguments) == 0 {
		return message
	}
	return fmt.Sprintf(message, arguments...)
}

// Wrap returns err prefixed with the text for key.
func Wrap(err error, key string, arguments ...any) error {
	return fmt.Errorf("%s: %w", T(key, arguments...), err)
}

// Detect picks the output language. The variable wins, then the first
// non-empty of LC_ALL, LC_MESSAGES and LANG, then the system locale. The
// code before "_", ".", "@" or "-" names the language. A language without
// a catalog in every registered catalog gives English, and so do C and
// POSIX.
func Detect(variable string, lookup func(string) string, systemLocale string) Language {
	locale := systemLocale
	for _, name := range []string{variable, "LC_ALL", "LC_MESSAGES", "LANG"} {
		if value := strings.TrimSpace(lookup(name)); value != "" {
			locale = value
			break
		}
	}
	code := strings.ToLower(strings.TrimSpace(locale))
	if cut := strings.IndexAny(code, "_.@-"); cut >= 0 {
		code = code[:cut]
	}
	if code == "" || !Supported(Language(code)) {
		return English
	}
	return Language(code)
}

var verbPattern = regexp.MustCompile(`%(\[[0-9]+\])?[-+# 0-9.]*[a-zA-Z]`)

// Verify checks that every language of catalog has the keys of English and
// the same format verbs in each message.
func Verify(catalog Catalog) error {
	english, found := catalog[English]
	if !found {
		return fmt.Errorf("catalog has no %s messages", English)
	}
	var problems []string
	for language, messages := range catalog {
		if language == English {
			continue
		}
		for key, message := range english {
			translated, found := messages[key]
			if !found {
				problems = append(problems, fmt.Sprintf("%s: missing %s", language, key))
				continue
			}
			first := verbPattern.FindAllString(message, -1)
			second := verbPattern.FindAllString(translated, -1)
			slices.Sort(first)
			slices.Sort(second)
			if !slices.Equal(first, second) {
				problems = append(problems, fmt.Sprintf("%s: %s verbs %v, English %v", language, key, second, first))
			}
		}
		for key := range messages {
			if _, found := english[key]; !found {
				problems = append(problems, fmt.Sprintf("%s: %s is not in English", language, key))
			}
		}
	}
	if len(problems) > 0 {
		slices.Sort(problems)
		return fmt.Errorf("catalog problems:\n%s", strings.Join(problems, "\n"))
	}
	return nil
}
