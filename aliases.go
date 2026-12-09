//
// Copyright (c) 2011-2019 Canonical Ltd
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
	"errors"
	"io"
	"reflect"
)

// ErrAliasLimitExceeded is returned when decoding a document dereferences
// more aliases than the explicit limit configured via the limited entry
// points (UnmarshalWithAliasLimit, NewDecoderWithAliasLimit,
// Decoder.SetAliasLimit, and the WithAliasLimit option).
//
// The limit counts every alias dereference performed while decoding one
// document: plain aliases, aliases nested inside other aliased values, and
// aliases referenced by "<<" merge keys. Unlike the historical ratio-based
// protection, this budget is independent of the input size, so a small but
// heavily aliased document is rejected promptly.
//
// Errors returned by the decoding entry points wrap this value, so callers
// may test for it with errors.Is.
var ErrAliasLimitExceeded = errors.New("document exceeds the configured alias limit")

// ErrAliasLimit and ErrTooManyAliases are aliases for ErrAliasLimitExceeded
// provided for callers that prefer those names.
var (
	ErrAliasLimit     = ErrAliasLimitExceeded
	ErrTooManyAliases = ErrAliasLimitExceeded
)

// DecoderOption configures a Decoder created with NewDecoder or
// NewDecoderWithOptions.
type DecoderOption func(*Decoder)

// WithAliasLimit returns a DecoderOption that sets the maximum number of
// alias dereferences allowed per document. A non-positive value disables
// the explicit limit, which is the default.
//
// See Decoder.SetAliasLimit for details.
func WithAliasLimit(maxAliases int) DecoderOption {
	return func(dec *Decoder) {
		dec.SetAliasLimit(maxAliases)
	}
}

// WithMaxAliases is an alias for WithAliasLimit.
func WithMaxAliases(maxAliases int) DecoderOption {
	return WithAliasLimit(maxAliases)
}

// SetAliasLimit sets the maximum number of alias dereferences that may be
// performed while decoding a single YAML document with dec. Plain aliases,
// aliases nested within aliased values, and aliases used as the value of a
// "<<" merge key all count towards the budget; defining an anchor does not.
//
// Each call to Decode starts a fresh budget, so the limit applies per
// document rather than per stream. A document that dereferences exactly
// maxAliases aliases is accepted; the next dereference fails with an error
// wrapping ErrAliasLimitExceeded. Because decoding stops as soon as the
// budget is crossed, the cost of rejecting an alias bomb is proportional to
// the limit rather than to the expansion size.
//
// The explicit limit is enforced in addition to the existing structural
// protections, which remain unchanged, including the detection of cyclic
// alias references and the ratio-based excessive-aliasing heuristic. A
// value of zero or less disables the explicit limit, preserving the
// historical behavior of Unmarshal and NewDecoder.
func (dec *Decoder) SetAliasLimit(maxAliases int) {
	if maxAliases < 0 {
		maxAliases = 0
	}
	dec.maxAliases = maxAliases
}

// SetMaxAliases is an alias for SetAliasLimit.
func (dec *Decoder) SetMaxAliases(maxAliases int) {
	dec.SetAliasLimit(maxAliases)
}

// AliasLimit returns the currently configured per-document alias
// dereference limit. A value of zero means the explicit limit is disabled.
func (dec *Decoder) AliasLimit() int {
	return dec.maxAliases
}

// MaxAliases is an alias for AliasLimit.
func (dec *Decoder) MaxAliases() int {
	return dec.AliasLimit()
}

// NewDecoderWithAliasLimit returns a new Decoder that reads from r and
// allows at most maxAliases alias dereferences per document. A non-positive
// value disables the explicit limit.
//
// It is equivalent to NewDecoder(r) followed by Decoder.SetAliasLimit.
func NewDecoderWithAliasLimit(r io.Reader, maxAliases int) *Decoder {
	return NewDecoder(r, WithAliasLimit(maxAliases))
}

// NewDecoderWithMaxAliases is an alias for NewDecoderWithAliasLimit.
func NewDecoderWithMaxAliases(r io.Reader, maxAliases int) *Decoder {
	return NewDecoderWithAliasLimit(r, maxAliases)
}

// UnmarshalWithAliasLimit decodes the first document found within the in
// byte slice and assigns decoded values into the out value, exactly like
// Unmarshal, but rejects the document when decoding it dereferences more
// than maxAliases aliases. A non-positive value disables the explicit limit.
//
// The returned error wraps ErrAliasLimitExceeded when the budget is
// crossed. The default Unmarshal entry point is unchanged and has no
// explicit alias limit.
func UnmarshalWithAliasLimit(in []byte, out interface{}, maxAliases int) error {
	return unmarshal(in, out, false, maxAliases)
}

// UnmarshalWithMaxAliases is an alias for UnmarshalWithAliasLimit.
func UnmarshalWithMaxAliases(in []byte, out interface{}, maxAliases int) error {
	return UnmarshalWithAliasLimit(in, out, maxAliases)
}

// DecodeWithAliasLimit decodes the node and stores its data into the value
// pointed to by v, rejecting the document when decoding it dereferences more
// than maxAliases aliases. A non-positive value disables the explicit limit.
//
// See Node.Decode and UnmarshalWithAliasLimit for details.
func (n *Node) DecodeWithAliasLimit(v interface{}, maxAliases int) (err error) {
	d := newDecoder()
	d.maxAliases = maxAliases
	defer handleErr(&err)
	out := reflect.ValueOf(v)
	if out.Kind() == reflect.Ptr && !out.IsNil() {
		out = out.Elem()
	}
	d.unmarshal(n, out)
	if len(d.terrors) > 0 {
		return &TypeError{d.terrors}
	}
	return nil
}
