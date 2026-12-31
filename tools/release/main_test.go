package main

import "testing"

func TestSection(t *testing.T) {
	text := "# Changes\r\n\r\n## 0.2.0\r\n\r\n- Two\r\n\r\n## 0.1.0\r\n\r\n- One\r\n### More\r\n- Too\r\n"
	for v, want := range map[string]string{"0.2.0": "- Two\n", "0.1.0": "- One\n### More\n- Too\n"} {
		if got, err := section(text, v); got != want || err != nil {
			t.Errorf("%s: %q %v", v, got, err)
		}
	}
	if _, err := section(text, "0.3.0"); err == nil {
		t.Error("no notes, but no error")
	}
}
