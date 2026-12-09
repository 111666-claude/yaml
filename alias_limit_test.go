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

package yaml_test

import (
	"errors"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func checkAliasLimitError(t *testing.T, err error, limit int) {
	t.Helper()
	if err == nil {
		t.Fatalf("limit %d: expected an alias-limit error, got nil", limit)
	}
	if !errors.Is(err, yaml.ErrAliasLimitExceeded) {
		t.Fatalf("limit %d: expected an error wrapping ErrAliasLimitExceeded, got %T: %v", limit, err, err)
	}
}

// The canonical document from the requirement: three plain aliases are
// rejected at a limit of 2 and accepted at a limit of 3.
func TestAliasLimitTripleAlias(t *testing.T) {
	const data = "base: &x {a: 1}\nitems: [*x, *x, *x]\n"

	var out map[string]interface{}
	err := yaml.UnmarshalWithAliasLimit([]byte(data), &out, 2)
	checkAliasLimitError(t, err, 2)

	out = nil
	if err := yaml.UnmarshalWithAliasLimit([]byte(data), &out, 3); err != nil {
		t.Fatalf("limit 3 must accept exactly three dereferences: %v", err)
	}
	items, ok := out["items"].([]interface{})
	if !ok || len(items) != 3 {
		t.Fatalf("unexpected decoded value: %#v", out)
	}
	for _, item := range items {
		m, ok := item.(map[string]interface{})
		if !ok || m["a"] != 1 {
			t.Fatalf("unexpected decoded item: %#v", item)
		}
	}

	// The boundary is exact and deterministic in both directions.
	if err := yaml.UnmarshalWithAliasLimit([]byte(data), &out, 1); !errors.Is(err, yaml.ErrAliasLimitExceeded) {
		t.Fatalf("limit 1: expected alias-limit error, got %v", err)
	}

	// Defining the anchor itself does not consume the budget.
	const anchored = "base: &x {a: 1}\nitems: [*x]\n"
	if err := yaml.UnmarshalWithAliasLimit([]byte(anchored), &out, 1); err != nil {
		t.Fatalf("one dereference plus one anchor must pass at limit 1: %v", err)
	}

	// A non-positive limit disables the explicit budget, and the default
	// Unmarshal entry point imposes none.
	for _, limit := range []int{0, -1} {
		out = nil
		if err := yaml.UnmarshalWithAliasLimit([]byte(data), &out, limit); err != nil {
			t.Fatalf("limit %d must disable the explicit budget: %v", limit, err)
		}
	}
	out = nil
	if err := yaml.Unmarshal([]byte(data), &out); err != nil {
		t.Fatalf("default Unmarshal must keep the historical behavior: %v", err)
	}
}

// Nested aliases are counted once per expansion, not once per anchor, and
// the rejection is not based on the size of the input document.
func TestAliasLimitCountsNestedAliases(t *testing.T) {
	// Dereferences: b's body expands *a twice (2), and items expands *b once
	// (1) before re-expanding the two *a nodes inside b's body (2), then
	// expands *a once more directly (1), for six in total. Counting distinct
	// anchors would give two, and counting input bytes gives none.
	const data = "a: &a {x: 1}\nb: &b [*a, *a]\nitems: [*b, *a]\n"

	var out map[string]interface{}
	if err := yaml.UnmarshalWithAliasLimit([]byte(data), &out, 6); err != nil {
		t.Fatalf("six dereferences must pass at limit 6: %v", err)
	}
	checkAliasLimitError(t, yaml.UnmarshalWithAliasLimit([]byte(data), &out, 5), 5)

	// The document is tiny, but the small budget still rejects it.
	if len(data) > 100 {
		t.Fatalf("expected a small document, got %d bytes", len(data))
	}
}

// Aliases referenced from "<<" merge keys count, whether the merge value is
// a single alias or a sequence of aliases.
func TestAliasLimitCountsMergeAliases(t *testing.T) {
	const data = "" +
		"defaults: &defaults {a: 1, b: 2}\n" +
		"other: &other {c: 3}\n" +
		"merged:\n" +
		"  <<: [*defaults, *other]\n" +
		"  d: 4\n"

	var out map[string]interface{}
	if err := yaml.UnmarshalWithAliasLimit([]byte(data), &out, 2); err != nil {
		t.Fatalf("two merge dereferences must pass at limit 2: %v", err)
	}
	merged, ok := out["merged"].(map[string]interface{})
	if !ok {
		t.Fatalf("unexpected decoded value: %#v", out)
	}
	if merged["a"] != 1 || merged["b"] != 2 || merged["c"] != 3 || merged["d"] != 4 {
		t.Fatalf("merge did not apply: %#v", merged)
	}
	checkAliasLimitError(t, yaml.UnmarshalWithAliasLimit([]byte(data), &out, 1), 1)

	// A merge alias nested inside an aliased value is also a dereference:
	// decoding overlay's merge counts one, and decoding the *overlay alias
	// counts one more plus a re-expansion of the merge inside its body.
	const nested = "base: &base {a: 1}\noverlay: &overlay {<<: *base, b: 2}\ncopy: *overlay\n"
	var nestedOut map[string]interface{}
	if err := yaml.UnmarshalWithAliasLimit([]byte(nested), &nestedOut, 2); !errors.Is(err, yaml.ErrAliasLimitExceeded) {
		t.Fatalf("the nested merge alias must count: got %v", err)
	}
	if err := yaml.UnmarshalWithAliasLimit([]byte(nested), &nestedOut, 3); err != nil {
		t.Fatalf("three dereferences (two merges plus the outer alias) must pass at limit 3: %v", err)
	}
}

// The limited Decoder counts plain aliases and merge aliases in the same
// document, gives every document a fresh budget, and keeps working after a
// document is rejected.
func TestAliasLimitDecoderPerDocument(t *testing.T) {
	const stream = "" +
		"base: &x {a: 1}\n" +
		"copy: *x\n" +
		"merged:\n" +
		"  <<: *x\n" +
		"---\n" +
		"base: &y {b: 2}\n" +
		"items: [*y, *y]\n"

	// The first document performs two dereferences.
	dec := yaml.NewDecoderWithAliasLimit(strings.NewReader(stream), 2)
	var first map[string]interface{}
	if err := dec.Decode(&first); err != nil {
		t.Fatalf("plain alias plus merge alias must pass at limit 2: %v", err)
	}
	if first["copy"].(map[string]interface{})["a"] != 1 {
		t.Fatalf("unexpected first document: %#v", first)
	}
	if merged, ok := first["merged"].(map[string]interface{}); !ok || merged["a"] != 1 {
		t.Fatalf("merge key did not apply: %#v", first["merged"])
	}

	var second map[string]interface{}
	if err := dec.Decode(&second); err != nil {
		t.Fatalf("the second document must get a fresh budget: %v", err)
	}
	items, ok := second["items"].([]interface{})
	if !ok || len(items) != 2 || items[0].(map[string]interface{})["b"] != 2 {
		t.Fatalf("unexpected second document: %#v", second)
	}

	// A rejection on the first document does not stop the second one.
	// The first document dereferences three aliases, the second only two,
	// so a limit of 2 rejects exactly the first document.
	const recoverable = "" +
		"base: &x {a: 1}\nitems: [*x, *x, *x]\n" +
		"---\n" +
		"base: &y {b: 2}\nitems: [*y, *y]\n"
	dec = yaml.NewDecoderWithAliasLimit(strings.NewReader(recoverable), 2)
	var rejected interface{}
	checkAliasLimitError(t, dec.Decode(&rejected), 2)
	var recovered map[string]interface{}
	if err := dec.Decode(&recovered); err != nil {
		t.Fatalf("decoder must remain usable after a limit failure: %v", err)
	}
	if items, ok := recovered["items"].([]interface{}); !ok || len(items) != 2 {
		t.Fatalf("unexpected second document: %#v", recovered)
	}

	// The setter and the alias constructors are equivalent.
	dec = yaml.NewDecoder(strings.NewReader(stream))
	dec.SetAliasLimit(1)
	var v interface{}
	checkAliasLimitError(t, dec.Decode(&v), 1)
	dec = yaml.NewDecoder(strings.NewReader(stream), yaml.WithMaxAliases(3))
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("WithMaxAliases(3) must accept the first document: %v", err)
	}
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("WithMaxAliases(3) must accept the second document: %v", err)
	}
	dec = yaml.NewDecoderWithMaxAliases(strings.NewReader(stream), 1)
	if err := dec.Decode(&v); !errors.Is(err, yaml.ErrAliasLimitExceeded) {
		t.Fatalf("NewDecoderWithMaxAliases: expected alias-limit error, got %v", err)
	}
}

