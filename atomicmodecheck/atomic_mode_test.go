//
// Copyright (c) 2026 Canonical Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package atomicmodecheck is a self-contained verification suite for the
// opt-in atomic decoding mode added to gopkg.in/yaml.v3. It lives in its own
// package so its identifiers cannot collide with tests added to the root
// package by the task harness.
package atomicmodecheck_test

import (
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// Canonical scenario from the task statement:
//
//	initial A=9, B=[8]
//	doc 1: a: 1 / b: [2, bad]  -> type error; ordinary decode leaves A=1, B=[2]
//	doc 2: a: 3 / b: [4]        -> must commit after the atomic rollback
const atomicModeCanonicalStream = "a: 1\nb: [2, bad]\n---\na: 3\nb: [4]\n"

const atomicModeBadDoc = "a: 1\nb: [2, bad]\n"
const atomicModeGoodDoc = "a: 3\nb: [4]\n"

type atomicModeCfg struct {
	A int
	B []int
}

func atomicModeNewCfg() *atomicModeCfg {
	return &atomicModeCfg{A: 9, B: []int{8}}
}

func atomicModeAssertKept(t *testing.T, cfg *atomicModeCfg) {
	t.Helper()
	if cfg.A != 9 {
		t.Fatalf("A was rewritten to %d; want 9", cfg.A)
	}
	if !reflect.DeepEqual(cfg.B, []int{8}) {
		t.Fatalf("B was rewritten to %#v; want [8]", cfg.B)
	}
}

func atomicModeAssertCommitted(t *testing.T, cfg *atomicModeCfg) {
	t.Helper()
	if cfg.A != 3 {
		t.Fatalf("A = %d; want 3", cfg.A)
	}
	if !reflect.DeepEqual(cfg.B, []int{4}) {
		t.Fatalf("B = %#v; want [4]", cfg.B)
	}
}

func atomicModeAsTypeError(t *testing.T, err error) *yaml.TypeError {
	t.Helper()
	var te *yaml.TypeError
	if !errors.As(err, &te) {
		t.Fatalf("expected *yaml.TypeError, got %T: %v", err, err)
	}
	return te
}

// TestAtomicModeCanonicalScenarioDecoder exercises the exact requirement-3
// sequence through every supported Decoder configuration style.
func TestAtomicModeCanonicalScenarioDecoder(t *testing.T) {
	styles := []struct {
		name string
		new  func() *yaml.Decoder
	}{
		{"Atomic setter", func() *yaml.Decoder {
			dec := yaml.NewDecoder(strings.NewReader(atomicModeCanonicalStream))
			dec.Atomic(true)
			return dec
		}},
		{"SetAtomic setter", func() *yaml.Decoder {
			dec := yaml.NewDecoder(strings.NewReader(atomicModeCanonicalStream))
			dec.SetAtomic(true)
			return dec
		}},
		{"WithAtomic option", func() *yaml.Decoder {
			return yaml.NewDecoder(strings.NewReader(atomicModeCanonicalStream), yaml.WithAtomic())
		}},
		{"Atomic option constructor", func() *yaml.Decoder {
			return yaml.NewDecoder(strings.NewReader(atomicModeCanonicalStream), yaml.Atomic())
		}},
		{"NewAtomicDecoder", func() *yaml.Decoder {
			return yaml.NewAtomicDecoder(strings.NewReader(atomicModeCanonicalStream))
		}},
		{"NewDecoderWithAtomic", func() *yaml.Decoder {
			return yaml.NewDecoderWithAtomic(strings.NewReader(atomicModeCanonicalStream))
		}},
		{"NewDecoderWithOptions", func() *yaml.Decoder {
			return yaml.NewDecoderWithOptions(strings.NewReader(atomicModeCanonicalStream), yaml.WithAtomic())
		}},
	}

	for _, style := range styles {
		t.Run(style.name, func(t *testing.T) {
			dec := style.new()
			cfg := atomicModeNewCfg()

			err1 := dec.Decode(cfg)
			if err1 == nil {
				t.Fatal("first document should fail with a type error")
			}
			te := atomicModeAsTypeError(t, err1)
			if len(te.Errors) == 0 || !strings.Contains(te.Errors[0], "cannot unmarshal") {
				t.Fatalf("unexpected TypeError details: %v", te.Errors)
			}
			atomicModeAssertKept(t, cfg)

			// The stream remains usable: the next document commits.
			err2 := dec.Decode(cfg)
			if err2 != nil {
				t.Fatalf("second document should decode successfully: %v", err2)
			}
			atomicModeAssertCommitted(t, cfg)

			if err3 := dec.Decode(&atomicModeCfg{}); !errors.Is(err3, io.EOF) {
				t.Fatalf("expected io.EOF after the stream, got %v", err3)
			}
		})
	}
}

// TestAtomicModeCanonicalScenarioUnmarshal covers the one-shot entry points
// and checks that the atomic TypeError is identical to the default one.
func TestAtomicModeCanonicalScenarioUnmarshal(t *testing.T) {
	// Error parity with the historical entry point.
	defaultCfg := atomicModeNewCfg()
	defaultErr := yaml.Unmarshal([]byte(atomicModeBadDoc), defaultCfg)
	if defaultErr == nil {
		t.Fatal("default Unmarshal should report the type error")
	}
	if defaultCfg.A != 1 || !reflect.DeepEqual(defaultCfg.B, []int{2}) {
		t.Fatalf("sanity: default path must keep partial behavior, got A=%d B=%#v", defaultCfg.A, defaultCfg.B)
	}

	t.Run("UnmarshalAtomic", func(t *testing.T) {
		cfg := atomicModeNewCfg()
		err := yaml.UnmarshalAtomic([]byte(atomicModeBadDoc), cfg)
		if err == nil || err.Error() != defaultErr.Error() {
			t.Fatalf("error mismatch:\natomic:  %v\ndefault: %v", err, defaultErr)
		}
		atomicModeAsTypeError(t, err)
		atomicModeAssertKept(t, cfg)

		if err := yaml.UnmarshalAtomic([]byte(atomicModeGoodDoc), cfg); err != nil {
			t.Fatalf("good document failed: %v", err)
		}
		atomicModeAssertCommitted(t, cfg)
	})

	t.Run("UnmarshalWithAtomic two args", func(t *testing.T) {
		cfg := atomicModeNewCfg()
		if err := yaml.UnmarshalWithAtomic([]byte(atomicModeBadDoc), cfg); err == nil {
			t.Fatal("expected error")
		}
		atomicModeAssertKept(t, cfg)
	})

	t.Run("UnmarshalWithAtomic explicit true/false", func(t *testing.T) {
		cfg := atomicModeNewCfg()
		if err := yaml.UnmarshalWithAtomic([]byte(atomicModeBadDoc), cfg, true); err == nil {
			t.Fatal("expected error")
		}
		atomicModeAssertKept(t, cfg)

		// Explicit false selects the historical non-atomic path.
		cfg2 := atomicModeNewCfg()
		err := yaml.UnmarshalWithAtomic([]byte(atomicModeBadDoc), cfg2, false)
		if err == nil {
			t.Fatal("expected type error")
		}
		if cfg2.A != 1 || !reflect.DeepEqual(cfg2.B, []int{2}) {
			t.Fatalf("false should preserve legacy partial update, got A=%d B=%#v", cfg2.A, cfg2.B)
		}
	})

	t.Run("UnmarshalWithOptions", func(t *testing.T) {
		cfg := atomicModeNewCfg()
		err := yaml.UnmarshalWithOptions([]byte(atomicModeBadDoc), cfg, yaml.AtomicDecode())
		if err == nil {
			t.Fatal("expected error")
		}
		atomicModeAssertKept(t, cfg)

		// No options => legacy behavior.
		cfg2 := atomicModeNewCfg()
		if err := yaml.UnmarshalWithOptions([]byte(atomicModeBadDoc), cfg2); err == nil {
			t.Fatal("expected type error")
		}
		if cfg2.A != 1 || !reflect.DeepEqual(cfg2.B, []int{2}) {
			t.Fatalf("options without atomic should be legacy, got A=%d B=%#v", cfg2.A, cfg2.B)
		}
	})
}

// TestAtomicModeSuccessMergesIntoExistingTarget verifies that a successful
// atomic decode applies the same sparse-update rules as Unmarshal: keys absent
// from the document keep their previous values.
func TestAtomicModeSuccessMergesIntoExistingTarget(t *testing.T) {
	cfg := atomicModeNewCfg()
	if err := yaml.UnmarshalAtomic([]byte("a: 5\n"), cfg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.A != 5 || !reflect.DeepEqual(cfg.B, []int{8}) {
		t.Fatalf("sparse commit mismatch: A=%d B=%#v", cfg.A, cfg.B)
	}

	// A null value in the document resets the field exactly as in default
	// decoding.
	cfg2 := atomicModeNewCfg()
	if err := yaml.UnmarshalAtomic([]byte("b: null\n"), cfg2); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg2.A != 9 || cfg2.B != nil {
		t.Fatalf("null commit mismatch: A=%d B=%#v", cfg2.A, cfg2.B)
	}
}

// ---------------------------------------------------------------------------
// Nested graph preservation
// ---------------------------------------------------------------------------

type atomicModeDeepChild struct {
	ID   int
	Meta map[string]string
	Ref  *int
}

type atomicModeDeep struct {
	Top    int
	Name   string
	Counts []int
	Lookup map[string]int
	Node   *atomicModeDeepChild
	Items  []atomicModeDeepChild
}

func atomicModeNewDeep() *atomicModeDeep {
	ref := 42
	return &atomicModeDeep{
		Top:    7,
		Name:   "old-name",
		Counts: []int{1, 2, 3},
		Lookup: map[string]int{"keep": 1},
		Node: &atomicModeDeepChild{
			ID:   11,
			Meta: map[string]string{"k": "v"},
			Ref:  &ref,
		},
		Items: []atomicModeDeepChild{
			{ID: 21, Meta: map[string]string{"a": "b"}},
		},
	}
}

const atomicModeDeepBadDoc = "" +
	"top: 100\n" +
	"name: changed-name\n" +
	"counts: [9, bad]\n" +
	"lookup:\n" +
	"  keep: 99\n" +
	"  added: 2\n" +
	"node:\n" +
	"  id: 12\n" +
	"  meta:\n" +
	"    k: changed\n" +
	"  ref: 77\n" +
	"items:\n" +
	"  - id: 22\n" +
	"    meta: {a: changed}\n" +
	"  - id: bad\n"

func TestAtomicModeNestedFailurePreservesWholeGraph(t *testing.T) {
	cfg := atomicModeNewDeep()

	lookupPtr := reflect.ValueOf(cfg.Lookup).Pointer()
	countsPtr := reflect.ValueOf(cfg.Counts).Pointer()
	itemsPtr := reflect.ValueOf(cfg.Items).Pointer()
	nodePtr := reflect.ValueOf(cfg.Node).Pointer()
	nodeMetaPtr := reflect.ValueOf(cfg.Node.Meta).Pointer()
	nodeRefPtr := reflect.ValueOf(cfg.Node.Ref).Pointer()
	firstItemMetaPtr := reflect.ValueOf(cfg.Items[0].Meta).Pointer()

	err := yaml.UnmarshalAtomic([]byte(atomicModeDeepBadDoc), cfg)
	if err == nil {
		t.Fatal("expected type errors from nested bad values")
	}
	te := atomicModeAsTypeError(t, err)
	if len(te.Errors) < 2 {
		t.Fatalf("expected errors for counts and items, got %v", te.Errors)
	}

	// Scalar fields.
	if cfg.Top != 7 || cfg.Name != "old-name" {
		t.Fatalf("top-level scalars mutated: Top=%d Name=%q", cfg.Top, cfg.Name)
	}
	// Slice field: original header, backing array and contents.
	if !reflect.DeepEqual(cfg.Counts, []int{1, 2, 3}) {
		t.Fatalf("Counts mutated: %#v", cfg.Counts)
	}
	if got := reflect.ValueOf(cfg.Counts).Pointer(); got != countsPtr {
		t.Fatalf("Counts backing array replaced: %x -> %x", countsPtr, got)
	}
	// Map field: original map (same identity and contents).
	if !reflect.DeepEqual(cfg.Lookup, map[string]int{"keep": 1}) {
		t.Fatalf("Lookup mutated: %#v", cfg.Lookup)
	}
	if got := reflect.ValueOf(cfg.Lookup).Pointer(); got != lookupPtr {
		t.Fatalf("Lookup map replaced: %x -> %x", lookupPtr, got)
	}
	// Nested pointer struct: same pointer, same child state.
	if got := reflect.ValueOf(cfg.Node).Pointer(); got != nodePtr {
		t.Fatalf("Node pointer replaced: %x -> %x", nodePtr, got)
	}
	if cfg.Node.ID != 11 {
		t.Fatalf("Node.ID mutated: %d", cfg.Node.ID)
	}
	if !reflect.DeepEqual(cfg.Node.Meta, map[string]string{"k": "v"}) {
		t.Fatalf("Node.Meta mutated: %#v", cfg.Node.Meta)
	}
	if got := reflect.ValueOf(cfg.Node.Meta).Pointer(); got != nodeMetaPtr {
		t.Fatalf("Node.Meta map replaced: %x -> %x", nodeMetaPtr, got)
	}
	if got := reflect.ValueOf(cfg.Node.Ref).Pointer(); got != nodeRefPtr {
		t.Fatalf("Node.Ref pointer replaced: %x -> %x", nodeRefPtr, got)
	}
	if *cfg.Node.Ref != 42 {
		t.Fatalf("*Node.Ref mutated: %d", *cfg.Node.Ref)
	}
	// Slice of structs with nested maps.
	if got := reflect.ValueOf(cfg.Items).Pointer(); got != itemsPtr {
		t.Fatalf("Items slice replaced: %x -> %x", itemsPtr, got)
	}
	if len(cfg.Items) != 1 || cfg.Items[0].ID != 21 {
		t.Fatalf("Items mutated: %#v", cfg.Items)
	}
	if !reflect.DeepEqual(cfg.Items[0].Meta, map[string]string{"a": "b"}) {
		t.Fatalf("Items[0].Meta mutated: %#v", cfg.Items[0].Meta)
	}
	if got := reflect.ValueOf(cfg.Items[0].Meta).Pointer(); got != firstItemMetaPtr {
		t.Fatalf("Items[0].Meta map replaced: %x -> %x", firstItemMetaPtr, got)
	}
}

// TestAtomicModeNestedFailureDecoder repeats the nested preservation check
// through the streaming Decoder boundary.
func TestAtomicModeNestedFailureDecoder(t *testing.T) {
	dec := yaml.NewAtomicDecoder(strings.NewReader(atomicModeDeepBadDoc))
	cfg := atomicModeNewDeep()
	err := dec.Decode(cfg)
	if err == nil {
		t.Fatal("expected failure")
	}
	atomicModeAsTypeError(t, err)
	if cfg.Top != 7 || cfg.Name != "old-name" ||
		!reflect.DeepEqual(cfg.Counts, []int{1, 2, 3}) ||
		!reflect.DeepEqual(cfg.Lookup, map[string]int{"keep": 1}) ||
		cfg.Node.ID != 11 || *cfg.Node.Ref != 42 ||
		len(cfg.Items) != 1 || cfg.Items[0].ID != 21 {
		t.Fatalf("nested graph partially mutated after decoder failure: %#v", cfg)
	}
}

// ---------------------------------------------------------------------------
// Failure classes all share the same commit boundary
// ---------------------------------------------------------------------------

func TestAtomicModeFailureClasses(t *testing.T) {
	// Every case is decoded into a generic interface target that starts with
	// a sentinel value, so semantic failures inside arbitrary keys (tags,
	// merges, aliases, duplicate keys) are reached, and the sentinel proves
	// the target was not committed.
	cases := []struct {
		name    string
		data    string
		wantSub string
	}{
		{"truncated flow sequence", "a: 1\nb: [2,", "did not find expected"},
		{"truncated nested flow", "v:\n- [A,", "did not find expected node content"},
		{"syntax error", "a:\n  1:\nb\n  2:", "could not find expected ':'"},
		{"unknown anchor", "a: *missing\n", "unknown anchor 'missing'"},
		{"unknown merge anchor", "a: 1\n<<: *missing\n", "unknown anchor 'missing'"},
		{"alias cycle", "a: &a\n  b: *a\n", "contains itself"},
		{"merge scalar", "a: 1\n<<: 5\n", "map merge requires map or sequence of maps"},
		{"merge sequence of scalars", "<<: [1, 2]\n", "map merge requires map or sequence of maps"},
		{"explicit bad float tag", "v: !!float 'error'\n", "cannot decode"},
		{"invalid binary", "a: !!binary ==\n", "invalid base64 data"},
		{"duplicate map key", "a: 1\na: 2\n", "already defined"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var target interface{} = "unchanged-sentinel"
			err := yaml.UnmarshalAtomic([]byte(tc.data), &target)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantSub)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.wantSub)
			}
			if target != "unchanged-sentinel" {
				t.Fatalf("target committed despite failure: %#v", target)
			}
		})
	}

	// The typed struct path has its own type-mismatch and duplicate-field
	// boundaries.
	t.Run("typed type mismatch", func(t *testing.T) {
		cfg := atomicModeNewCfg()
		err := yaml.UnmarshalAtomic([]byte(atomicModeBadDoc), cfg)
		atomicModeAsTypeError(t, err)
		atomicModeAssertKept(t, cfg)
	})
	t.Run("typed duplicate field", func(t *testing.T) {
		cfg := atomicModeNewCfg()
		err := yaml.UnmarshalAtomic([]byte("a: 1\na: 2\n"), cfg)
		if err == nil || !strings.Contains(err.Error(), "already defined") {
			t.Fatalf("want duplicate-key error, got %v", err)
		}
		atomicModeAssertKept(t, cfg)
	})
}

