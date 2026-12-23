package main

import (
	"fmt"
	"io"
	"os"
	"unicode"

	"golang.org/x/term"

	"github.com/dector/ufo/pkg/harness"
)

const previewLabel = "  LLM  "

// replyPreview shows the tail of the current draft on one erasable line.
// Only the saved reply is printed as a permanent transcript line.
type replyPreview struct {
	out     io.Writer
	columns int
	id      ufo.AssistantID
	text    []rune
	visible bool
}

func newReplyPreview(out io.Writer) *replyPreview {
	file, ok := out.(*os.File)
	if !ok {
		return nil
	}
	width, _, err := term.GetSize(int(file.Fd()))
	if err != nil || width <= len(previewLabel)+2 {
		return nil
	}
	return &replyPreview{out: out, columns: width - len(previewLabel) - 1}
}

func (p *replyPreview) append(delta ufo.AssistantTextDelta) {
	if p.id != delta.AssistantID {
		p.id = delta.AssistantID
		p.text = p.text[:0]
	}
	for _, r := range delta.Text {
		if unicode.IsSpace(r) {
			r = ' '
		}
		if unicode.IsPrint(r) {
			p.text = append(p.text, r)
		}
	}
	// Budget two cells for non-ASCII runes to avoid wrapping wide characters.
	start, columns := len(p.text), p.columns
	for start > 0 {
		columns--
		if p.text[start-1] > unicode.MaxASCII {
			columns--
		}
		if columns < 0 {
			break
		}
		start--
	}
	p.text = append(p.text[:0], p.text[start:]...)
	if len(p.text) > 0 {
		fmt.Fprintf(p.out, "\r\x1b[2K%s%s", previewLabel, string(p.text))
		p.visible = true
	}
}

func (p *replyPreview) clear() {
	if p.visible {
		fmt.Fprint(p.out, "\r\x1b[2K")
		p.visible = false
	}
}
