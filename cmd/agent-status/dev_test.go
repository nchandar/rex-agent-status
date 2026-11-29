package main

import "testing"

func TestResolveDev(t *testing.T) {
	cases := []struct {
		name string
		flag bool
		env  string
		want bool
	}{
		{"unset", false, "", false},
		{"zero", false, "0", false},
		{"one", false, "1", true},
		{"true", false, "true", true},
		{"garbage", false, "yes", false},
		{"uppercase", false, "TRUE", false},
		{"padded", false, " 1", false},
		{"flag only", true, "", true},
		{"flag over garbage", true, "nope", true},
		{"flag over zero", true, "0", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := resolveDev(c.flag, func(key string) string {
				if key != devEnv {
					t.Fatalf("read %q, want %q", key, devEnv)
				}
				return c.env
			})
			if got != c.want {
				t.Fatalf("resolveDev(%v, %q) = %v, want %v", c.flag, c.env, got, c.want)
			}
		})
	}
}

func TestExtractDev(t *testing.T) {
	cases := []struct {
		args []string
		rest []string
		dev  bool
	}{
		{nil, nil, false},
		{[]string{"run", "--dev"}, []string{"run"}, true},
		{[]string{"open", "--dev", "--tab"}, []string{"open", "--tab"}, true},
		{[]string{"run"}, []string{"run"}, false},
	}
	for _, c := range cases {
		rest, dev := extractDev(c.args)
		if dev != c.dev {
			t.Fatalf("extractDev(%v) dev = %v, want %v", c.args, dev, c.dev)
		}
		if len(rest) != len(c.rest) {
			t.Fatalf("extractDev(%v) rest = %v, want %v", c.args, rest, c.rest)
		}
		for i := range rest {
			if rest[i] != c.rest[i] {
				t.Fatalf("extractDev(%v) rest = %v, want %v", c.args, rest, c.rest)
			}
		}
	}
}

// TestPaneProgramCarriesDev proves an open --dev pane starts dev mode in the
// child process, which only sees the flag.
func TestPaneProgramCarriesDev(t *testing.T) {
	plain := paneProgram(false)
	dev := paneProgram(true)
	if len(dev) != len(plain)+1 {
		t.Fatalf("dev program %v, want one extra argument over %v", dev, plain)
	}
	if dev[len(dev)-1] != "--dev" {
		t.Fatalf("dev program %v does not end in --dev", dev)
	}
}
