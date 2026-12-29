package rag

import (
	"bytes"
	"errors"
	"strings"
)

// The browser extracts text locally. Form feeds keep physical page numbers,
// including pages with no text. Do not trim the whole document before splitting.
const PDFTextLimit = 1 << 20
const PDFPageLimit = 300

func IsPDF(data []byte) bool {
	return bytes.Contains(data[:min(len(data), 1024)], []byte("%PDF-"))
}

func PDFText(text string, count int) (string, error) {
	if count < 1 || count > PDFPageLimit || strings.Count(text, "\f")+1 != count {
		return "", errors.New("PDFのページ情報を確認してください。300ページまで利用できます。")
	}
	if len(text) > PDFTextLimit {
		return "", errors.New("PDFの本文が1 MiBを超えています。必要なページに分けてください。")
	}
	if strings.TrimSpace(text) == "" || strings.ContainsRune(text, 0) || IsPDF([]byte(text)) {
		return "", errors.New("PDFの本文を読み取れません。文字を選択できるPDFを画面から追加してください。")
	}
	pages := strings.Split(text, "\f")
	for i, p := range pages {
		pages[i] = CleanText(p)
	}
	return strings.Join(pages, "\f"), nil
}

// Split before chunking so an excerpt never spills onto a different PDF page.
func DocumentChunks(text string, pdf bool) (pieces []string, pages []int) {
	if !pdf {
		pieces = ChunkText(text, ChunkChars, ChunkOverlap)
		return pieces, make([]int, len(pieces))
	}
	for i, page := range strings.Split(text, "\f") {
		for _, chunk := range ChunkText(page, ChunkChars, ChunkOverlap) {
			pieces = append(pieces, chunk)
			pages = append(pages, i+1)
		}
	}
	return pieces, pages
}
