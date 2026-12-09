package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/spf13/viper"
	"gopkg.in/yaml.v3"
	"hop.top/tlc/internal/core"
)

// decodeDocs decodes every document in a stream as the given decoder.
func decodeJSONDocs(t *testing.T, s string) []any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(s))
	var docs []any
	for dec.More() {
		var v any
		if err := dec.Decode(&v); err != nil {
			t.Fatalf("stdout is not a sequence of JSON documents: %v\n%s", err, s)
		}
		docs = append(docs, v)
	}
	return docs
}

func decodeYAMLDocs(t *testing.T, s string) []any {
	t.Helper()
	dec := yaml.NewDecoder(strings.NewReader(s))
	var docs []any
	for {
		var v any
		err := dec.Decode(&v)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return docs
			}
			t.Fatalf("stdout is not a sequence of YAML documents: %v\n%s", err, s)
		}
		docs = append(docs, v)
	}
}

func runShapeCmd(t *testing.T, format string, args ...string) (string, error) {
	t.Helper()
	prior := viper.Get("output.format")
	viper.Set("output.format", format)
	t.Cleanup(func() {
		viper.Set("output.format", prior)
		projectListFormat = "" // local --format flag state is process-global
	})
	cmd := newTestCmd()
	cmd.AddCommand(TaskCmd, ProjectCmd, auditCmd, TagCmd)
	out := new(bytes.Buffer)
	cmd.SetOut(out)
	cmd.SetErr(new(bytes.Buffer))
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

// task show with several ids is ONE document: an array of records.
func TestTaskShowMultiIDIsOneDocument(t *testing.T) {
	for _, format := range []string{formatJSON, formatYAML} {
		t.Run(format, func(t *testing.T) {
			ctx, cleanup := setupTestDir(t)
			defer cleanup()
			s, _ := getStorageRaw()
			defer s.Close()
			_ = s.CreateTask(ctx, &core.Task{ID: "T-0001", Title: "First", Status: core.StatusTodo})
			_ = s.CreateTask(ctx, &core.Task{ID: "T-0002", Title: "Second", Status: core.StatusTodo})

			out, err := runShapeCmd(t, format, "task", "show", "T-0001", "T-0002")
			if err != nil {
				t.Fatalf("task show: %v", err)
			}
			var docs []any
			if format == formatJSON {
				docs = decodeJSONDocs(t, out)
			} else {
				docs = decodeYAMLDocs(t, out)
			}
			if len(docs) != 1 {
				t.Fatalf("want exactly 1 document, got %d:\n%s", len(docs), out)
			}
			arr, ok := docs[0].([]any)
			if !ok || len(arr) != 2 {
				t.Fatalf("want an array of 2 records, got %T %v", docs[0], docs[0])
			}
			for i, rec := range arr {
				m, ok := rec.(map[string]any)
				if !ok || m["task"] == nil || m["logs"] == nil {
					t.Errorf("record %d lacks task/logs keys: %v", i, rec)
				}
			}

			// single id keeps the single-object shape
			one, err := runShapeCmd(t, format, "task", "show", "T-0001")
			if err != nil {
				t.Fatalf("task show single: %v", err)
			}
			var single []any
			if format == formatJSON {
				single = decodeJSONDocs(t, one)
			} else {
				single = decodeYAMLDocs(t, one)
			}
			if _, ok := single[0].(map[string]any); !ok || len(single) != 1 {
				t.Fatalf("single id must stay one object, got %T", single[0])
			}
		})
	}
}

// audit list on an empty ledger is [] under json and yaml, never null.
func TestAuditListEmptyIsArray(t *testing.T) {
	for _, format := range []string{formatJSON, formatYAML} {
		t.Run(format, func(t *testing.T) {
			_, cleanup := setupTestDir(t)
			defer cleanup()
			resetAuditFlags(t)
			out, err := runShapeCmd(t, format, "audit", "list")
			if err != nil {
				t.Fatalf("audit list: %v", err)
			}
			if got := strings.TrimSpace(out); got != "[]" {
				t.Fatalf("want [], got %q", got)
			}
		})
	}
}

// project list yaml keys equal json keys.
func TestProjectListYAMLKeysMatchJSON(t *testing.T) {
	withTestLock(func() {
		resetTestDB(t)
		s, err := getStorageRaw()
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if err := s.RegisterProject(t.Context(), "proj/alpha", "/data/a.sqlite", "space:main", "Alpha"); err != nil {
			t.Fatal(err)
		}
		get := func(format string) map[string]any {
			out, err := runShapeCmd(t, format, "project", "list", "--format", format)
			if err != nil {
				t.Fatalf("project list %s: %v", format, err)
			}
			var docs []any
			if format == formatJSON {
				docs = decodeJSONDocs(t, out)
			} else {
				docs = decodeYAMLDocs(t, out)
			}
			rows := docs[0].([]any)
			return rows[0].(map[string]any)
		}
		j, y := get(formatJSON), get(formatYAML)
		if !reflect.DeepEqual(mapKeys(j), mapKeys(y)) {
			t.Fatalf("yaml keys %v != json keys %v", mapKeys(y), mapKeys(j))
		}
	})
}

// Every type rendered through kit's yaml encoder (which reads yaml tags
// only) must name each field the way json does.
func TestKitRenderedTypesYAMLTagsMatchJSON(t *testing.T) {
	types := map[string]reflect.Type{
		"RegisteredProject": reflect.TypeOf(core.RegisteredProject{}),
		"workspaceList":     reflect.TypeOf(workspaceListData{}),
		"AuditRun":          reflect.TypeOf(core.AuditRun{}),
		"LogEntry":          reflect.TypeOf(core.LogEntry{}),
		"ExecutionStrategy": reflect.TypeOf(core.ExecutionStrategy{}),
		"RecipeInfo":        reflect.TypeOf(core.RecipeInfo{}),
		"recipeView":        reflect.TypeOf(recipeView{}),
		"recipeDiffView":    reflect.TypeOf(recipeDiffView{}),
		"materializeView":   reflect.TypeOf(materializeView{}),
		"recipeRunView":     reflect.TypeOf(recipeRunView{}),
	}
	for name, typ := range types {
		t.Run(name, func(t *testing.T) {
			var bad []string
			checkTagParity(typ, name, map[reflect.Type]bool{}, &bad)
			for _, b := range bad {
				t.Error(b)
			}
		})
	}
}

func tagName(tag string) string {
	n, _, _ := strings.Cut(tag, ",")
	return n
}

func checkTagParity(typ reflect.Type, path string, seen map[reflect.Type]bool, bad *[]string) {
	for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice || typ.Kind() == reflect.Array {
		typ = typ.Elem()
	}
	if typ.Kind() == reflect.Map {
		checkTagParity(typ.Elem(), path+"[]", seen, bad)
		return
	}
	if typ.Kind() != reflect.Struct || seen[typ] || typ.PkgPath() == "time" {
		return
	}
	// Types that marshal themselves own their key names.
	for _, m := range []reflect.Type{reflect.TypeOf((*json.Marshaler)(nil)).Elem(), reflect.TypeOf((*yaml.Marshaler)(nil)).Elem()} {
		if typ.Implements(m) || reflect.PointerTo(typ).Implements(m) {
			return
		}
	}
	seen[typ] = true
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if !f.IsExported() {
			continue
		}
		jt, yt := f.Tag.Get("json"), f.Tag.Get("yaml")
		if tagName(jt) == "-" {
			continue
		}
		if f.Anonymous && tagName(jt) == "" {
			if !strings.Contains(yt, "inline") && !strings.Contains(f.Tag.Get("yaml"), "inline") {
				// embedded structs flatten in json; yaml needs ,inline
				if f.Type.Kind() == reflect.Struct {
					*bad = append(*bad, path+"."+f.Name+": embedded struct lacks yaml ,inline")
				}
			}
			checkTagParity(f.Type, path+"."+f.Name, seen, bad)
			continue
		}
		jn := tagName(jt)
		if jn == "" {
			jn = f.Name
		}
		yn := tagName(yt)
		if yn == "" {
			yn = strings.ToLower(f.Name)
		}
		if jn != yn {
			*bad = append(*bad, path+"."+f.Name+": json key "+jn+" != yaml key "+yn)
		}
		checkTagParity(f.Type, path+"."+f.Name, seen, bad)
	}
}

