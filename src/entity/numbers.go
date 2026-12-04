package entity

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
)

// digitsRe is a number written as decimal digits only (RSTHSH-008). JSON
// already refuses a leading zero, so "0" is the only literal that starts
// with one.
var digitsRe = regexp.MustCompile(`^(0|[1-9][0-9]*)$`)

// NumberAt is a number literal of a JSON document and where it is.
type NumberAt struct {
	// Path locates the number: object keys joined by dots, array indexes in
	// brackets, as in rules[0].revision.
	Path string
	// Literal is the number as written.
	Literal string
}

// NonDigitNumbers returns, in document order, every number of the JSON
// document data that is written other than as decimal digits only: with a
// sign, a fraction or an exponent (RSTHSH-008). It reads the literals as
// written, so a value the schema types as an integer, such as 10.0 or -0,
// is found as well. An error means data is not one valid JSON value.
func NonDigitNumbers(data []byte) ([]NumberAt, error) {
	if !json.Valid(data) {
		// Also refuses empty input and several top-level values, which the
		// token loop below would accept.
		return nil, errors.New("reading numbers: not one valid JSON value")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	// Each open container: its path, whether it is an array, the next array
	// index, and for an object whether the next string is a key.
	type frame struct {
		path    string
		array   bool
		index   int
		wantKey bool
	}
	var stack []frame
	var out []NumberAt
	key := ""
	// valuePath returns the path of the value about to be read, and moves
	// the enclosing container on past it.
	valuePath := func() string {
		if len(stack) == 0 {
			return ""
		}
		top := &stack[len(stack)-1]
		if top.array {
			p := top.path + "[" + strconv.Itoa(top.index) + "]"
			top.index++
			return p
		}
		top.wantKey = true
		if top.path == "" {
			return key
		}
		return top.path + "." + key
	}
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("reading numbers: %w", err)
		}
		if len(stack) > 0 {
			if top := &stack[len(stack)-1]; !top.array && top.wantKey {
				if s, ok := tok.(string); ok {
					key = s
					top.wantKey = false
					continue
				}
			}
		}
		switch v := tok.(type) {
		case json.Delim:
			switch v {
			case '{', '[':
				stack = append(stack, frame{path: valuePath(), array: v == '[', wantKey: v == '{'})
			default:
				stack = stack[:len(stack)-1]
			}
		case json.Number:
			p := valuePath()
			if !digitsRe.MatchString(string(v)) {
				out = append(out, NumberAt{Path: p, Literal: string(v)})
			}
		default:
			valuePath()
		}
	}
	return out, nil
}
