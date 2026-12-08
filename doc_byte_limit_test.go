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
	"io"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// uid119ChunkReader feeds data to the YAML parser in fixed-size chunks,
// optionally returning short reads (fewer bytes than requested with a nil
// error), which is allowed by the io.Reader contract and must not disturb
// byte accounting.
type uid119ChunkReader struct {
	data []byte
	pos  int
	step int
}

func (r *uid119ChunkReader) Read(p []byte) (int, error) {
	if r.pos >= len(r.data) {
		return 0, io.EOF
	}
	step := r.step
	if step <= 0 || step > len(p) {
		step = len(p)
	}
	if remaining := len(r.data) - r.pos; step > remaining {
		step = remaining
	}
	n := copy(p[:step], r.data[r.pos:])
	r.pos += n
	return n, nil
}

type uid119ErrReader struct{}

func (uid119ErrReader) Read([]byte) (int, error) {
	return 0, errors.New("uid119 injected read failure")
}

func uid119AssertLimitError(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("expected a document byte-limit error, got nil")
	}
	if !errors.Is(err, yaml.ErrDocumentTooLarge) {
		t.Fatalf("expected error wrapping yaml.ErrDocumentTooLarge, got %T: %v", err, err)
	}
	if !strings.Contains(err.Error(), "limit") || !strings.Contains(err.Error(), "8192") {
		t.Fatalf("limit error %q does not mention the limit (8192)", err.Error())
	}
}

// Requirement 3: a single 10 KiB scalar must be rejected under an 8 KiB
// per-document limit, through the one-shot entry point.
func TestUID119UnmarshalByteLimitRejectsOversizedScalar(t *testing.T) {
	big := []byte(strings.Repeat("x", 10*1024))

	var s string
	err := yaml.UnmarshalWithLimit(big, &s, 8*1024)
	uid119AssertLimitError(t, err)

	// The int-sized and alias entry points behave identically.
	var s2 string
	if err := yaml.UnmarshalWithMaxBytes(big, &s2, 8*1024); !errors.Is(err, yaml.ErrDocumentTooLarge) {
		t.Fatalf("UnmarshalWithMaxBytes: expected limit error, got %v", err)
	}
	var s3 string
	if err := yaml.UnmarshalLimited(big, &s3, 8*1024); !errors.Is(err, yaml.ErrDocumentTooLarge) {
		t.Fatalf("UnmarshalLimited: expected limit error, got %v", err)
	}

	// The default Unmarshal entry point stays unlimited and compatible.
	var got string
	if err := yaml.Unmarshal(big, &got); err != nil {
		t.Fatalf("default Unmarshal unexpectedly failed: %v", err)
	}
	if len(got) != 10*1024 {
		t.Fatalf("default Unmarshal decoded %d bytes, want %d", len(got), 10*1024)
	}

	// A non-positive limit disables the budget.
	var s4 string
	if err := yaml.UnmarshalWithLimit(big, &s4, 0); err != nil {
		t.Fatalf("zero limit should disable enforcement, got %v", err)
	}
	if err := yaml.UnmarshalWithLimit(big, &s4, -1); err != nil {
		t.Fatalf("negative limit should disable enforcement, got %v", err)
	}

	// Exactly at the boundary is accepted (the budget is a maximum).
	atLimit := []byte(strings.Repeat("x", 8192))
	var s5 string
	if err := yaml.UnmarshalWithLimit(atLimit, &s5, 8192); err != nil {
		t.Fatalf("8192-byte document at an 8192 limit should pass, got %v", err)
	}
	withNewline := []byte(strings.Repeat("x", 8191) + "\n")
	var s6 string
	if err := yaml.UnmarshalWithLimit(withNewline, &s6, 8192); err != nil {
		t.Fatalf("8192 encoded bytes (8191 chars + newline) at limit should pass, got %v", err)
	}
}

// Requirement 3: two documents each smaller than 8 KiB decode consecutively
// under an 8 KiB limit. The documents are top-level plain scalars, which
// makes the parser speculatively scan the whole stream while delivering the
// first document; the per-document counters must reset at the "---"
// boundary so lookahead never consumes the first document's budget.
func TestUID119DecoderPerDocumentLimitStream(t *testing.T) {
	for _, size := range []int{100, 7000, 8000} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			doc1 := strings.Repeat("a", size)
			doc2 := strings.Repeat("b", size)
			stream := doc1 + "\n---\n" + doc2 + "\n"

			dec := yaml.NewDecoderWithLimit(strings.NewReader(stream), 8*1024)
			var v1, v2 string
			if err := dec.Decode(&v1); err != nil {
				t.Fatalf("Decode document 1 failed: %v", err)
			}
			if v1 != doc1 {
				t.Fatalf("document 1 mismatch: got len %d want %d", len(v1), size)
			}
			if err := dec.Decode(&v2); err != nil {
				t.Fatalf("Decode document 2 failed: %v", err)
			}
			if v2 != doc2 {
				t.Fatalf("document 2 mismatch: got len %d want %d", len(v2), size)
			}
			if err := dec.Decode(&v1); !errors.Is(err, io.EOF) {
				t.Fatalf("third Decode: want io.EOF, got %v", err)
			}
		})
	}
}