// The explicit budget does not replace the existing cycle detection or the
// ratio-based excessive-aliasing heuristic.
func TestAliasLimitKeepsExistingProtections(t *testing.T) {
	const cyclic = "a: &a\n  b: *a\n"
	var v interface{}
	for _, limit := range []int{0, 1} {
		var err error
		if limit == 0 {
			err = yaml.Unmarshal([]byte(cyclic), &v)
		} else {
			err = yaml.UnmarshalWithAliasLimit([]byte(cyclic), &v, limit)
		}
		if err == nil || !strings.Contains(err.Error(), "contains itself") {
			t.Fatalf("limit %d: expected the cycle error, got %v", limit, err)
		}
	}

	// The default protections still reject an exponential alias bomb.
	const bomb = "" +
		"a: &a [00,00,00,00,00,00,00,00,00]\n" +
		"b: &b [*a,*a,*a,*a,*a,*a,*a,*a,*a]\n" +
		"c: &c [*b,*b,*b,*b,*b,*b,*b,*b,*b]\n" +
		"d: &d [*c,*c,*c,*c,*c,*c,*c,*c,*c]\n" +
		"e: &e [*d,*d,*d,*d,*d,*d,*d,*d,*d]\n" +
		"f: &f [*e,*e,*e,*e,*e,*e,*e,*e,*e]\n" +
		"g: &g [*f,*f,*f,*f,*f,*f,*f,*f,*f]\n" +
		"h: &h [*g,*g,*g,*g,*g,*g,*g,*g,*g]\n" +
		"i: &i [*h,*h,*h,*h,*h,*h,*h,*h,*h]\n"
	if err := yaml.Unmarshal([]byte(bomb), &v); err == nil || !strings.Contains(err.Error(), "excessive aliasing") {
		t.Fatalf("default protections must still reject an alias bomb, got %v", err)
	}
	// An explicit limit rejects even earlier, as an alias-limit error.
	checkAliasLimitError(t, yaml.UnmarshalWithAliasLimit([]byte(bomb), &v, 8), 8)
}

func TestNodeDecodeWithAliasLimit(t *testing.T) {
	const data = "base: &x {a: 1}\nitems: [*x, *x, *x]\n"
	var node yaml.Node
	if err := yaml.Unmarshal([]byte(data), &node); err != nil {
		t.Fatalf("parsing into a Node must succeed: %v", err)
	}

	var out map[string]interface{}
	checkAliasLimitError(t, node.DecodeWithAliasLimit(&out, 2), 2)
	if err := node.DecodeWithAliasLimit(&out, 3); err != nil {
		t.Fatalf("Node.DecodeWithAliasLimit at limit 3 must pass: %v", err)
	}
	if items, ok := out["items"].([]interface{}); !ok || len(items) != 3 {
		t.Fatalf("unexpected decoded value: %#v", out)
	}
}
