package version

import "testing"

func TestParse(t *testing.T) {
	cases := []struct {
		text string
		want Version
	}{
		{"1.2", Version{1, 2, 0}},
		{"v1.2.3", Version{1, 2, 3}},
		{" V0.13.0 ", Version{0, 13, 0}},
		{"1. 2 .3", Version{1, 2, 3}},
	}
	for _, testCase := range cases {
		got, err := Parse(testCase.text)
		if err != nil || got != testCase.want {
			t.Errorf("Parse(%q) = %+v, %v, want %+v", testCase.text, got, err, testCase.want)
		}
	}
	for _, text := range []string{"", "dev", "1", "1.2.3.4", "1..2", "1.-2", "1.x"} {
		if _, err := Parse(text); err == nil {
			t.Errorf("Parse(%q) succeeded", text)
		}
	}
}

func TestString(t *testing.T) {
	if got := (Version{1, 2, 0}).String(); got != "1.2" {
		t.Errorf("String = %q, want 1.2", got)
	}
	if got := (Version{1, 2, 3}).String(); got != "1.2.3" {
		t.Errorf("String = %q, want 1.2.3", got)
	}
}

func TestCompare(t *testing.T) {
	cases := []struct {
		first, second Version
		want          int
	}{
		{Version{1, 2, 3}, Version{1, 2, 3}, 0},
		{Version{1, 2, 3}, Version{1, 2, 4}, -1},
		{Version{1, 3, 0}, Version{1, 2, 9}, 1},
		{Version{0, 9, 9}, Version{1, 0, 0}, -1},
		{Version{2, 0, 0}, Version{1, 9, 9}, 1},
	}
	for _, testCase := range cases {
		if got := testCase.first.Compare(testCase.second); got != testCase.want {
			t.Errorf("%v.Compare(%v) = %d, want %d", testCase.first, testCase.second, got, testCase.want)
		}
	}
}
