package logging

import "strings"

const pemBegin = "-----BEGIN "
const pemEnd = "-----END "

type prefixNode struct {
	children map[byte]*prefixNode
	terminal bool
	pem      bool
}

func streamPatterns(values []string) *prefixNode {
	root := &prefixNode{}
	for _, value := range append(append([]string(nil), values...), pemBegin) {
		if value == "" {
			continue
		}
		node := root
		for index := range len(value) {
			if node.children == nil {
				node.children = make(map[byte]*prefixNode)
			}
			if node.children[value[index]] == nil {
				node.children[value[index]] = &prefixNode{}
			}
			node = node.children[value[index]]
		}
		node.terminal = true
		node.pem = value == pemBegin
	}
	return root
}

type streamRedactor struct {
	root      *prefixNode
	node      *prefixNode
	pending   []byte
	matched   int
	private   bool
	endPrefix int
	header    []byte
	endMarker string
	badHeader bool
}

func (filter *streamRedactor) write(character byte, emit func(byte)) {
	if filter.private {
		filter.privateByte(character)
		return
	}
	if filter.node == nil {
		filter.node = filter.root
	}
	next := filter.node.children[character]
	if len(filter.pending) == 0 && next == nil {
		emit(character)
		return
	}
	filter.pending = append(filter.pending, character)
	if next != nil {
		filter.node = next
		if next.terminal {
			filter.matched = len(filter.pending)
			if next.pem {
				filter.private = true
				filter.header = filter.header[:0]
				filter.endMarker = ""
				filter.endPrefix = 0
				filter.badHeader = false
			}
		}
		if !filter.private && len(next.children) != 0 {
			return
		}
	}
	if filter.matched == 0 {
		emit(filter.pending[0])
		filter.replay(1, emit)
		return
	}
	for _, replacement := range []byte(redacted) {
		emit(replacement)
	}
	filter.replay(filter.matched, emit)
}

func (filter *streamRedactor) replay(consumed int, emit func(byte)) {
	remaining := append([]byte(nil), filter.pending[consumed:]...)
	filter.pending = filter.pending[:0]
	filter.node = filter.root
	filter.matched = 0
	for _, character := range remaining {
		filter.write(character, emit)
	}
}

func (filter *streamRedactor) privateByte(character byte) {
	if filter.endMarker == "" {
		if filter.badHeader {
			return
		}
		if len(filter.header) >= 128 || character == '\n' || character == '\r' {
			filter.badHeader = true
			return
		}
		filter.header = append(filter.header, character)
		if strings.HasSuffix(string(filter.header), "-----") {
			filter.endMarker = pemEnd + strings.TrimSuffix(string(filter.header), "-----") + "-----"
		}
		return
	}
	if character == filter.endMarker[filter.endPrefix] {
		filter.endPrefix++
		if filter.endPrefix == len(filter.endMarker) {
			filter.private = false
			filter.endPrefix = 0
		}
	} else if character == '-' {
		if filter.endPrefix <= 5 {
			filter.endPrefix = min(filter.endPrefix+1, 5)
		} else {
			filter.endPrefix = 1
		}
	} else {
		filter.endPrefix = 0
	}
}

func (filter *streamRedactor) close(emit func(byte)) {
	if filter.matched != 0 {
		for _, character := range []byte(redacted) {
			emit(character)
		}
		filter.replay(filter.matched, emit)
		filter.close(emit)
		return
	}
	for _, character := range filter.pending {
		emit(character)
	}
	filter.pending = nil
}