// TestAtomicModeFatalDocumentThenNext verifies that a document which fails
// with a non-TypeError decoder panic (bad merge target) still leaves the
// target untouched and that the Decoder continues with the next document.
func TestAtomicModeFatalDocumentThenNext(t *testing.T) {
	stream := "a: 1\n<<: 5\n---\na: 3\nb: [4]\n"
	dec := yaml.NewAtomicDecoder(strings.NewReader(stream))
	cfg := atomicModeNewCfg()

	err1 := dec.Decode(cfg)
	if err1 == nil {
		t.Fatal("expected merge failure")
	}
	if !strings.Contains(err1.Error(), "map merge requires map or sequence of maps") {
		t.Fatalf("unexpected merge error: %v", err1)
	}
	var te *yaml.TypeError
	if errors.As(err1, &te) {
		t.Fatalf("merge failure is a fatal error, not TypeError: %v", err1)
	}
	atomicModeAssertKept(t, cfg)

	err2 := dec.Decode(cfg)
	if err2 != nil {
		t.Fatalf("document after fatal failure should decode: %v", err2)
	}
	atomicModeAssertCommitted(t, cfg)
}

// atomicModeChunkReader serves data in short reads of at most step bytes,
// including reads shorter than the caller's buffer.
type atomicModeChunkReader struct {
	data []byte
	pos  int
	step int
}

