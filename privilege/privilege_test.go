package privilege

import (
	"errors"
	"testing"
)

func TestElevation(t *testing.T) {
	only := func(tools ...string) func(string) (string, error) {
		return func(name string) (string, error) {
			for _, tool := range tools {
				if tool == name {
					return "/usr/bin/" + name, nil
				}
			}
			return "", errors.New("not found")
		}
	}
	if prefix, err := Elevation(only("sudo", "doas")); err != nil || len(prefix) != 1 || prefix[0] != "sudo" {
		t.Errorf("with sudo = %v, %v", prefix, err)
	}
	if prefix, err := Elevation(only("doas")); err != nil || len(prefix) != 1 || prefix[0] != "doas" {
		t.Errorf("with doas = %v, %v", prefix, err)
	}
	if _, err := Elevation(only()); !errors.Is(err, ErrNoElevationTool) {
		t.Errorf("without tools error = %v, want ErrNoElevationTool", err)
	}
}
