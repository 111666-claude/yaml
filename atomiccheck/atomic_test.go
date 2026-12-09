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

// Package atomiccheck is a self-contained verification suite for the opt-in
// atomic decoding mode. It lives in its own package so its identifiers cannot
// collide with tests added to the root package.
package atomiccheck_test

import (
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type cfg struct {
	A int
	B []int
}

func newCfg() *cfg {
	return &cfg{A: 9, B: []int{8}}
}

func assertKept(t *testing.T, c *cfg) {
	t.Helper()
	if c.A != 9 {
		t.Fatalf("A was rewritten to %d; want 9", c.A)
	}
	if !reflect.DeepEqual(c.B, []int{8}) {
		t.Fatalf("B was rewritten to %#v; want [8]", c.B)
	}
}

func assertCommitted(t *testing.T, c *cfg) {
	t.Helper()
	if c.A != 3 {
		t.Fatalf("A = %d; want 3", c.A)
	}
	if !reflect.DeepEqual(c.B, []int{4}) {
		t.Fatalf("B = %#v; want [4]", c.B)
	}
}

func asTypeError(t *testing.T, err error) *yaml.TypeError {
	t.Helper()
	var te *yaml.TypeError
	if !errors.As(err, &te) {
		t.Fatalf("expected *yaml.TypeError, got %T: %v", err, err)
	}
	return te
}

const badDoc = "a: 1\nb: [2, bad]\n"
const goodDoc = "a: 3\nb: [4]\n"
const stream = badDoc + "---\n" + goodDoc

// Requirement 3: the canonical A=9/B=[8] scenario over every decoder entry.
func TestDecoderCanonicalScenario(t *testing.T) {
	styles := []struct {
		name string
		new  func() *yaml.Decoder
	}{
		{"Atomic setter", func() *yaml.Decoder {
			dec := yaml.NewDecoder(strings.NewReader(stream))
			dec.Atomic(true)
			return dec
		}},
		{"SetAtomic setter", func() *yaml.Decoder {
			dec := yaml.NewDecoder(strings.NewReader(stream))
			dec.SetAtomic(true)
			return dec
		}},
		{"WithAtomic option", func() *yaml.Decoder {
			return yaml.NewDecoder(strings.NewReader(stream), yaml.WithAtomic())
		}},
		{"Atomic option", func() *yaml.Decoder {
			return yaml.NewDecoder(strings.NewReader(stream), yaml.Atomic())
		}},
		{"NewAtomicDecoder", func() *yaml.Decoder {
			return yaml.NewAtomicDecoder(strings.NewReader(stream))
		}},
		{"NewDecoderWithAtomic", func() *yaml.Decoder {
			return yaml.NewDecoderWithAtomic(strings.NewReader(stream))
		}},
		{"NewDecoderWithOptions", func() *yaml.Decoder {
			return yaml.NewDecoderWithOptions(strings.NewReader(stream), yaml.WithAtomic())
		}},
	}
	for _, style := range styles {
		t.Run(style.name, func(t *testing.T) {
			dec := style.new()
			c := newCfg()

			err := dec.Decode(c)
			if err == nil {
				t.Fatal("first document should fail")
			}
			te := asTypeError(t, err)
			if len(te.Errors) == 0 || !strings.Contains(te.Errors[0], "cannot unmarshal") {
				t.Fatalf("unexpected TypeError: %v", te.Errors)
			}
			assertKept(t, c)

			if err := dec.Decode(c); err != nil {
				t.Fatalf("second document should decode: %v", err)
			}
			assertCommitted(t, c)

			if err := dec.Decode(&cfg{}); !errors.Is(err, io.EOF) {
				t.Fatalf("want io.EOF, got %v", err)
			}
		})
	}
}

func TestUnmarshalCanonicalScenario(t *testing.T) {
	// Baseline sanity: the default entry point still partially updates.
	legacy := newCfg()
	if err := yaml.Unmarshal([]byte(badDoc), legacy); err == nil {
		t.Fatal("expected a type error")
	}
	if legacy.A != 1 || !reflect.DeepEqual(legacy.B, []int{2}) {
		t.Fatalf("legacy partial behavior changed: A=%d B=%#v", legacy.A, legacy.B)
	}

	c := newCfg()
	err := yaml.UnmarshalAtomic([]byte(badDoc), c)
	if err == nil {
		t.Fatal("expected a type error")
	}
	legacyErr := yaml.Unmarshal([]byte(badDoc), newCfg())
	if err.Error() != legacyErr.Error() {
		t.Fatalf("error mismatch:\natomic:  %v\nlegacy: %v", err, legacyErr)
	}
	asTypeError(t, err)
	assertKept(t, c)

	if err := yaml.UnmarshalAtomic([]byte(goodDoc), c); err != nil {
		t.Fatalf("good document failed: %v", err)
	}
	assertCommitted(t, c)

	// Option-style one-shot forms.
	if err := yaml.UnmarshalWithAtomic([]byte(badDoc), newCfg()); err == nil {
		t.Fatal("expected error")
	}
	c = newCfg()
	if err := yaml.UnmarshalWithAtomic([]byte(badDoc), c, true); err == nil {
		t.Fatal("expected error")
	}
	assertKept(t, c)
	c = newCfg()
	if err := yaml.UnmarshalWithOptions([]byte(badDoc), c, yaml.AtomicDecode()); err == nil {
		t.Fatal("expected error")
	}
	assertKept(t, c)

	// Explicit false and no options keep the historical behavior.
	c = newCfg()
	if err := yaml.UnmarshalWithAtomic([]byte(badDoc), c, false); err == nil {
		t.Fatal("expected error")
	}
	if c.A != 1 || !reflect.DeepEqual(c.B, []int{2}) {
		t.Fatalf("explicit false should be legacy: A=%d B=%#v", c.A, c.B)
	}
	c = newCfg()
	if err := yaml.UnmarshalWithOptions([]byte(badDoc), c); err == nil {
		t.Fatal("expected error")
	}
	if c.A != 1 || !reflect.DeepEqual(c.B, []int{2}) {
		t.Fatalf("no options should be legacy: A=%d B=%#v", c.A, c.B)
	}
}

// Requirement 1: a failure anywhere leaves the whole nested graph untouched.
type child struct {
	ID   int
	Meta map[string]string
	Ref  *int
}

type deep struct {
	Top    int
	Name   string
	Counts []int
	Lookup map[string]int
	Node   *child
	Items  []child
}

func newDeep() *deep {
	ref := 42
	return &deep{
		Top:    7,
		Name:   "old-name",
		Counts: []int{1, 2, 3},
		Lookup: map[string]int{"keep": 1},
		Node:   &child{ID: 11, Meta: map[string]string{"k": "v"}, Ref: &ref},
		Items:  []child{{ID: 21, Meta: map[string]string{"a": "b"}}},
	}
}

const deepBadDoc = "" +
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

func TestNestedFailurePreservesGraph(t *testing.T) {
	c := newDeep()
	lookupPtr := reflect.ValueOf(c.Lookup).Pointer()
	countsPtr := reflect.ValueOf(c.Counts).Pointer()
	itemsPtr := reflect.ValueOf(c.Items).Pointer()
	nodePtr := reflect.ValueOf(c.Node).Pointer()
	nodeMetaPtr := reflect.ValueOf(c.Node.Meta).Pointer()
	nodeRefPtr := reflect.ValueOf(c.Node.Ref).Pointer()
	itemMetaPtr := reflect.ValueOf(c.Items[0].Meta).Pointer()

	err := yaml.UnmarshalAtomic([]byte(deepBadDoc), c)
	if err == nil {
		t.Fatal("expected type errors")
	}
	if te := asTypeError(t, err); len(te.Errors) < 2 {
		t.Fatalf("expected several errors, got %v", te.Errors)
	}

	if c.Top != 7 || c.Name != "old-name" {
		t.Fatalf("scalars mutated: Top=%d Name=%q", c.Top, c.Name)
	}
	if !reflect.DeepEqual(c.Counts, []int{1, 2, 3}) {
		t.Fatalf("Counts mutated: %#v", c.Counts)
	}
	if reflect.ValueOf(c.Counts).Pointer() != countsPtr {
		t.Fatal("Counts backing array was replaced")
	}
	if !reflect.DeepEqual(c.Lookup, map[string]int{"keep": 1}) {
		t.Fatalf("Lookup mutated: %#v", c.Lookup)
	}
	if reflect.ValueOf(c.Lookup).Pointer() != lookupPtr {
		t.Fatal("Lookup map identity changed")
	}
	if reflect.ValueOf(c.Node).Pointer() != nodePtr || c.Node.ID != 11 {
		t.Fatalf("Node mutated: %#v", c.Node)
	}
	if !reflect.DeepEqual(c.Node.Meta, map[string]string{"k": "v"}) ||
		reflect.ValueOf(c.Node.Meta).Pointer() != nodeMetaPtr {
		t.Fatalf("Node.Meta mutated: %#v", c.Node.Meta)
	}
	if reflect.ValueOf(c.Node.Ref).Pointer() != nodeRefPtr || *c.Node.Ref != 42 {
		t.Fatal("Node.Ref mutated")
	}
	if reflect.ValueOf(c.Items).Pointer() != itemsPtr || len(c.Items) != 1 || c.Items[0].ID != 21 {
		t.Fatalf("Items mutated: %#v", c.Items)
	}
	if !reflect.DeepEqual(c.Items[0].Meta, map[string]string{"a": "b"}) ||
		reflect.ValueOf(c.Items[0].Meta).Pointer() != itemMetaPtr {
		t.Fatalf("Items[0].Meta mutated: %#v", c.Items[0].Meta)
	}

	// The decoder counterpart shares the boundary.
	dec := yaml.NewAtomicDecoder(strings.NewReader(deepBadDoc))
	c2 := newDeep()
	if err := dec.Decode(c2); err == nil {
		t.Fatal("expected failure")
	}
	asTypeError(t, err)
	if !reflect.DeepEqual(c, c2) {
		t.Fatalf("decoder failure left a different graph:\natomic:  %#v\ndecoder: %#v", c, c2)
	}
}

// Requirement 2: all failure classes share one commit boundary, while the
// decoder keeps consuming the stream afterwards.
func TestFailureClassesKeepBoundary(t *testing.T) {
	cases := []struct {
		name string
		data string
		want string
	}{
		{"truncated sequence", "a: 1\nb: [2,", "did not find expected"},
		{"truncated nested flow", "v:\n- [A,", "did not find expected node content"},
		{"syntax error", "a:\n  1:\nb\n  2:", "could not find expected ':'"},
		{"unknown anchor", "a: *missing\n", "unknown anchor 'missing'"},
		{"unknown merge anchor", "a: 1\n<<: *missing\n", "unknown anchor 'missing'"},
		{"alias cycle", "a: &a\n  b: *a\n", "contains itself"},
		{"merge scalar", "a: 1\n<<: 5\n", "map merge requires map or sequence of maps"},
		{"merge scalar sequence", "<<: [1, 2]\n", "map merge requires map or sequence of maps"},
		{"explicit bad float", "v: !!float 'error'\n", "cannot decode"},
		{"invalid binary", "a: !!binary ==\n", "invalid base64 data"},
		{"duplicate key", "a: 1\na: 2\n", "already defined"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var target interface{} = "sentinel"
			err := yaml.UnmarshalAtomic([]byte(tc.data), &target)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want error containing %q, got %v", tc.want, err)
			}
			if target != "sentinel" {
				t.Fatalf("target committed despite failure: %#v", target)
			}
		})
	}
}