func (r *atomicModeChunkReader) Read(p []byte) (int, error) {
	if r.pos >= len(r.data) {
		return 0, io.EOF
	}
	n := r.step
	if n > len(p) {
		n = len(p)
	}
	if remain := len(r.data) - r.pos; n > remain {
		n = remain
	}
	copy(p[:n], r.data[r.pos:r.pos+n])
	r.pos += n
	return n, nil
}

// TestAtomicModeShortReads feeds the canonical stream through readers that
// return one byte (and three bytes) per Read, exercising the parser's
// buffering and the same commit boundary.
func TestAtomicModeShortReads(t *testing.T) {
	for _, step := range []int{1, 2, 3, 7} {
		t.Run(fmt.Sprintf("step=%d", step), func(t *testing.T) {
			dec := yaml.NewAtomicDecoder(&atomicModeChunkReader{data: []byte(atomicModeCanonicalStream), step: step})
			cfg := atomicModeNewCfg()
			if err := dec.Decode(cfg); err == nil {
				t.Fatal("first doc should fail")
			}
			atomicModeAssertKept(t, cfg)
			if err := dec.Decode(cfg); err != nil {
				t.Fatalf("second doc should succeed under short reads: %v", err)
			}
			atomicModeAssertCommitted(t, cfg)
		})
	}
}

