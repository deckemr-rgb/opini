package main

import "testing"

func TestIzinDown(t *testing.T) {
	cases := []struct {
		args []string
		env  string
		want bool
	}{
		{nil, "", false},
		{[]string{"--yes-i-know"}, "", false},
		{nil, "1", false},
		{[]string{"--yes-i-know"}, "0", false},
		{[]string{"--yes-i-know"}, "1", true},
	}
	for _, c := range cases {
		if got := izinDown(c.args, c.env); got != c.want {
			t.Errorf("izinDown(%v,%q)=%v, mau %v", c.args, c.env, got, c.want)
		}
	}
}
