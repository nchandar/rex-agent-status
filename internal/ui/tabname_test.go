package ui

import (
	"testing"

	"github.com/nchandar/rex-agent-status/internal/model"
)

const testHome = "/Users/alice"

func TestAgentTitleDropsMeaninglessTitles(t *testing.T) {
	cases := []struct {
		name string
		a    model.Agent
		want string
	}{
		{"user label wins over the title", model.Agent{WindowLabel: "build slice 1", Title: "Herder plugin research"}, "build slice 1"},
		{"title when the label is Rex's default", model.Agent{WindowLabel: "Window 6cf52bdf", Title: "Herder plugin research and plan for Rex"}, "Herder plugin research and plan for Rex"},
		{"title when the label is unknown", model.Agent{Title: "fix login bug"}, "fix login bug"},
		{"tab still carries the label", model.Agent{Tab: "build slice 1"}, "build slice 1"},
		{"default label with no title names nothing", model.Agent{WindowLabel: "Window 6cf52bdf", Harness: "claude-code"}, ""},
		{"a default window label used as a title", model.Agent{Title: "Window 4458de3f"}, ""},
		{"cwd basename alone", model.Agent{Title: "alice", Cwd: testHome}, ""},
		{"pi title repeats the home folder", model.Agent{Title: "π - alice", Cwd: testHome}, ""},
		{"claude title repeats the cwd folder", model.Agent{Title: "claude - viewy", Cwd: "~/git-projects/viewy"}, ""},
		{"bare cwd folder", model.Agent{Title: "viewy", Cwd: "~/git-projects/viewy"}, ""},
		{"hostname title repeats the cwd folder", model.Agent{Title: "niranjans-mac-mini: viewy", Cwd: "~/git-projects/viewy"}, ""},
		{"home folder name alone", model.Agent{Title: "alice", Cwd: "~/dev-kit"}, ""},
		{"a folder that is not the cwd stays", model.Agent{Title: "π - other", Cwd: "~/git-projects/viewy"}, "π - other"},
		{"hostile title sanitized", model.Agent{Title: "a\x1b[31mb\nc\u202e"}, "ab c"},
		{"empty title names nothing", model.Agent{}, ""},
	}
	for _, c := range cases {
		if got := AgentTitle(c.a, testHome); got != c.want {
			t.Fatalf("%s: AgentTitle = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestAgentNameFallsBackToTheHarness(t *testing.T) {
	a := model.Agent{WindowLabel: "Window 6cf52bdf", Harness: "claude-code", Cwd: testHome, Title: "alice"}
	if got := AgentName(a, testHome); got != "claude-code" {
		t.Fatalf("AgentName = %q, want the harness", got)
	}
	a.Title = "Herder plugin research"
	if got := AgentName(a, testHome); got != "Herder plugin research" {
		t.Fatalf("AgentName = %q, want the title", got)
	}
}
