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

package yaml

import (
	"reflect"
)

// This file implements the explicit atomic decoding mode.
//
// Unmarshal and Decoder.Decode decode directly into the caller's value, so a
// document that fails part-way through type conversion has already overwritten
// the fields decoded before the failure. That historical behavior is
// preserved. Atomic mode instead decodes the document into a deep copy of the
// current target and replaces the target only after the whole document has
// parsed, resolved its aliases and merge keys, and decoded without type
// errors. On failure the staging copy is discarded, which leaves every
// pre-existing nested map, slice, pointer and scalar value of the target
// exactly as it was before the call.

// UnmarshalAtomic decodes the first YAML document found within the in byte
// slice and assigns decoded values into the out value using atomic commit
// semantics.
//
// Unlike Unmarshal, out is not modified unless the entire document decodes
// successfully: syntax errors, unknown or cyclic aliases, invalid merge keys,
// and any type mismatches prevent the commit. When type errors occur the
// returned error is a *TypeError carrying the same details Unmarshal would
// report, and the target keeps its previous contents, including nested maps,
// slices and pointers that an ordinary partial decode would already have
// overwritten.
//
// On success the document is decoded into a deep copy of the previous target
// state with the same per-field rules as Unmarshal (fields absent from the
// YAML document keep their values), and the result replaces the target.
func UnmarshalAtomic(in []byte, out interface{}) (err error) {
	defer handleErr(&err)
	d := newDecoder()
	p := newParser(in)
	defer p.destroy()
	node := p.parse()
	if node == nil {
		// Empty input: Unmarshal does nothing in this case as well, so
		// there is nothing to commit.
		return nil
	}
	return d.decodeAtomic(node, indirectDecodeTarget(out))
}

// UnmarshalWithAtomic selects atomic commit semantics for the one-shot
// decoding of the first YAML document found within in.
//
// A leading enable argument may be supplied for option-style callers:
// UnmarshalWithAtomic(in, out, true) selects atomic mode, while
// UnmarshalWithAtomic(in, out, false) behaves exactly like Unmarshal.
// Calling it without the enable argument is equivalent to UnmarshalAtomic.
func UnmarshalWithAtomic(in []byte, out interface{}, enable ...bool) error {
	if len(enable) > 0 && !enable[0] {
		return Unmarshal(in, out)
	}
	return UnmarshalAtomic(in, out)
}

// DecodeOption configures the one-shot UnmarshalWithOptions entry point.
type DecodeOption func(*decodeOptions)

type decodeOptions struct {
	atomic bool
}

// AtomicDecode returns a DecodeOption that selects atomic commit semantics
// for UnmarshalWithOptions.
func AtomicDecode() DecodeOption {
	return func(o *decodeOptions) {
		o.atomic = true
	}
}

// WithAtomicDecode is an alias for AtomicDecode.
func WithAtomicDecode() DecodeOption {
	return AtomicDecode()
}

// UnmarshalWithOptions decodes the first YAML document within in into out
// using the supplied options. With no options it behaves exactly like
// Unmarshal. Pass AtomicDecode (or WithAtomicDecode) to enable atomic commit
// semantics.
func UnmarshalWithOptions(in []byte, out interface{}, options ...DecodeOption) error {
	cfg := &decodeOptions{}
	for _, option := range options {
		if option != nil {
			option(cfg)
		}
	}
	if !cfg.atomic {
		return Unmarshal(in, out)
	}
	return UnmarshalAtomic(in, out)
}

// indirectDecodeTarget mirrors the pointer dereferencing performed by the
// Unmarshal and Decoder.Decode entry points: it returns the settable value
// that decoding should write into.
func indirectDecodeTarget(out interface{}) reflect.Value {
	v := reflect.ValueOf(out)
	if v.Kind() == reflect.Ptr && !v.IsNil() {
		v = v.Elem()
	}
	return v
}

// decodeAtomic decodes n into a deep copy of out and, on full success,
// commits the staged value back into out. The decoder d is expected to be a
// fresh decoder for this document so its terror list is document-scoped.
func (d *decoder) decodeAtomic(n *Node, out reflect.Value) error {
	if !out.IsValid() || !out.CanSet() {
		// The target cannot be written through reflection (for example a
		// nil pointer or a value passed by copy). There is no commit
		// boundary to provide, so fall back to the ordinary path and keep
		// its historical error and panic behavior.
		d.unmarshal(n, out)
		if len(d.terrors) > 0 {
			return &TypeError{d.terrors}
		}
		return nil
	}
	stage := deepCopyValue(out)
	d.unmarshal(n, stage)
	if len(d.terrors) > 0 {
		return &TypeError{d.terrors}
	}
	out.Set(stage)
	return nil
}

