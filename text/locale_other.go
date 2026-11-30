//go:build !windows

package text

// SystemLocale has no source beyond the environment outside Windows.
func SystemLocale() string { return "" }