func mapKeys(m map[string]any) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// tag <tag...> honors the global format through the task list path.
func TestTagFilterHonoursFormat(t *testing.T) {
	for _, format := range []string{formatJSON, formatYAML} {
		t.Run(format, func(t *testing.T) {
			ctx, cleanup := setupTestDir(t)
			defer cleanup()
			s, _ := getStorageRaw()
			defer s.Close()
			_ = s.CreateTask(ctx, &core.Task{ID: "T-0001", Title: "Tagged", Status: core.StatusTodo, Tags: []string{"feat"}})
			_ = s.CreateTask(ctx, &core.Task{ID: "T-0002", Title: "Other", Status: core.StatusTodo, Tags: []string{"bug"}})

			out, err := runShapeCmd(t, format, "tag", "feat")
			if err != nil {
				t.Fatalf("tag feat: %v", err)
			}
			var docs []any
			if format == formatJSON {
				docs = decodeJSONDocs(t, out)
			} else {
				docs = decodeYAMLDocs(t, out)
			}
			if len(docs) != 1 {
				t.Fatalf("want 1 document, got %d:\n%s", len(docs), out)
			}
			arr, ok := docs[0].([]any)
			if !ok || len(arr) != 1 {
				t.Fatalf("want array of 1 task, got %T %v", docs[0], docs[0])
			}

			// same record shape as task list --tag
			listOut, err := runShapeCmd(t, format, "task", "list", "--tag", "feat")
			if err != nil {
				t.Fatalf("task list: %v", err)
			}
			var listDocs []any
			if format == formatJSON {
				listDocs = decodeJSONDocs(t, listOut)
			} else {
				listDocs = decodeYAMLDocs(t, listOut)
			}
			got := mapKeys(arr[0].(map[string]any))
			want := mapKeys(listDocs[0].([]any)[0].(map[string]any))
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("record keys differ from task list: %v vs %v", got, want)
			}
		})
	}
}