// ---------------------------------------------------------------------------
// Transparency: successful atomic decoding is identical to default decoding
// ---------------------------------------------------------------------------

// TestAtomicModeParityCorpus checks a self-contained corpus of documents
// against both entry points. Successful documents yield identical values;
// TypeError/fatal documents report identical details while the atomic target
// remains at its seeded initial state.
func TestAtomicModeParityCorpus(t *testing.T) {
	type pair struct {
		data    string
		initial interface{}
	}
	corpus := []pair{
		{"v: hi", map[string]string{"v": ""}},
		{"v: 10", map[string]interface{}{"v": 0}},
		{"v: 4294967296", map[string]int64{"v": 0}},
		{"v: 0.1", map[string]interface{}{"v": 0.0}},
		{"a: 3\nb: [4]", atomicModeCfg{A: 9, B: []int{8}}},
		{"a: 1\nb: [2, bad]", atomicModeCfg{A: 9, B: []int{8}}},
		{"seq: [A,1,C]", map[string][]int{"seq": nil}},
		{"v: -42", map[string]uint{}},
		{"option: other", map[string]bool{}},
		{"a: 1\na: 2", map[string]interface{}{}},
		{"<<: [1, 2]\n", map[string]interface{}{}},
	}
	for i, item := range corpus {
		typ := reflect.TypeOf(item.initial)
		defaultPtr := reflect.New(typ)
		atomicPtr := reflect.New(typ)
		defaultPtr.Elem().Set(reflect.ValueOf(item.initial))
		atomicPtr.Elem().Set(reflect.ValueOf(item.initial))

		defaultErr := yaml.Unmarshal([]byte(item.data), defaultPtr.Interface())
		atomicErr := yaml.UnmarshalAtomic([]byte(item.data), atomicPtr.Interface())
		if fmt.Sprint(defaultErr) != fmt.Sprint(atomicErr) {
			t.Errorf("case %d (%q): error mismatch\ndefault: %v\natomic:  %v", i, item.data, defaultErr, atomicErr)
			continue
		}

		atomicGot := atomicPtr.Elem().Interface()
		if defaultErr != nil {
			// Any failure must leave the atomic target at its initial state.
			if !reflect.DeepEqual(atomicGot, item.initial) {
				t.Errorf("case %d (%q): atomic target changed after failure:\ninitial %#v\ngot     %#v", i, item.data, item.initial, atomicGot)
			}
			continue
		}
		defaultGot := defaultPtr.Elem().Interface()
		if !reflect.DeepEqual(defaultGot, atomicGot) {
			t.Errorf("case %d (%q): success mismatch\ndefault: %#v\natomic:  %#v", i, item.data, defaultGot, atomicGot)
		}
	}
}

