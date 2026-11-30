package text

import (
	"errors"
	"strings"
	"testing"
)

func useCatalogs(t *testing.T, catalogs ...Catalog) {
	t.Helper()
	state.mutex.Lock()
	previousCatalogs, previousLanguage := state.catalogs, state.language
	state.catalogs, state.language = nil, English
	state.mutex.Unlock()
	Register(catalogs...)
	t.Cleanup(func() {
		state.mutex.Lock()
		state.catalogs, state.language = previousCatalogs, previousLanguage
		state.mutex.Unlock()
	})
}

var sample = Catalog{
	English: {"sample.stopped": "stopped (pid %d)", "sample.read": "read input"},
	Russian: {"sample.stopped": "остановлен (pid %d)", "sample.read": "чтение ввода"},
}

func lookupFrom(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

func TestDetect(t *testing.T) {
	useCatalogs(t, sample)
	cases := []struct {
		name   string
		values map[string]string
		system string
		want   Language
	}{
		{"russian LANG", map[string]string{"LANG": "ru_RU.UTF-8"}, "", Russian},
		{"english LANG", map[string]string{"LANG": "en_US.UTF-8"}, "", English},
		{"no variables", map[string]string{}, "", English},
		{"C locale", map[string]string{"LANG": "C"}, "", English},
		{"POSIX locale", map[string]string{"LANG": "POSIX"}, "", English},
		{"language without catalog", map[string]string{"LANG": "de_DE.UTF-8"}, "", English},
		{"variable wins", map[string]string{"HELLO_LANGUAGE": "en", "LANG": "ru_RU.UTF-8"}, "", English},
		{"variable russian", map[string]string{"HELLO_LANGUAGE": "ru", "LANG": "C"}, "", Russian},
		{"LC_ALL wins over LANG", map[string]string{"LC_ALL": "C", "LANG": "ru_RU.UTF-8"}, "", English},
		{"LC_MESSAGES before LANG", map[string]string{"LC_MESSAGES": "ru_RU", "LANG": "en_US"}, "", Russian},
		{"empty LC_ALL is skipped", map[string]string{"LC_ALL": "", "LANG": "ru_RU"}, "", Russian},
		{"system locale", map[string]string{}, "ru-RU", Russian},
		{"environment before system", map[string]string{"LANG": "en_US"}, "ru-RU", English},
		{"modifier", map[string]string{"LANG": "ru@euro"}, "", Russian},
		{"upper case", map[string]string{"LANG": "RU_RU"}, "", Russian},
	}
	for _, testCase := range cases {
		if got := Detect("HELLO_LANGUAGE", lookupFrom(testCase.values), testCase.system); got != testCase.want {
			t.Errorf("%s: Detect = %s, want %s", testCase.name, got, testCase.want)
		}
	}
}

func TestDetectNeedsEveryCatalog(t *testing.T) {
	useCatalogs(t, sample, Catalog{English: {"other.key": "other"}})
	if got := Detect("HELLO_LANGUAGE", lookupFrom(map[string]string{"LANG": "ru_RU"}), ""); got != English {
		t.Errorf("Detect = %s, want English when one catalog lacks Russian", got)
	}
}

func TestTranslateAndFallback(t *testing.T) {
	useCatalogs(t, sample, Catalog{English: {"other.key": "only English"}, Russian: {}})
	Use(Russian)
	if got := T("sample.stopped", 7); got != "остановлен (pid 7)" {
		t.Errorf("ru T = %q", got)
	}
	if got := T("other.key"); got != "only English" {
		t.Errorf("fallback T = %q, want English text", got)
	}
	Use(English)
	if got := T("sample.stopped", 7); got != "stopped (pid 7)" {
		t.Errorf("en T = %q", got)
	}
	if got := T("no.such.key"); got != "no.such.key" {
		t.Errorf("missing key = %q, want the key", got)
	}
}

func TestWrapKeepsCause(t *testing.T) {
	useCatalogs(t, sample)
	cause := errors.New("boom")
	wrapped := Wrap(cause, "sample.read")
	if !errors.Is(wrapped, cause) || wrapped.Error() != "read input: boom" {
		t.Errorf("Wrap = %v", wrapped)
	}
}

func TestFrameworkCatalog(t *testing.T) {
	if err := Verify(Framework); err != nil {
		t.Error(err)
	}
}

func TestVerify(t *testing.T) {
	if err := Verify(sample); err != nil {
		t.Errorf("Verify(sample) = %v", err)
	}
	broken := Catalog{
		English: {"a": "%d items", "b": "plain"},
		Russian: {"a": "%s штук", "c": "лишний"},
	}
	err := Verify(broken)
	if err == nil {
		t.Fatal("Verify(broken) succeeded")
	}
	for _, part := range []string{"ru: a verbs", "ru: missing b", "ru: c is not in English"} {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("Verify error %q lacks %q", err, part)
		}
	}
	if err := Verify(Catalog{Russian: {}}); err == nil {
		t.Error("Verify without English succeeded")
	}
}
