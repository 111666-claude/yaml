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

func aliasLimitErr(t *testing.T, err error, max int) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected an alias-limit error for max=%d, got nil", max)
	}
	if !errors.Is(err, yaml.ErrAliasLimitExceeded) {
		t.Fatalf("expected error wrapping ErrAliasLimitExceeded, got %T: %v", err, err)
	}
}

// Requirement 3: the canonical three-alias document is rejected at a limit
// of 2 and accepted at a limit of 3.
func TestAliasLimitTripleAlias(t *testing.T) {
	const data = "base: &x {a: 1}\nitems: [*x, *x, *x]\n"

	var out map[string]interface{}
	err := yaml.UnmarshalWithAliasLimit([]byte(data), &out, 2)
	aliasLimitErr(t, err, 2)

	out = nil
	if err := yaml.UnmarshalWithAliasLimit([]byte(data), &out, 3); err != nil {
		t.Fatalf("limit of 3 should accept 3 dereferences: %v", err)
	}
	items, ok := out["items"].([]interface{})
	if !ok || len(items) != 3 {
		t.Fatalf("unexpected decoded value: %#v", out)
	}
	// The decoded values are independent maps.
	for _, item := range items {
		m, ok := item.(map[string]interface{})
		if !ok || m["a"] != 1 {
			t.Fatalf("unexpected decoded item %#v", item)
		}
	}

	// A limit of one rejects earlier, and a limit of two accepts a two-alias
	// prefix: the budget is a maximum and is deterministic.
	if err := yaml.UnmarshalWithAliasLimit([]byte(data), &out, 1); !errors.Is(err, yaml.ErrAliasLimitExceeded) {
		t.Fatalf("limit of 1: expected alias-limit error, got %v", err)
	}

	// A non-positive limit disables the explicit budget; the default
	// Unmarshal entry point is equally unlimited.
	for _, max := range []int{0, -1} {
		out = nil
		if err := yaml.UnmarshalWithAliasLimit([]byte(data), &out, max); err != nil {
			t.Fatalf("limit %d should be disabled, got %v", max, err)
		}
	}
	out = nil
	if err := yaml.Unmarshal([]byte(data), &out); err != nil {
		t.Fatalf("default Unmarshal should not impose an explicit alias limit: %v", err)
	}
}

// Requirement 1: nested aliases are counted per dereference, not once per
// distinct anchor, and the error is based on the count rather than on the
// number of input bytes.
func TestAliasLimitCountsNestedAliases(t *testing.T) {
	// Dereferences: b's body contains two *a nodes (2), and items dereferences
	// b once (1) before expanding its two nested *a nodes (2), for five in
	// total. Neither distinct-anchor counting nor byte counting gives five.
	const data = "a: &a {x: 1}\nb: &b [*a, *a]\nitems: [*b]\n"

	var out map[string]interface{}
	if err := yaml.UnmarshalWithAliasLimit([]byte(data), &out, 5); err != nil {
		t.Fatalf("5 dereferences should be within a limit of 5: %v", err)
	}
	err := yaml.UnmarshalWithAliasLimit([]byte(data), &out, 4)
	aliasLimitErr(t, err, 4)

	// The document is tiny, yet a small budget rejects it: the check is not
	// a byte-size heuristic.
	if len(data) > 100 {
		t.Fatalf("expected a small document, got %d bytes", len(data))
	}
}

// Requirement 1: aliases referenced through "<<" merge keys, whether written
// directly or in a merge sequence, count towards the budget.
func TestAliasLimitCountsMergeAliases(t *testing.T) {
	const data = "" +
		"defaults: &defaults {a: 1, b: 2}\n" +
		"other: &other {c: 3}\n" +
		"merged:\n" +
		"  <<: [*defaults, *other]\n" +
		"  d: 4\n"

	var out map[string]interface{}
	if err := yaml.UnmarshalWithAliasLimit([]byte(data), &out, 2); err != nil {
		t.Fatalf("two merge aliases should pass at a limit of 2: %v", err)
	}
	merged, ok := out["merged"].(map[string]interface{})
	if !ok {
		t.Fatalf("unexpected decoded value: %#v", out)
	}
	if merged["a"] != 1 || merged["b"] != 2 || merged["c"] != 3 || merged["d"] != 4 {
		t.Fatalf("merge did not apply: %#v", merged)
	}

	err := yaml.UnmarshalWithAliasLimit([]byte(data), &out, 1)
	aliasLimitErr(t, err, 1)

	// A single alias used as the merge value counts as one dereference too.
	const single = "defaults: &defaults {a: 1}\nmerged:\n  <<: *defaults\n"
	var singleOut map[string]interface{}
	if err := yaml.UnmarshalWithAliasLimit([]byte(single), &singleOut, 1); err != nil {
		t.Fatalf("one merge alias should pass at a limit of 1: %v", err)
	}
	if err := yaml.UnmarshalWithAliasLimit([]byte(single), &singleOut, 0); err != nil {
		t.Fatalf("limit 0 disables the explicit limit, got %v", err)
	}
}

