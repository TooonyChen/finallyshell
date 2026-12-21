package config

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func quickGroupIDs(groups []*QuickGroup) []string {
	ids := make([]string, len(groups))
	for i, g := range groups {
		ids[i] = g.ID
	}
	return ids
}

func TestQuickGroupMove(t *testing.T) {
	for _, tc := range []struct {
		name, id, to string
		after, moved bool
		want         []string
	}{
		{"down before", "a", "c", false, true, []string{"b", "a", "c"}},
		{"down after", "a", "c", true, true, []string{"b", "c", "a"}},
		{"up before", "c", "a", false, true, []string{"c", "a", "b"}},
		{"up after", "c", "a", true, true, []string{"a", "c", "b"}},
		{"adjacent down", "a", "b", true, true, []string{"b", "a", "c"}},
		{"adjacent up", "b", "a", false, true, []string{"b", "a", "c"}},
		{"already before", "a", "b", false, false, []string{"a", "b", "c"}},
		{"already after", "b", "a", true, false, []string{"a", "b", "c"}},
		{"self before", "a", "a", false, false, []string{"a", "b", "c"}},
		{"self after", "a", "a", true, false, []string{"a", "b", "c"}},
		{"missing source", "gone", "a", false, false, []string{"a", "b", "c"}},
		{"missing target", "a", "gone", true, false, []string{"a", "b", "c"}},
		{"all source", "", "a", false, false, []string{"a", "b", "c"}},
		{"all target", "a", "", true, false, []string{"a", "b", "c"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := NewQuickCommands()
			// Duplicate names must still move by identity.
			q.Groups = []*QuickGroup{{ID: "a", Name: "Same"}, {ID: "b", Name: "Same"}, {ID: "c", Name: "Third"}}
			q.Commands = []*QuickCommand{{ID: "cmd", Group: "a", Text: "uptime", Enter: false}}
			groups, commands := slices.Clone(q.Groups), slices.Clone(q.Commands)
			before, _ := json.Marshal(q.Commands)
			if moved := q.MoveGroup(tc.id, tc.to, tc.after); moved != tc.moved {
				t.Fatalf("changed %v, want %v", moved, tc.moved)
			}
			if got := quickGroupIDs(q.Groups); !slices.Equal(got, tc.want) {
				t.Fatalf("order %v, want %v", got, tc.want)
			}
			for _, g := range groups {
				if q.Group(g.ID) != g {
					t.Errorf("group %s lost its identity", g.ID)
				}
			}
			after, _ := json.Marshal(q.Commands)
			if !slices.Equal(q.Commands, commands) || !slices.Equal(before, after) {
				t.Fatal("moving a group changed commands")
			}
		})
	}
	q := NewQuickCommands()
	if q.MoveGroup("a", "b", false) {
		t.Fatal("empty store reported a move")
	}
	q.Groups = []*QuickGroup{{ID: "a"}}
	if q.MoveGroup("a", "a", true) {
		t.Fatal("single group reported a move")
	}
}

func TestQuickGroupMoveRoundTrip(t *testing.T) {
	t.Setenv("FINALLYSHELL_DIR", t.TempDir())
	q, err := ParseQuickCommands([]byte(`{"version":3,"future":{"kept":true},"groups":[{"id":"a","name":"常用","color":"red"},{"id":"b","name":"日志"}],"commands":[{"id":"cmd","group":"a","text":"uptime","enter":false,"shortcut":"F5"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if !q.MoveGroup("b", "a", false) {
		t.Fatal("group did not move")
	}
	if err := SaveQuickCommands(q); err != nil {
		t.Fatal(err)
	}
	again, err := LoadQuickCommands()
	if err != nil {
		t.Fatal(err)
	}
	if got := quickGroupIDs(again.Groups); !slices.Equal(got, []string{"b", "a"}) {
		t.Fatalf("saved order %v", got)
	}
	before, _ := json.Marshal(q)
	after, _ := json.Marshal(again)
	if string(before) != string(after) || again.Version != 3 || again.Command("cmd").Group != "a" {
		t.Fatalf("reloading lost fields: %s", after)
	}
	for _, field := range []string{`"color":"red"`, `"shortcut":"F5"`, `"kept":true`} {
		if !strings.Contains(string(after), field) {
			t.Errorf("moving a group lost %s: %s", field, after)
		}
	}
}
