package domain

// Document source types.
const (
	SourceUpload = "upload"
	SourceFile   = "file"
)

// SourceItem is a document a DocumentSource can fetch.
type SourceItem struct {
	URI        string
	Filename   string
	MimeType   string
	ExternalID string
	Metadata   Metadata
}

// RawDocument is the bytes of a document before extraction.
type RawDocument struct {
	Filename   string
	MimeType   string
	Data       []byte
	SourceType string
	SourceURI  string
	Metadata   Metadata
}

// Section is a heading range of the extracted text. Offsets are code point indexes.
type Section struct {
	Title       string
	StartOffset int
	EndOffset   int
	Level       int
}

// ParsedDocument is the text extracted from a RawDocument.
//
// PageStarts[i] is the code point offset where page i+1 begins. Empty when the format has no
// pages. Sections lists headings in order.
type ParsedDocument struct {
	Text       string
	Title      string
	PageStarts []int
	Sections   []Section
	Metadata   Metadata
}

// PageAt returns the page that contains the offset, or nil without pages.
func (p ParsedDocument) PageAt(offset int) *int {
	if len(p.PageStarts) == 0 {
		return nil
	}
	var page *int
	for i, start := range p.PageStarts {
		if start > offset {
			break
		}
		n := i + 1
		page = &n
	}
	return page
}

// SectionAt returns the title of the last heading at or before the offset.
func (p ParsedDocument) SectionAt(offset int) *string {
	var current *string
	for i := range p.Sections {
		if p.Sections[i].StartOffset > offset {
			break
		}
		t := p.Sections[i].Title
		current = &t
	}
	return current
}