// The same stream through the setter and option configuration styles,
// including the int-sized constructor.
func TestUID119DecoderLimitConfigurationStyles(t *testing.T) {
	doc1 := strings.Repeat("a", 8000)
	doc2 := strings.Repeat("b", 8000)
	stream := doc1 + "\n---\n" + doc2 + "\n"

	t.Run("setter int64", func(t *testing.T) {
		dec := yaml.NewDecoder(strings.NewReader(stream))
		dec.SetMaxDocumentBytes(8192)
		if dec.MaxDocumentBytes() != 8192 {
			t.Fatalf("MaxDocumentBytes = %d, want 8192", dec.MaxDocumentBytes())
		}
		var v string
		if err := dec.Decode(&v); err != nil {
			t.Fatalf("doc 1: %v", err)
		}
		if err := dec.Decode(&v); err != nil {
			t.Fatalf("doc 2: %v", err)
		}
	})

	t.Run("setter int aliases", func(t *testing.T) {
		dec := yaml.NewDecoder(strings.NewReader(stream))
		dec.SetMaxBytes(8192)
		var v interface{}
		if err := dec.Decode(&v); err != nil {
			t.Fatalf("SetMaxBytes doc 1: %v", err)
		}
		dec2 := yaml.NewDecoder(strings.NewReader(stream))
		dec2.SetLimit(8192)
		if err := dec2.Decode(&v); err != nil {
			t.Fatalf("SetLimit doc 1: %v", err)
		}
	})

	t.Run("options", func(t *testing.T) {
		dec := yaml.NewDecoder(strings.NewReader(stream), yaml.WithMaxDocumentBytes(8192))
		var v string
		if err := dec.Decode(&v); err != nil {
			t.Fatalf("WithMaxDocumentBytes doc 1: %v", err)
		}
		if err := dec.Decode(&v); err != nil {
			t.Fatalf("WithMaxDocumentBytes doc 2: %v", err)
		}
		dec2 := yaml.NewDecoderWithMaxBytes(strings.NewReader(stream), 8192)
		if err := dec2.Decode(&v); err != nil {
			t.Fatalf("NewDecoderWithMaxBytes doc 1: %v", err)
		}
	})

	// An oversized first document is rejected through the streaming entry.
	big := strings.Repeat("x", 10*1024)
	dec := yaml.NewDecoderWithLimit(strings.NewReader(big), 8*1024)
	var v interface{}
	uid119AssertLimitError(t, dec.Decode(&v))

	// An injected reader error is still reported as a reader error and is
	// not masked by the byte limit machinery.
	decErr := yaml.NewDecoderWithLimit(uid119ErrReader{}, 8*1024)
	err := decErr.Decode(&struct{}{})
	if err == nil || !strings.Contains(err.Error(), "uid119 injected read failure") {
		t.Fatalf("expected underlying reader error, got %v", err)
	}
}

// Short reads (including one byte per Read) must not break counting or
// decoding of a multi-document stream.
func TestUID119DecoderLimitShortReads(t *testing.T) {
	stream := []byte(strings.Repeat("a", 7000) + "\n---\n" + strings.Repeat("b", 7000) + "\n")
	for _, step := range []int{1, 2, 3, 7, 512} {
		t.Run("step-"+strconv.Itoa(step), func(t *testing.T) {
			dec := yaml.NewDecoderWithLimit(&uid119ChunkReader{data: stream, step: step}, 8*1024)
			var v1, v2 string
			if err := dec.Decode(&v1); err != nil {
				t.Fatalf("doc 1 with %d-byte reads: %v", step, err)
			}
			if err := dec.Decode(&v2); err != nil {
				t.Fatalf("doc 2 with %d-byte reads: %v", step, err)
			}
			if len(v1) != 7000 || len(v2) != 7000 {
				t.Fatalf("decoded lengths %d/%d, want 7000/7000", len(v1), len(v2))
			}
		})
	}
}

