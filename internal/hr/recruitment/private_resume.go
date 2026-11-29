package recruitment

import (
	"context"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/documentparser"
	"gorm.io/gorm"
)

// PrivateResumeFiles is the restricted file boundary owned by Knowledge.
// An attachment must exist before recruitment may read its original bytes.
type PrivateResumeFiles interface {
	StorePrivateResumeSource(context.Context, uint64, string, []byte, func(*gorm.DB, uint64) error) error
	ReadPrivateResumeSource(context.Context, uint64, uint64) (string, []byte, error)
}

func (s *Service) UploadPrivateResume(ctx context.Context, candidateID uint64, mime string, content []byte) (CandidateDocumentView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return CandidateDocumentView{}, err
	}
	files, ok := s.files.(PrivateResumeFiles)
	if !ok {
		return CandidateDocumentView{}, apperr.DependencyUnavailable
	}
	if _, _, err := s.store.CandidateByID(ctx, actor.TenantID, candidateID); err != nil {
		return CandidateDocumentView{}, apperr.From(err)
	}
	id, err := s.newID()
	if err != nil {
		return CandidateDocumentView{}, err
	}
	record := CandidateDocument{TenantID: actor.TenantID, ID: id, CandidateID: candidateID, DocumentType: "resume", Status: DocumentActive, CreatedAt: s.now().UTC()}
	err = files.StorePrivateResumeSource(ctx, candidateID, mime, content, func(tx *gorm.DB, fileID uint64) error {
		record.FileObjectID = fileID
		if err := s.store.CreateCandidateDocument(tx, record); err != nil {
			return err
		}
		return s.recordAudit(ctx, tx, "recruitment.candidate_document.create", "candidate_document", id)
	})
	if err != nil {
		return CandidateDocumentView{}, err
	}
	return candidateDocumentView(record), nil
}

// ExtractPrivateResume runs on the stored attachment, not caller-supplied
// parsed text. It never sends the original or extracted contacts to a model.
func (s *Service) ExtractPrivateResume(ctx context.Context, documentID uint64) (ResumeParseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return ResumeParseView{}, err
	}
	files, ok := s.files.(PrivateResumeFiles)
	if !ok {
		return ResumeParseView{}, apperr.DependencyUnavailable
	}
	doc, err := s.store.CandidateDocumentByID(ctx, actor.TenantID, documentID)
	if err != nil {
		return ResumeParseView{}, apperr.From(err)
	}
	if doc.DocumentType != "resume" {
		return ResumeParseView{}, apperr.InvalidState.WithDetail("该候选人附件不是简历。")
	}
	if prior, found, err := s.store.privateResumeParse(s.store.DB().WithContext(ctx), actor.TenantID, documentID); err != nil {
		return ResumeParseView{}, apperr.From(err)
	} else if found {
		return s.resumeParseView(prior), nil
	}
	mime, content, err := files.ReadPrivateResumeSource(ctx, doc.CandidateID, doc.FileObjectID)
	if err != nil {
		return ResumeParseView{}, err
	}
	var sections []documentparser.Section
	switch mime {
	case "text/plain":
		if !utf8.Valid(content) {
			return ResumeParseView{}, invalidResume()
		}
		sections = []documentparser.Section{{Text: string(content)}}
	case documentparser.PDF, documentparser.DOCX:
		sections, err = documentparser.Parse(ctx, mime, content)
		if err != nil {
			if errors.Is(err, documentparser.ErrUnavailable) {
				return ResumeParseView{}, apperr.DependencyUnavailable.WithDetail("隔离解析服务暂不可用，请稍后重试。")
			}
			return ResumeParseView{}, invalidResume()
		}
	default:
		return ResumeParseView{}, invalidResume()
	}
	if ctx.Err() != nil {
		return ResumeParseView{}, ctx.Err()
	}
	fields, evidence := extractResume(sections)
	if len(evidence) == 0 {
		return ResumeParseView{}, apperr.New(422, "NO_RESUME_FACTS", "No resume facts found", "没有可核对的简历字段；扫描版 PDF 需要先转换成可搜索文本。")
	}
	parsed, err := json.Marshal(fields)
	if err != nil {
		return ResumeParseView{}, apperr.Internal
	}
	proof, err := json.Marshal(evidence)
	if err != nil {
		return ResumeParseView{}, apperr.Internal
	}
	return s.recordResumeParse(ctx, RecordResumeParseInput{
		CandidateDocumentID: documentID, ParserVersion: resumeExtractorVersion, ParsedData: string(parsed), Evidence: string(proof),
	})
}

func invalidResume() *apperr.Error {
	return apperr.New(422, "INVALID_RESUME_CONTENT", "Invalid resume content", "无法读取简历。请确认格式正确、未加密且未超出解析限制。")
}