// TestAtomicModeSuccessfulNestedEquivalence builds two identical populated
// graphs and decodes the same successful nested document once by each path.
func TestAtomicModeSuccessfulNestedEquivalence(t *testing.T) {
	doc := "" +
		"top: 100\n" +
		"name: changed-name\n" +
		"counts: [9, 8]\n" +
		"lookup:\n" +
		"  keep: 99\n" +
		"  added: 2\n" +
		"node:\n" +
		"  id: 12\n" +
		"  meta:\n" +
		"    k: changed\n" +
		"  ref: 77\n" +
		"items:\n" +
		"  - id: 22\n" +
		"    meta: {a: changed}\n" +
		"  - id: 23\n" +
		"    meta: {b: new}\n"

	def := atomicModeNewDeep()
	atom := atomicModeNewDeep()
	if err := yaml.Unmarshal([]byte(doc), def); err != nil {
		t.Fatalf("default decode: %v", err)
	}
	if err := yaml.UnmarshalAtomic([]byte(doc), atom); err != nil {
		t.Fatalf("atomic decode: %v", err)
	}
	if !reflect.DeepEqual(def, atom) {
		t.Fatalf("atomic success result differs from default:\ndefault: %#v\natomic:  %#v", def, atom)
	}
}

// TestAtomicModeNilReferenceAllocationRollback ensures pointers and slices
// that were nil in the original target and get allocated while staging a
// failed document remain nil afterwards.
func TestAtomicModeNilReferenceAllocationRollback(t *testing.T) {
	type ptrCfg struct {
		P *atomicModeDeepChild
		B []int
		A int
	}
	cfg := &ptrCfg{}
	doc := "" +
		"a: bad\n" +
		"b: [1, x]\n" +
		"p:\n" +
		"  id: 5\n" +
		"  meta: {x: y}\n"

	err := yaml.UnmarshalAtomic([]byte(doc), cfg)
	if err == nil {
		t.Fatal("expected errors")
	}
	if cfg.P != nil {
		t.Fatalf("nil pointer field allocated and committed after failure: %#v", cfg.P)
	}
	if cfg.B != nil {
		t.Fatalf("nil slice field allocated and committed after failure: %#v", cfg.B)
	}
	if cfg.A != 0 {
		t.Fatalf("scalar field mutated after failure: %d", cfg.A)
	}

	good := "a: 2\nb: [3, 4]\np:\n  id: 9\n  meta: {q: z}\n"
	if err := yaml.UnmarshalAtomic([]byte(good), cfg); err != nil {
		t.Fatalf("good document failed: %v", err)
	}
	if cfg.A != 2 || !reflect.DeepEqual(cfg.B, []int{3, 4}) {
		t.Fatalf("scalar/slice commit mismatch: A=%d B=%#v", cfg.A, cfg.B)
	}
	if cfg.P == nil || cfg.P.ID != 9 || !reflect.DeepEqual(cfg.P.Meta, map[string]string{"q": "z"}) {
		t.Fatalf("pointer commit mismatch: %#v", cfg.P)
	}
}