// Truncated and otherwise invalid input keeps producing the library's
// stable parse errors; a generous byte limit must not change them.
func TestUID119LimitTruncatedInputStableErrors(t *testing.T) {
	truncated := []string{
		"[1, 2",
		"a: [b",
		`"abc`,
		"a: 'bc",
		"[1,2,",
		"a: {b: ",
	}
	for _, in := range truncated {
		t.Run(in, func(t *testing.T) {
			var limited, plain interface{}
			errLimited := yaml.UnmarshalWithLimit([]byte(in), &limited, 1<<20)
			errPlain := yaml.Unmarshal([]byte(in), &plain)
			if errPlain == nil {
				t.Fatalf("default Unmarshal expected an error for %q", in)
			}
			if errLimited == nil {
				t.Fatalf("limited Unmarshal expected an error for %q", in)
			}
			if errLimited.Error() != errPlain.Error() {
				t.Fatalf("error drift for %q:\nlimited: %v\ndefault:  %v", in, errLimited, errPlain)
			}

			// The streaming decoder reports the same stable error.
			dec := yaml.NewDecoderWithLimit(strings.NewReader(in), 1<<20)
			var v interface{}
			errDec := dec.Decode(&v)
			if errDec == nil || errDec.Error() != errPlain.Error() {
				t.Fatalf("Decoder error for %q: got %v, want %v", in, errDec, errPlain)
			}
		})
	}
}

// Existing protections and anchor/alias behavior remain compatible when a
// byte limit is configured.
func TestUID119LimitCompatibility(t *testing.T) {
	// Ordinary anchors and aliases decode under the limit.
	anchored := []byte("a: &x 1\nb: *x\n")
	var m map[string]interface{}
	if err := yaml.UnmarshalWithLimit(anchored, &m, 1024); err != nil {
		t.Fatalf("anchor/alias document failed: %v", err)
	}
	if m["a"] != 1 || m["b"] != 1 {
		t.Fatalf("anchor/alias values wrong: %#v", m)
	}

	// Limited decoding into yaml.Node works.
	var node yaml.Node
	if err := yaml.UnmarshalWithLimit([]byte("a: 1\n"), &node, 1024); err != nil {
		t.Fatalf("UnmarshalWithLimit into Node failed: %v", err)
	}
	if node.Kind != yaml.DocumentNode || len(node.Content) != 1 {
		t.Fatalf("unexpected node: kind=%v content=%d", node.Kind, len(node.Content))
	}

	// The existing maximum-depth protection still fires when a generous
	// byte budget is configured alongside it.
	deep := []byte(strings.Repeat(`[`, 1000*1024))
	var deepV interface{}
	err := yaml.UnmarshalWithLimit(deep, &deepV, 64<<20)
	if err == nil || !strings.Contains(err.Error(), "exceeded max depth of 10000") {
		t.Fatalf("deep nesting with byte limit: expected depth error, got %v", err)
	}

	// The existing excessive-aliasing protection still fires too.
	aliasBomb := []byte(`{a: &a [{a}` + strings.Repeat(`,{a}`, 1000*1024/4-100) +
		`], b: &b [*a` + strings.Repeat(`,*a`, 99) + `]}`)
	var aliasV interface{}
	err = yaml.UnmarshalWithLimit(aliasBomb, &aliasV, 64<<20)
	if err == nil || !strings.Contains(err.Error(), "document contains excessive aliasing") {
		t.Fatalf("alias bomb with byte limit: expected aliasing error, got %v", err)
	}

	// A large but otherwise valid document is accepted under a generous
	// byte budget even though it exceeds the small 8 KiB scenario limit.
	large := []byte("k: " + strings.Repeat("c", 100*1024))
	var largeM map[string]string
	if err := yaml.UnmarshalWithLimit(large, &largeM, 64<<20); err != nil {
		t.Fatalf("100 KiB document under 64 MiB budget failed: %v", err)
	}
	if len(largeM["k"]) != 100*1024 {
		t.Fatalf("large value length = %d, want %d", len(largeM["k"]), 100*1024)
	}
}

// A document split across many tiny reads that stays under the limit is
// counted by encoded bytes, not by read calls or buffer chunks.
func TestUID119LimitCountsEncodedBytesNotReads(t *testing.T) {
	data := []byte(strings.Repeat("z", 9000)) // 9000 > 8192
	dec := yaml.NewDecoderWithLimit(&uid119ChunkReader{data: data, step: 1}, 8192)
	var v string
	err := dec.Decode(&v)
	uid119AssertLimitError(t, err)
}
