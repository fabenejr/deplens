package nodeplan

import (
	"encoding/json"
	"errors"
	"fmt"
)

// jsonValue is a parsed JSON value with its byte span in the source, so
// manifests can be edited in place: only the bytes of the changed entry move,
// and the file keeps its formatting, key order and line endings.
type jsonValue struct {
	start, end int // value span: src[start:end]
	kind       byte
	str        string       // decoded, for strings
	members    []jsonMember // for objects, in source order
}

type jsonMember struct {
	key      string
	keyStart int // offset of the opening quote of the key
	value    *jsonValue
}

func (v *jsonValue) member(key string) *jsonMember {
	if v == nil || v.kind != '{' {
		return nil
	}
	for i := range v.members {
		if v.members[i].key == key {
			return &v.members[i]
		}
	}
	return nil
}

var errJSON = errors.New("invalid JSON")

type jsonParser struct {
	src []byte
	pos int
}

func parseJSON(src []byte) (*jsonValue, error) {
	p := &jsonParser{src: src}
	if len(src) >= 3 && src[0] == 0xEF && src[1] == 0xBB && src[2] == 0xBF {
		p.pos = 3 // UTF-8 byte order mark
	}
	v, err := p.value(0)
	if err != nil {
		return nil, err
	}
	p.space()
	if p.pos != len(src) {
		return nil, fmt.Errorf("%w: trailing data at offset %d", errJSON, p.pos)
	}
	return v, nil
}

const maxJSONDepth = 200

func (p *jsonParser) space() {
	for p.pos < len(p.src) {
		switch p.src[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}

func (p *jsonParser) value(depth int) (*jsonValue, error) {
	if depth > maxJSONDepth {
		return nil, fmt.Errorf("%w: nested too deeply", errJSON)
	}
	p.space()
	if p.pos >= len(p.src) {
		return nil, fmt.Errorf("%w: unexpected end", errJSON)
	}
	start := p.pos
	switch p.src[p.pos] {
	case '{':
		return p.object(depth)
	case '[':
		p.pos++
		v := &jsonValue{start: start, kind: '['}
		p.space()
		if p.pos < len(p.src) && p.src[p.pos] == ']' {
			p.pos++
			v.end = p.pos
			return v, nil
		}
		for {
			if _, err := p.value(depth + 1); err != nil {
				return nil, err
			}
			p.space()
			if p.pos >= len(p.src) {
				return nil, fmt.Errorf("%w: unterminated array", errJSON)
			}
			if p.src[p.pos] == ']' {
				p.pos++
				v.end = p.pos
				return v, nil
			}
			if p.src[p.pos] != ',' {
				return nil, fmt.Errorf("%w: expected , or ] at offset %d", errJSON, p.pos)
			}
			p.pos++
		}
	case '"':
		s, err := p.string()
		if err != nil {
			return nil, err
		}
		return &jsonValue{start: start, end: p.pos, kind: '"', str: s}, nil
	default:
		for p.pos < len(p.src) && !isJSONDelim(p.src[p.pos]) {
			p.pos++
		}
		if p.pos == start {
			return nil, fmt.Errorf("%w: unexpected %q at offset %d", errJSON, p.src[start], start)
		}
		return &jsonValue{start: start, end: p.pos, kind: 'l'}, nil // number, true, false, null
	}
}

func isJSONDelim(c byte) bool {
	switch c {
	case ',', '}', ']', ' ', '\t', '\n', '\r', ':':
		return true
	}
	return false
}

func (p *jsonParser) object(depth int) (*jsonValue, error) {
	v := &jsonValue{start: p.pos, kind: '{'}
	p.pos++
	p.space()
	if p.pos < len(p.src) && p.src[p.pos] == '}' {
		p.pos++
		v.end = p.pos
		return v, nil
	}
	for {
		p.space()
		if p.pos >= len(p.src) || p.src[p.pos] != '"' {
			return nil, fmt.Errorf("%w: expected key at offset %d", errJSON, p.pos)
		}
		keyStart := p.pos
		key, err := p.string()
		if err != nil {
			return nil, err
		}
		p.space()
		if p.pos >= len(p.src) || p.src[p.pos] != ':' {
			return nil, fmt.Errorf("%w: expected : at offset %d", errJSON, p.pos)
		}
		p.pos++
		val, err := p.value(depth + 1)
		if err != nil {
			return nil, err
		}
		v.members = append(v.members, jsonMember{key: key, keyStart: keyStart, value: val})
		p.space()
		if p.pos >= len(p.src) {
			return nil, fmt.Errorf("%w: unterminated object", errJSON)
		}
		if p.src[p.pos] == '}' {
			p.pos++
			v.end = p.pos
			return v, nil
		}
		if p.src[p.pos] != ',' {
			return nil, fmt.Errorf("%w: expected , or } at offset %d", errJSON, p.pos)
		}
		p.pos++
	}
}

func (p *jsonParser) string() (string, error) {
	start := p.pos
	p.pos++ // opening quote
	for p.pos < len(p.src) {
		switch p.src[p.pos] {
		case '\\':
			p.pos += 2
		case '"':
			p.pos++
			var s string
			if err := json.Unmarshal(p.src[start:p.pos], &s); err != nil {
				return "", fmt.Errorf("%w: bad string at offset %d", errJSON, start)
			}
			return s, nil
		default:
			p.pos++
		}
	}
	return "", fmt.Errorf("%w: unterminated string", errJSON)
}