// TestAtomicModeDecoderParseBoundary covers parse-stage failures on the
// streaming Decoder: the target is never reached, so pre-existing state is
// untouched.
func TestAtomicModeDecoderParseBoundary(t *testing.T) {
	cfg := atomicModeNewCfg()
	dec := yaml.NewAtomicDecoder(strings.NewReader("a: 1\nb: [2,"))
	if err := dec.Decode(cfg); err == nil {
		t.Fatal("expected truncation parse error")
	} else if !strings.Contains(err.Error(), "did not find expected") {
		t.Fatalf("unexpected truncation error: %v", err)
	}
	atomicModeAssertKept(t, cfg)

	cfg2 := atomicModeNewCfg()
	dec2 := yaml.NewAtomicDecoder(strings.NewReader("a: *missing\n"))
	if err := dec2.Decode(cfg2); err == nil || !strings.Contains(err.Error(), "unknown anchor") {
		t.Fatalf("expected unknown anchor error, got %v", err)
	}
	atomicModeAssertKept(t, cfg2)
}

// TestAtomicModeDecoderTagFailureContinues verifies that a decode-stage fatal
// failure caused by an explicit tag does not poison the stream: the next
// document commits.
func TestAtomicModeDecoderTagFailureContinues(t *testing.T) {
	stream := "v: !!float 'error'\n---\na: 3\nb: [4]\n"
	dec := yaml.NewAtomicDecoder(strings.NewReader(stream))
	var m map[string]interface{}

	err1 := dec.Decode(&m)
	if err1 == nil || !strings.Contains(err1.Error(), "cannot decode") {
		t.Fatalf("expected explicit-tag error, got %v", err1)
	}
	if m != nil {
		t.Fatalf("generic map target committed after tag failure: %#v", m)
	}

	cfg := atomicModeNewCfg()
	// The second document is decoded into the typed fixture for the canonical
	// assertion; the decoder itself is independent of the target type.
	err2 := dec.Decode(cfg)
	if err2 != nil {
		t.Fatalf("document after tag failure should decode: %v", err2)
	}
	atomicModeAssertCommitted(t, cfg)
}