// deepCopyKey identifies a reference-bearing value in the source graph so
// that shared and cyclic references are duplicated once and reconnected.
// The type and, for slices, the length and capacity are part of the key so
// that distinct views over the same backing array are not conflated.
type deepCopyKey struct {
	kind reflect.Kind
	typ  reflect.Type
	ptr  uintptr
	len  int
	cap  int
}

// deepCopier duplicates a Go value graph through reflection.
type deepCopier struct {
	seen map[deepCopyKey]reflect.Value
}

// deepCopyValue returns a settable deep copy of v with the same dynamic type.
// Reference-bearing values (pointers, interfaces, maps and slices) are
// recursively duplicated so that decoding the copy cannot mutate nested
// structures reachable from the original value. Shared references keep their
// sharing topology and cyclic graphs terminate. Scalar values are copied
// directly.
func deepCopyValue(v reflect.Value) reflect.Value {
	if !v.IsValid() {
		return v
	}
	c := &deepCopier{seen: make(map[deepCopyKey]reflect.Value)}
	dst := reflect.New(v.Type()).Elem()
	c.copyInto(dst, v)
	return dst
}

// copyInto copies src into dst, which must be settable and have the same
// type as src.
func (c *deepCopier) copyInto(dst, src reflect.Value) {
	if !src.IsValid() {
		return
	}
	switch src.Kind() {
	case reflect.Ptr:
		if src.IsNil() {
			return
		}
		key := deepCopyKey{kind: src.Kind(), typ: src.Type(), ptr: src.Pointer()}
		if replacement, ok := c.seen[key]; ok {
			dst.Set(replacement)
			return
		}
		ptr := reflect.New(src.Type().Elem())
		c.seen[key] = ptr
		c.copyInto(ptr.Elem(), src.Elem())
		dst.Set(ptr)

	case reflect.Interface:
		if src.IsNil() {
			return
		}
		concrete := src.Elem()
		copied := reflect.New(concrete.Type()).Elem()
		c.copyInto(copied, concrete)
		dst.Set(copied)

	case reflect.Map:
		if src.IsNil() {
			return
		}
		key := deepCopyKey{kind: src.Kind(), typ: src.Type(), ptr: src.Pointer()}
		if replacement, ok := c.seen[key]; ok {
			dst.Set(replacement)
			return
		}
		copied := reflect.MakeMapWithSize(src.Type(), src.Len())
		c.seen[key] = copied
		iter := src.MapRange()
		for iter.Next() {
			keyCopy := reflect.New(iter.Key().Type()).Elem()
			c.copyInto(keyCopy, iter.Key())
			valCopy := reflect.New(iter.Value().Type()).Elem()
			c.copyInto(valCopy, iter.Value())
			copied.SetMapIndex(keyCopy, valCopy)
		}
		dst.Set(copied)

	case reflect.Slice:
		if src.IsNil() {
			return
		}
		key := deepCopyKey{
			kind: src.Kind(),
			typ:  src.Type(),
			ptr:  src.Pointer(),
			len:  src.Len(),
			cap:  src.Cap(),
		}
		if replacement, ok := c.seen[key]; ok {
			dst.Set(replacement)
			return
		}
		copied := reflect.MakeSlice(src.Type(), src.Len(), src.Len())
		c.seen[key] = copied
		for i := 0; i < src.Len(); i++ {
			c.copyInto(copied.Index(i), src.Index(i))
		}
		dst.Set(copied)

	case reflect.Array:
		// A typed assignment copies the raw array, then reference-bearing
		// elements are duplicated recursively.
		dst.Set(src)
		for i := 0; i < src.Len(); i++ {
			if elem := dst.Index(i); elem.CanSet() {
				c.copyInto(elem, src.Index(i))
			}
		}

	case reflect.Struct:
		// A typed assignment copies the complete struct representation,
		// including fields that are not exported.
		dst.Set(src)
		// Recursively duplicate every exported field so maps, slices and
		// pointers buried inside nested value structs or arrays do not alias
		// the original graph. Unexported fields cannot be replaced through
		// reflection; the YAML decoder never writes them directly, and
		// custom UnmarshalYAML implementations run on the staged receiver.
		for i := 0; i < src.NumField(); i++ {
			if field := dst.Field(i); field.CanSet() {
				c.copyInto(field, src.Field(i))
			}
		}

	default:
		dst.Set(src)
	}
}
