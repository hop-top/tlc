package core

import (
	"errors"
	"reflect"
	"slices"
	"testing"
)

// recordingSquadAPS mirrors real `aps squad show <id>`: JSON only when
// `--format json` is passed, human text otherwise.
type recordingSquadAPS struct {
	jsonOut string
	textOut string
	calls   [][]string
}

func (a *recordingSquadAPS) run(name string, args ...string) ([]byte, error) {
	a.calls = append(a.calls, append([]string{name}, args...))
	if name == "aps" && len(args) == 5 && args[0] == "squad" && args[1] == "show" && args[3] == "--format" && args[4] == "json" {
		return []byte(a.jsonOut), nil
	}
	if name == "aps" && len(args) == 3 && args[0] == "squad" && args[1] == "show" {
		return []byte(a.textOut), nil
	}
	return nil, errors.New("unexpected aps invocation")
}

func realSquadAPS(t *testing.T) *recordingSquadAPS {
	t.Helper()
	return &recordingSquadAPS{
		jsonOut: readAPSFixture(t, "squad_show.json"),
		textOut: readAPSFixture(t, "squad_show_text.txt"),
	}
}

// Regression guard: `aps squad show <id>` without `--format json` emits
// human text (`Members: a, b, c`), so the resolver must request JSON explicitly.
func TestResolveSquadMembers_AsksForStructuredShow(t *testing.T) {
	aps := realSquadAPS(t)
	_, err := resolveSquadMembersWith("core-team", aps.run)
	if err != nil {
		t.Fatalf("resolveSquadMembersWith: %v", err)
	}

	want := []string{"aps", "squad", "show", "core-team", "--format", "json"}
	if len(aps.calls) == 0 || !slices.Equal(aps.calls[0], want) {
		t.Fatalf("first aps call = %v, want %v", aps.calls, want)
	}
}

func TestResolveSquadMembers_ReadsMembersFromStructuredShow(t *testing.T) {
	aps := realSquadAPS(t)
	members, err := resolveSquadMembersWith("core-team", aps.run)
	if err != nil {
		t.Fatalf("resolveSquadMembersWith: %v", err)
	}

	want := []string{"avery", "bolt-bot", "noor"}
	if !reflect.DeepEqual(members, want) {
		t.Fatalf("members = %v, want %v", members, want)
	}
}

func TestResolveSquadMembers_EmptyMembersList(t *testing.T) {
	t.Run("empty array", func(t *testing.T) {
		members, err := resolveSquadMembersWith("empty", func(string, ...string) ([]byte, error) {
			return []byte(`{"id":"empty","members":[]}`), nil
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(members) != 0 {
			t.Fatalf("members = %v, want empty", members)
		}
	})

	t.Run("skips blank entries", func(t *testing.T) {
		members, err := resolveSquadMembersWith("mixed", func(string, ...string) ([]byte, error) {
			return []byte(`{"id":"mixed","members":["avery","","  ","noor"]}`), nil
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{"avery", "noor"}
		if !reflect.DeepEqual(members, want) {
			t.Fatalf("members = %v, want %v", members, want)
		}
	})
}

// Plain `aps squad show <id>` text must return a decode error rather than
// silently yielding an empty member slice.
func TestResolveSquadMembers_HumanTextRejected(t *testing.T) {
	text := readAPSFixture(t, "squad_show_text.txt")
	members, err := resolveSquadMembersWith("core-team", func(string, ...string) ([]byte, error) {
		return []byte(text), nil
	})
	if err == nil {
		t.Fatalf("expected decode error for human text, got members=%v", members)
	}
}

func TestResolveSquadMembers_MalformedOutputReturnsError(t *testing.T) {
	cases := map[string]struct {
		out string
		err error
	}{
		"command fails":    {err: errors.New("exit status 1")},
		"no output":        {out: ""},
		"whitespace only":  {out: "   \n\t\n"},
		"error banner":     {out: "Error: NOT_FOUND: squad not found\n"},
		"truncated json":   {out: `{"id":"core-team","members":["avery"`},
		"json array":       {out: `["avery","noor"]`},
		"json null":        {out: `null`},
		"wrong field type": {out: `{"members":"avery"}`},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			members, err := resolveSquadMembersWith("core-team", func(string, ...string) ([]byte, error) {
				return []byte(tc.out), tc.err
			})
			if err == nil {
				t.Fatalf("expected error for %s, got members=%v", name, members)
			}
		})
	}
}