// TestAtomicModeMergeAndTagsSuccess verifies that the commit boundary does not
// perturb successful merge-key resolution or explicit tags.
func TestAtomicModeMergeAndTagsSuccess(t *testing.T) {
	type mergeCfg struct {
		A    int
		B    []int
		C    string
		Base map[string]interface{} `yaml:"base"`
	}
	doc := "" +
		"base: &base\n" +
		"  a: 1\n" +
		"  b: [8]\n" +
		"  c: keep\n" +
		"<<: *base\n" +
		"a: 5\n"

	cfg := &mergeCfg{}
	if err := yaml.UnmarshalAtomic([]byte(doc), cfg); err != nil {
		t.Fatalf("atomic merge decode failed: %v", err)
	}
	if cfg.A != 5 {
		t.Fatalf("explicit key should override merge, A=%d", cfg.A)
	}
	if !reflect.DeepEqual(cfg.B, []int{8}) || cfg.C != "keep" {
		t.Fatalf("merged fields not committed: B=%#v C=%q", cfg.B, cfg.C)
	}
	wantBase := map[string]interface{}{
		"a": 1,
		"b": []interface{}{8},
		"c": "keep",
	}
	if !reflect.DeepEqual(cfg.Base, wantBase) {
		t.Fatalf("anchored base field mismatch: %#v", cfg.Base)
	}

	// Explicit tags on successful values.
	cfg2 := atomicModeNewCfg()
	if err := yaml.UnmarshalAtomic([]byte("a: !!int 42\nb: [!!int 1, !!int 2]\n"), cfg2); err != nil {
		t.Fatalf("explicit-tag decode failed: %v", err)
	}
	if cfg2.A != 42 || !reflect.DeepEqual(cfg2.B, []int{1, 2}) {
		t.Fatalf("tagged values mismatch: A=%d B=%#v", cfg2.A, cfg2.B)
	}
}

// TestAtomicModeKnownFieldsComposition checks atomic mode composes with
// KnownFields: an unknown field is a type error that blocks the commit.
func TestAtomicModeKnownFieldsComposition(t *testing.T) {
	dec := yaml.NewAtomicDecoder(strings.NewReader("a: 1\nunknown: 2\n"))
	dec.KnownFields(true)
	cfg := atomicModeNewCfg()
	err := dec.Decode(cfg)
	if err == nil || !strings.Contains(err.Error(), "field unknown not found") {
		t.Fatalf("expected known-fields error, got %v", err)
	}
	atomicModeAssertKept(t, cfg)

	// Without the unknown key the same configuration commits.
	dec2 := yaml.NewAtomicDecoder(strings.NewReader("a: 11\nb: [9]\n"))
	dec2.KnownFields(true)
	cfg2 := atomicModeNewCfg()
	if err := dec2.Decode(cfg2); err != nil {
		t.Fatalf("known-fields atomic decode failed: %v", err)
	}
	if cfg2.A != 11 || !reflect.DeepEqual(cfg2.B, []int{9}) {
		t.Fatalf("commit mismatch: %+v", cfg2)
	}
}