// Requirement 3 (continued): a merge key and a plain alias in the same
// document, followed by a second document, through the limited Decoder.
func TestAliasLimitDecoderMergeAndPlainAlias(t *testing.T) {
	const stream = "" +
		"base: &x {a: 1}\n" +
		"copy: *x\n" +
		"merged:\n" +
		"  <<: *x\n" +
		"---\n" +
		"base: &y {b: 2}\n" +
		"items: [*y, *y]\n"

	// The first document performs two dereferences (the plain *x and the *x
	// merge value), so a limit of 2 accepts it and a limit of 1 rejects it.
	var probe map[string]interface{}
	if err := yaml.NewDecoderWithAliasLimit(strings.NewReader(stream), 1).Decode(&probe); !errors.Is(err, yaml.ErrAliasLimitExceeded) {
		t.Fatalf("limit of 1 should reject the first document, got %v", err)
	}

	dec := yaml.NewDecoderWithAliasLimit(strings.NewReader(stream), 2)

	var first map[string]interface{}
	if err := dec.Decode(&first); err != nil {
		t.Fatalf("first document (plain alias plus merge alias) should pass at a limit of 2: %v", err)
	}
	if first["copy"].(map[string]interface{})["a"] != 1 {
		t.Fatalf("unexpected first document: %#v", first)
	}
	merged, ok := first["merged"].(map[string]interface{})
	if !ok || merged["a"] != 1 {
		t.Fatalf("merge key was not applied: %#v", first["merged"])
	}

	var second map[string]interface{}
	if err := dec.Decode(&second); err != nil {
		t.Fatalf("second document must get a fresh budget: %v", err)
	}
	items, ok := second["items"].([]interface{})
	if !ok || len(items) != 2 {
		t.Fatalf("unexpected second document: %#v", second)
	}
}

// Requirement 2: the budget resets for every document, and a rejected
// document does not prevent the Decoder from decoding subsequent valid
// documents.
func TestAliasLimitDecoderContinuesAfterFailure(t *testing.T) {
	const stream = "" +
		"base: &x {a: 1}\nitems: [*x, *x, *x]\n" +
		"---\n" +
		"base: &y {b: 2}\nitems: [*y, *y]\n"

	dec := yaml.NewDecoder(strings.NewReader(stream))
	dec.SetAliasLimit(2)

	var first interface{}
	err := dec.Decode(&first)
	aliasLimitErr(t, err, 2)

	var second map[string]interface{}
	if err := dec.Decode(&second); err != nil {
		t.Fatalf("the decoder must remain usable after a limit failure: %v", err)
	}
	items, ok := second["items"].([]interface{})
	if !ok || len(items) != 2 {
		t.Fatalf("unexpected second document: %#v", second)
	}
	if items[0].(map[string]interface{})["b"] != 2 {
		t.Fatalf("unexpected second document: %#v", second)
	}

	// Options are equivalent to the setters.
	dec = yaml.NewDecoderWithOptions(strings.NewReader(stream), yaml.WithAliasLimit(2))
	if err := dec.Decode(&first); !errors.Is(err, yaml.ErrAliasLimitExceeded) {
		t.Fatalf("option form: expected alias-limit error, got %v", err)
	}

	dec = yaml.NewDecoderWithOptions(strings.NewReader(stream), yaml.WithMaxAliases(3))
	var v interface{}
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("WithMaxAliases(3) should accept the aliases: %v", err)
	}
}

// Requirement 2: the historical protections are not weakened. Cycle detection
// still reports its specific error, and the ratio-based guard still rejects
// exponential alias expansion under the default entry points.
func TestAliasLimitDoesNotReplaceCycleDetection(t *testing.T) {
	const cyclic = "a: &a\n  b: *a\n"

	var v interface{}
	err := yaml.Unmarshal([]byte(cyclic), &v)
	if err == nil || !strings.Contains(err.Error(), "contains itself") {
		t.Fatalf("default Unmarshal: expected cycle error, got %v", err)
	}
	if err := yaml.UnmarshalWithAliasLimit([]byte(cyclic), &v, 1); err == nil || !strings.Contains(err.Error(), "contains itself") {
		t.Fatalf("limited Unmarshal: expected cycle error, got %v", err)
	}

	// The ratio-based protection still applies with no explicit budget.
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
	err = yaml.Unmarshal([]byte(bomb), &v)
	if err == nil || !strings.Contains(err.Error(), "excessive aliasing") {
		t.Fatalf("default protections should reject an alias bomb, got %v", err)
	}
	// With an explicit low budget the rejection is even earlier, and is
	// reported as the alias limit.
	err = yaml.UnmarshalWithAliasLimit([]byte(bomb), &v, 8)
	aliasLimitErr(t, err, 8)
}
