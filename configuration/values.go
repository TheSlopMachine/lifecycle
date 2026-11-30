package configuration

// Source names where a resolved value comes from.
type Source string

const (
	SourceEnvironment Source = "environment"
	SourceFile        Source = "file"
	SourceDefault     Source = "default"
)

// Setting is one key with its resolved value.
type Setting struct {
	Definition Definition
	// Name is the prefixed name, as the file and the environment spell it.
	Name   string
	Value  string
	Source Source
}

// Values are the resolved settings of one instance, in schema order.
type Values struct {
	settings []Setting
	index    map[string]int
}

func newValues(settings []Setting) Values {
	index := make(map[string]int, len(settings))
	for position, setting := range settings {
		index[setting.Definition.Name()] = position
	}
	return Values{settings: settings, index: index}
}

// Settings returns every setting in schema order.
func (values Values) Settings() []Setting {
	return append([]Setting(nil), values.settings...)
}

// Lookup returns the setting of a short key name.
func (values Values) Lookup(name string) (Setting, bool) {
	position, found := values.index[name]
	if !found {
		return Setting{}, false
	}
	return values.settings[position], true
}
