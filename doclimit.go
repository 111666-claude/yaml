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
)

// ErrDocumentTooLarge is returned when a YAML document uses more encoded
// input bytes than the per-document limit configured on a Decoder or
// passed to UnmarshalWithLimit (and the related limited entry points).
//
// The error is delivered through the usual Decode/Unmarshal error path,
// so it is also reported as a regular "yaml:" error.
var ErrDocumentTooLarge = errors.New("document is too large for the configured per-document byte limit")

// countDocBytes accounts for n encoded input bytes that the scanner has
// consumed for the document currently being parsed and enforces the
// configured per-document byte budget.
//
// The counter is advanced at the scanner's character-consumption points
// (skip/read/read_line/skip_line), which run in stream order. It is reset
// when a document-start indicator is scanned (see
// yaml_parser_fetch_document_indicator), so bytes the parser speculatively
// reads while looking ahead into a following document are attributed to
// that following document instead of the one currently being delivered.
//
// When the budget is exceeded the parse is aborted immediately via
// failDocTooLarge, which panics with a yamlError; the Decoder/Unmarshal
// call boundary recovers it into an ordinary error. Aborting at the
// crossing point keeps the amount of buffered input proportional to the
// limit rather than waiting until the whole document (or stream) has been
// parsed.
func (parser *yaml_parser_t) countDocBytes(n int) {
	if parser.max_doc_bytes <= 0 {
		return
	}
	parser.doc_bytes += int64(n)
	if parser.doc_bytes > parser.max_doc_bytes {
		parser.failDocTooLarge()
	}
}

// failDocTooLarge reports the budget violation. It is split out of
// countDocBytes so the formatting and panic machinery stays off the
// per-character accounting path.
func (parser *yaml_parser_t) failDocTooLarge() {
	failf("%w: %d encoded bytes counted for this document exceed the limit of %d bytes",
		ErrDocumentTooLarge, parser.doc_bytes, parser.max_doc_bytes)
}

// DecoderOption configures a Decoder created with NewDecoder.
type DecoderOption func(*Decoder)

// WithMaxDocumentBytes returns a DecoderOption that sets the maximum number
// of encoded input bytes accepted for each YAML document. A non-positive
// value disables the limit.
//
// See Decoder.SetMaxDocumentBytes for details.
func WithMaxDocumentBytes(maxBytes int64) DecoderOption {
	return func(dec *Decoder) {
		dec.SetMaxDocumentBytes(maxBytes)
	}
}

// WithMaxBytes is the int-sized convenience variant of
// WithMaxDocumentBytes.
func WithMaxBytes(maxBytes int) DecoderOption {
	return WithMaxDocumentBytes(int64(maxBytes))
}

// SetMaxDocumentBytes sets the maximum number of encoded input bytes that
// may make up a single YAML document decoded by dec. The size is counted
// from the document's own encoded representation, including its indicators
// and content; every document in a stream gets an independent budget, so
// the count is reset at each document boundary. Parser lookahead (which may
// read ahead into later documents while resolving the current one) does not
// consume the current document's budget.
//
// If a document exceeds the limit, Decode returns an error wrapping
// ErrDocumentTooLarge as soon as the budget is crossed; the parser does not
// buffer the remainder of the oversized document first. A limit of zero or
// a negative value disables the limit, which is the default and preserves
// the historical behavior of NewDecoder and Decoder.Decode.
//
// The limit applies on top of the existing structural protections (maximum
// nesting depth and excessive-aliasing detection), which remain unchanged.
func (dec *Decoder) SetMaxDocumentBytes(maxBytes int64) {
	dec.maxDocBytes = maxBytes
	dec.parser.setMaxDocumentBytes(maxBytes)
}

// MaxDocumentBytes returns the currently configured per-document encoded
// byte limit. A value of zero means the limit is disabled.
func (dec *Decoder) MaxDocumentBytes() int64 {
	return dec.maxDocBytes
}

// SetMaxBytes is a convenience wrapper around SetMaxDocumentBytes for
// callers that keep byte budgets as int values.
func (dec *Decoder) SetMaxBytes(maxBytes int) {
	dec.SetMaxDocumentBytes(int64(maxBytes))
}

// SetLimit is a shorthand for SetMaxBytes.
func (dec *Decoder) SetLimit(maxBytes int) {
	dec.SetMaxBytes(maxBytes)
}

// NewDecoderWithLimit returns a new Decoder that reads from r and rejects
// every YAML document whose encoded size exceeds maxBytes. A maxBytes value
// of zero or less disables the per-document limit.
//
// It is equivalent to NewDecoder(r) followed by Decoder.SetMaxBytes.
func NewDecoderWithLimit(r io.Reader, maxBytes int) *Decoder {
	dec := NewDecoder(r)
	dec.SetMaxBytes(maxBytes)
	return dec
}

// NewDecoderWithMaxBytes is an alias for NewDecoderWithLimit.
func NewDecoderWithMaxBytes(r io.Reader, maxBytes int) *Decoder {
	return NewDecoderWithLimit(r, maxBytes)
}

// NewDecoderWithMaxDocumentBytes is the int64-sized variant of
// NewDecoderWithLimit.
func NewDecoderWithMaxDocumentBytes(r io.Reader, maxBytes int64) *Decoder {
	dec := NewDecoder(r)
	dec.SetMaxDocumentBytes(maxBytes)
	return dec
}

// UnmarshalWithLimit decodes the first YAML document found within the in
// byte slice and assigns the decoded values into out, exactly like
// Unmarshal, but rejects the document when its encoded size exceeds
// maxBytes. A maxBytes value of zero or less disables the limit.
//
// Because the input is already a complete byte slice, the budget is checked
// while the document is parsed and the error is returned before decoding
// proceeds into out. The default Unmarshal entry point is unchanged and
// imposes no byte limit.
func UnmarshalWithLimit(in []byte, out interface{}, maxBytes int) error {
	return unmarshal(in, out, int64(maxBytes))
}

// UnmarshalWithMaxBytes is an alias for UnmarshalWithLimit.
func UnmarshalWithMaxBytes(in []byte, out interface{}, maxBytes int) error {
	return UnmarshalWithLimit(in, out, maxBytes)
}

// UnmarshalLimited is an alias for UnmarshalWithLimit.
func UnmarshalLimited(in []byte, out interface{}, maxBytes int) error {
	return UnmarshalWithLimit(in, out, maxBytes)
}

// UnmarshalWithMaxDocumentBytes is the int64-sized variant of
// UnmarshalWithLimit.
func UnmarshalWithMaxDocumentBytes(in []byte, out interface{}, maxBytes int64) error {
	return unmarshal(in, out, maxBytes)
}