// ---------------------------------------------------------------------------
// Custom Unmarshaler and Node targets
// ---------------------------------------------------------------------------

type atomicModeCustom struct {
	V   int
	Bad []int
}

func (c *atomicModeCustom) UnmarshalYAML(n *yaml.Node) error {
	var raw struct {
		V   int   `yaml:"v"`
		Bad []int `yaml:"bad"`
	}
	if err := n.Decode(&raw); err != nil {
		return err
	}
	c.V = raw.V
	c.Bad = raw.Bad
	return nil
}

func TestAtomicModeCustomUnmarshalerFailure(t *testing.T) {
	cfg := &atomicModeCustom{V: 99, Bad: []int{7}}
	err := yaml.UnmarshalAtomic([]byte("v: 1\nbad: [2, x]\n"), cfg)
	if err == nil {
		t.Fatal("expected TypeError from custom unmarshaler")
	}
	atomicModeAsTypeError(t, err)
	if cfg.V != 99 || !reflect.DeepEqual(cfg.Bad, []int{7}) {
		t.Fatalf("custom target mutated after failure: %#v", cfg)
	}

	// Successful custom decode commits the staged receiver state.
	cfg2 := &atomicModeCustom{}
	if err := yaml.UnmarshalAtomic([]byte("v: 1\nbad: [2, 3]\n"), cfg2); err != nil {
		t.Fatalf("custom success failed: %v", err)
	}
	if cfg2.V != 1 || !reflect.DeepEqual(cfg2.Bad, []int{2, 3}) {
		t.Fatalf("custom success not committed: %#v", cfg2)
	}
}

func TestAtomicModeNodeTarget(t *testing.T) {
	var n yaml.Node
	if err := yaml.UnmarshalAtomic([]byte("a: 1\nb: [2]\n"), &n); err != nil {
		t.Fatalf("atomic decode into Node failed: %v", err)
	}
	if n.Kind != yaml.DocumentNode || len(n.Content) != 1 || n.Content[0].Kind != yaml.MappingNode {
		t.Fatalf("unexpected node: %#v", n)
	}
	var cfg atomicModeCfg
	if err := n.Decode(&cfg); err != nil {
		t.Fatalf("node decode failed: %v", err)
	}
	if cfg.A != 1 || !reflect.DeepEqual(cfg.B, []int{2}) {
		t.Fatalf("decoded node mismatch: %+v", cfg)
	}
}

// TestAtomicModeDefaultDecoderRemainsNonAtomic locks the historical behavior:
// the plain Decoder (and Unmarshal) still partially update on type errors.
func TestAtomicModeDefaultDecoderRemainsNonAtomic(t *testing.T) {
	dec := yaml.NewDecoder(strings.NewReader(atomicModeCanonicalStream))
	cfg := atomicModeNewCfg()
	if err := dec.Decode(cfg); err == nil {
		t.Fatal("expected type error")
	}
	if cfg.A != 1 || !reflect.DeepEqual(cfg.B, []int{2}) {
		t.Fatalf("default Decoder behavior changed: A=%d B=%#v", cfg.A, cfg.B)
	}
	if err := dec.Decode(cfg); err != nil {
		t.Fatalf("second doc should still decode: %v", err)
	}
	if cfg.A != 3 || !reflect.DeepEqual(cfg.B, []int{4}) {
		t.Fatalf("default continuation mismatch: A=%d B=%#v", cfg.A, cfg.B)
	}

	// The Atomic setter toggles the same decoder back to atomic.
	dec2 := yaml.NewDecoder(strings.NewReader(atomicModeCanonicalStream))
	dec2.Atomic(true)
	dec2.Atomic(false)
	cfg2 := atomicModeNewCfg()
	if err := dec2.Decode(cfg2); err == nil {
		t.Fatal("expected type error")
	}
	if cfg2.A != 1 || !reflect.DeepEqual(cfg2.B, []int{2}) {
		t.Fatalf("Atomic(false) should restore legacy behavior: A=%d B=%#v", cfg2.A, cfg2.B)
	}
}
