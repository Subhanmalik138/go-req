package main

import (
	"reflect"
	"testing"
)

func TestReorderArgs(t *testing.T) {
	cases := []struct {
		in   []string
		want []string
	}{
		{[]string{"http://x"}, []string{"http://x"}},
		{[]string{"-v", "http://x"}, []string{"-v", "http://x"}},
		{[]string{"http://x", "-v"}, []string{"-v", "http://x"}},
		{[]string{"http://x", "--fail", "-v"}, []string{"--fail", "-v", "http://x"}},
		{[]string{"-d", `{"a":1}`, "http://x", "--json"}, []string{"-d", `{"a":1}`, "--json", "http://x"}},
		{[]string{"http://x", "-H", "A: 1", "-H", "B: 2"}, []string{"-H", "A: 1", "-H", "B: 2", "http://x"}},
		{[]string{"--timeout=5s", "http://x"}, []string{"--timeout=5s", "http://x"}},
		{[]string{"http://x", "--", "--fail"}, []string{"http://x", "--", "--fail"}},
		{[]string{"-d", "-weird", "http://x"}, []string{"-d", "-weird", "http://x"}},
	}
	for _, c := range cases {
		if got := reorderArgs(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("reorderArgs(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}