func TestFatalDocumentThenNext(t *testing.T) {
	dec := yaml.NewAtomicDecoder(strings.NewReader("a: 1\n<<: 5\n---\n" + goodDoc))
	c := newCfg()

	err := dec.Decode(c)
	if err == nil || !strings.Contains(err.Error(), "map merge requires map or sequence of maps") {
		t.Fatalf("unexpected first error: %v", err)
	}
	var te *yaml.TypeError
	if errors.As(err, &te) {
		t.Fatalf("merge failure should be fatal, not TypeError: %v", err)
	}
	assertKept(t, c)

	if err := dec.Decode(c); err != nil {
		t.Fatalf("document after failure should decode: %v", err)
	}
	assertCommitted(t, c)
}

// Short reads and truncation exercise the parser buffering, not the commit
// boundary itself.
type chunkReader struct {
	data []byte
	pos  int
	step int
}

func (r *chunkReader) Read(p []byte) (int, error) {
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

func TestShortReads(t *testing.T) {
	for _, step := range []int{1, 2, 3, 7} {
		t.Run(fmt.Sprintf("step=%d", step), func(t *testing.T) {
			dec := yaml.NewAtomicDecoder(&chunkReader{data: []byte(stream), step: step})
			c := newCfg()
			if err := dec.Decode(c); err == nil {
				t.Fatal("first document should fail")
			}
			assertKept(t, c)
			if err := dec.Decode(c); err != nil {
				t.Fatalf("second document should decode: %v", err)
			}
			assertCommitted(t, c)
		})
	}
}

func TestTruncatedInput(t *testing.T) {
	c := newCfg()
	dec := yaml.NewAtomicDecoder(strings.NewReader("a: 1\nb: [2,"))
	if err := dec.Decode(c); err == nil || !strings.Contains(err.Error(), "did not find expected") {
		t.Fatalf("want truncation error, got %v", err)
	}
	assertKept(t, c)

	c2 := newCfg()
	if err := yaml.UnmarshalAtomic([]byte("a: 1\nb: [2,"), c2); err == nil {
		t.Fatal("want truncation error")
	}
	assertKept(t, c2)
}

// Successful merges and explicit tags commit normally.
func TestMergeAndTagsSuccess(t *testing.T) {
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
	c := &mergeCfg{}
	if err := yaml.UnmarshalAtomic([]byte(doc), c); err != nil {
		t.Fatalf("merge decode failed: %v", err)
	}
	if c.A != 5 || !reflect.DeepEqual(c.B, []int{8}) || c.C != "keep" {
		t.Fatalf("merge result mismatch: %+v", c)
	}

	c2 := newCfg()
	if err := yaml.UnmarshalAtomic([]byte("a: !!int 42\nb: [!!int 1, !!int 2]\n"), c2); err != nil {
		t.Fatalf("explicit-tag decode failed: %v", err)
	}
	if c2.A != 42 || !reflect.DeepEqual(c2.B, []int{1, 2}) {
		t.Fatalf("tagged values mismatch: A=%d B=%#v", c2.A, c2.B)
	}
}

func TestSuccessMergesSparsely(t *testing.T) {
	c := newCfg()
	if err := yaml.UnmarshalAtomic([]byte("a: 5\n"), c); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.A != 5 || !reflect.DeepEqual(c.B, []int{8}) {
		t.Fatalf("sparse commit mismatch: A=%d B=%#v", c.A, c.B)
	}

	c = newCfg()
	if err := yaml.UnmarshalAtomic([]byte("b: null\n"), c); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.A != 9 || c.B != nil {
		t.Fatalf("null commit mismatch: A=%d B=%#v", c.A, c.B)
	}
}

func TestNilReferencesStayNil(t *testing.T) {
	type ptrCfg struct {
		P *child
		B []int
		A int
	}
	c := &ptrCfg{}
	err := yaml.UnmarshalAtomic([]byte("a: bad\nb: [1, x]\np:\n  id: 5\n  meta: {x: y}\n"), c)
	if err == nil {
		t.Fatal("expected errors")
	}
	if c.P != nil || c.B != nil || c.A != 0 {
		t.Fatalf("nil references were committed after failure: %#v", c)
	}

	if err := yaml.UnmarshalAtomic([]byte("a: 2\nb: [3, 4]\np:\n  id: 9\n  meta: {q: z}\n"), c); err != nil {
		t.Fatalf("good document failed: %v", err)
	}
	if c.A != 2 || !reflect.DeepEqual(c.B, []int{3, 4}) || c.P == nil || c.P.ID != 9 {
		t.Fatalf("commit mismatch: %#v", c)
	}
}

type custom struct {
	V   int
	Bad []int
}

func (c *custom) UnmarshalYAML(n *yaml.Node) error {
	var raw struct {
		V   int   `yaml:"v"`
		Bad []int `yaml:"bad"`
	}
	if err := n.Decode(&raw); err != nil {
		return err
	}
	c.V, c.Bad = raw.V, raw.Bad
	return nil
}

func TestCustomUnmarshalerBoundary(t *testing.T) {
	c := &custom{V: 99, Bad: []int{7}}
	err := yaml.UnmarshalAtomic([]byte("v: 1\nbad: [2, x]\n"), c)
	if err == nil {
		t.Fatal("expected TypeError")
	}
	asTypeError(t, err)
	if c.V != 99 || !reflect.DeepEqual(c.Bad, []int{7}) {
		t.Fatalf("custom target mutated: %#v", c)
	}

	c2 := &custom{}
	if err := yaml.UnmarshalAtomic([]byte("v: 1\nbad: [2, 3]\n"), c2); err != nil {
		t.Fatalf("custom success failed: %v", err)
	}
	if c2.V != 1 || !reflect.DeepEqual(c2.Bad, []int{2, 3}) {
		t.Fatalf("custom success not committed: %#v", c2)
	}
}

func TestDefaultStaysNonAtomic(t *testing.T) {
	dec := yaml.NewDecoder(strings.NewReader(stream))
	c := newCfg()
	if err := dec.Decode(c); err == nil {
		t.Fatal("expected type error")
	}
	if c.A != 1 || !reflect.DeepEqual(c.B, []int{2}) {
		t.Fatalf("default decoder changed: A=%d B=%#v", c.A, c.B)
	}
	if err := dec.Decode(c); err != nil {
		t.Fatalf("second document should decode: %v", err)
	}
	assertCommitted(t, c)

	dec = yaml.NewDecoder(strings.NewReader(stream))
	dec.Atomic(true)
	dec.Atomic(false)
	c = newCfg()
	if err := dec.Decode(c); err == nil {
		t.Fatal("expected type error")
	}
	if c.A != 1 || !reflect.DeepEqual(c.B, []int{2}) {
		t.Fatalf("Atomic(false) should be legacy: A=%d B=%#v", c.A, c.B)
	}
}

// A successful atomic decode must match a default decode value-for-value.
func TestSuccessParity(t *testing.T) {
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
	def, atom := newDeep(), newDeep()
	if err := yaml.Unmarshal([]byte(doc), def); err != nil {
		t.Fatalf("default decode: %v", err)
	}
	if err := yaml.UnmarshalAtomic([]byte(doc), atom); err != nil {
		t.Fatalf("atomic decode: %v", err)
	}
	if !reflect.DeepEqual(def, atom) {
		t.Fatalf("atomic success differs:\ndefault: %#v\natomic:  %#v", def, atom)
	}
}
