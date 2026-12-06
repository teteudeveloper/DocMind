package domain

import (
	"bytes"
	"path"
	"strings"
	"unicode/utf8"
)

// Supported MIME types.
const (
	MimeText     = "text/plain"
	MimeMarkdown = "text/markdown"
	MimeHTML     = "text/html"
	MimePDF      = "application/pdf"
	MimeDOCX     = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
)

// MimeByExtension maps file extensions to MIME types.
var MimeByExtension = map[string]string{
	".txt": MimeText, ".text": MimeText,
	".md": MimeMarkdown, ".markdown": MimeMarkdown,
	".html": MimeHTML, ".htm": MimeHTML,
	".pdf":  MimePDF,
	".docx": MimeDOCX,
}

func isTextType(m string) bool { return m == MimeText || m == MimeMarkdown || m == MimeHTML }

// ResolveMimeType picks the MIME type from the declared type or the extension, then checks the
// content: PDF and DOCX magic bytes, and UTF-8 without NUL bytes for text types.
func ResolveMimeType(filename, declared string, data []byte) (string, error) {
	m := strings.ToLower(strings.TrimSpace(strings.SplitN(declared, ";", 2)[0]))
	if m == "" || m == "application/octet-stream" {
		m = MimeByExtension[strings.ToLower(path.Ext(filename))]
	}
	if m == "" {
		return "", InvalidArgument("Cannot determine the file type of '%s'.", filename)
	}
	switch {
	case m == MimePDF && !bytes.HasPrefix(data, []byte("%PDF-")):
		return "", InvalidArgument("The file content is not a PDF.")
	case m == MimeDOCX && !bytes.HasPrefix(data, []byte("PK\x03\x04")):
		return "", InvalidArgument("The file content is not a DOCX file.")
	case isTextType(m):
		head := data
		if len(head) > 8192 {
			head = head[:8192]
		}
		if bytes.IndexByte(head, 0) >= 0 {
			return "", InvalidArgument("The file content is not text.")
		}
		if !utf8.Valid(data) {
			return "", InvalidArgument("Text files must use UTF-8.")
		}
	}
	return m, nil
}
