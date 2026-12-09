# YAML support for the Go language

Introduction
------------

The yaml package enables Go programs to comfortably encode and decode YAML
values. It was developed within [Canonical](https://www.canonical.com) as
part of the [juju](https://juju.ubuntu.com) project, and is based on a
pure Go port of the well-known [libyaml](http://pyyaml.org/wiki/LibYAML)
C library to parse and generate YAML data quickly and reliably.

Compatibility
-------------

The yaml package supports most of YAML 1.2, but preserves some behavior
from 1.1 for backwards compatibility.

Specifically, as of v3 of the yaml package:

 - YAML 1.1 bools (_yes/no, on/off_) are supported as long as they are being
   decoded into a typed bool value. Otherwise they behave as a string. Booleans
   in YAML 1.2 are _true/false_ only.
 - Octals encode and decode as _0777_ per YAML 1.1, rather than _0o777_
   as specified in YAML 1.2, because most parsers still use the old format.
   Octals in the  _0o777_ format are supported though, so new files work.
 - Does not support base-60 floats. These are gone from YAML 1.2, and were
   actually never supported by this package as it's clearly a poor choice.

and offers backwards
compatibility with YAML 1.1 in some cases.
1.2, including support for
anchors, tags, map merging, etc. Multi-document unmarshalling is not yet
implemented, and base-60 floats from YAML 1.1 are purposefully not
supported since they're a poor design and are gone in YAML 1.2.

Installation and usage
----------------------

The import path for the package is *gopkg.in/yaml.v3*.

To install it, run:

    go get gopkg.in/yaml.v3

API documentation
-----------------

If opened in a browser, the import path itself leads to the API documentation:

  - [https://gopkg.in/yaml.v3](https://gopkg.in/yaml.v3)

API stability
-------------

The package API for yaml v3 will remain stable as described in [gopkg.in](https://gopkg.in).

Atomic decoding
---------------

By default, `Unmarshal` and `Decoder.Decode` decode directly into the target
value. If a later part of a document fails type conversion, the decoder keeps
going and returns a `*TypeError`, while fields decoded earlier have already
overwritten the target (the historical partial-update behavior). This is
usually harmless for a fresh value but can lose the previous configuration when
YAML is hot-reloaded into an existing struct.

The package provides an explicit opt-in atomic mode. In atomic mode a document
is decoded into a deep copy of the current target and the result is committed
only after the whole document has parsed, resolved (including aliases and
`<<` merge keys) and decoded without errors. On failure the original target —
including every nested map, slice, pointer and scalar — is left unchanged, and
the returned error is the same `*TypeError` (or parser/decoder error) the
non-atomic path would return.

One-shot entry point:

```Go
var cfg Config{A: 9, B: []int{8}}

// Fails on "b: [2, bad]"; cfg stays A=9, B=[8].
err := yaml.UnmarshalAtomic(data, &cfg)
if err != nil {
    // handle the rejected document; cfg is still the previous configuration
}

// A successful document is merged into the previous state with the usual
// sparse-field rules: keys absent from the YAML keep their values.
err = yaml.UnmarshalAtomic(goodData, &cfg)
```

Streaming decoder, with a per-document commit boundary:

```Go
dec := yaml.NewDecoder(r)
dec.Atomic(true) // or: dec := yaml.NewDecoder(r, yaml.WithAtomic())
for {
    err := dec.Decode(&cfg)
    if err == io.EOF {
        break
    }
    if err != nil {
        // This document was rejected and cfg was not modified; the decoder
        // can still decode the next document in the stream.
        continue
    }
}
```

The same mode is available through `yaml.NewAtomicDecoder(r)`,
`yaml.NewDecoderWithAtomic(r)`, the `dec.SetAtomic(bool)` setter, and
`yaml.UnmarshalWithOptions(data, &cfg, yaml.AtomicDecode())` (as well as
`yaml.UnmarshalWithAtomic(data, &cfg)`). The default `Unmarshal` and
`NewDecoder` behavior, error messages and partial-update semantics are
unchanged when atomic mode is not enabled.


License
-------

The yaml package is licensed under the MIT and Apache License 2.0 licenses.
Please see the LICENSE file for details.


Example
-------

```Go
package main

import (
        "fmt"
        "log"

        "gopkg.in/yaml.v3"
)

var data = `
a: Easy!
b:
  c: 2
  d: [3, 4]
`

// Note: struct fields must be public in order for unmarshal to
// correctly populate the data.
type T struct {
        A string
        B struct {
                RenamedC int   `yaml:"c"`
                D        []int `yaml:",flow"`
        }
}

func main() {
        t := T{}
    
        err := yaml.Unmarshal([]byte(data), &t)
        if err != nil {
                log.Fatalf("error: %v", err)
        }
        fmt.Printf("--- t:\n%v\n\n", t)
    
        d, err := yaml.Marshal(&t)
        if err != nil {
                log.Fatalf("error: %v", err)
        }
        fmt.Printf("--- t dump:\n%s\n\n", string(d))
    
        m := make(map[interface{}]interface{})
    
        err = yaml.Unmarshal([]byte(data), &m)
        if err != nil {
                log.Fatalf("error: %v", err)
        }
        fmt.Printf("--- m:\n%v\n\n", m)
    
        d, err = yaml.Marshal(&m)
        if err != nil {
                log.Fatalf("error: %v", err)
        }
        fmt.Printf("--- m dump:\n%s\n\n", string(d))
}
```

This example will generate the following output:

```
--- t:
{Easy! {2 [3 4]}}

--- t dump:
a: Easy!
b:
  c: 2
  d: [3, 4]


--- m:
map[a:Easy! b:map[c:2 d:[3 4]]]

--- m dump:
a: Easy!
b:
  c: 2
  d:
  - 3
  - 4
```

