package knowledge

import (
	"context"
	"errors"
	"unicode/utf8"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/documentparser"
)

func isBinaryDocument(mimeType string) bool {
	return mimeType == documentparser.PDF || mimeType == documentparser.DOCX || mimeType == documentparser.XLSX
}

func (s *Service) parseChunks(ctx context.Context, mime string, content []byte) ([]textChunk, error) {
	var sections []documentparser.Section
	if isBinaryDocument(mime) {
		var err error
		sections, err = s.parseBinary(ctx, mime, content)
		switch {
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case errors.Is(err, documentparser.ErrUnavailable):
			return nil, apperr.New(503, "DOCUMENT_PARSER_UNAVAILABLE", "Document parser unavailable", "隔离解析服务暂不可用，请稍后重试。")
		case errors.Is(err, documentparser.ErrLimit):
			return nil, documentParseLimit()
		case err != nil:
			return nil, apperr.New(422, "DOCUMENT_PARSE_FAILED", "Document parsing failed", "无法读取文档。请确认格式正确，且文件未加密或损坏。")
		}
	} else {
		if !utf8.Valid(content) {
			return nil, apperr.Validation(apperr.FieldError{Field: "mimeType", Code: "NOT_TEXT", Message: "文件内容不是合法的 UTF-8 文本。"})
		}
		sections = []documentparser.Section{{Text: string(content)}}
	}
	var chunks []textChunk
	for _, section := range sections {
		pageChunks := splitChunks(section.Text)
		if section.Page != 0 {
			page := section.Page
			for i := range pageChunks {
				pageChunks[i].Page = &page
			}
		}
		// Bound downstream encryption, embedding and database writes for binary files.
		if isBinaryDocument(mime) && len(chunks)+len(pageChunks) > 256 {
			return nil, documentParseLimit()
		}
		chunks = append(chunks, pageChunks...)
	}
	if len(chunks) == 0 {
		message := "文件没有可索引的文本内容。"
		if mime == documentparser.PDF {
			message += "扫描版 PDF 需要先转换为可搜索文本。"
		}
		return nil, apperr.Validation(apperr.FieldError{Field: "content", Code: "EMPTY_DOCUMENT", Message: message})
	}
	return chunks, nil
}

func documentParseLimit() error {
	return apperr.New(422, "DOCUMENT_PARSE_LIMIT", "Document parsing limit exceeded", "文档超出解析限制，请拆分后重新上传。")
}
